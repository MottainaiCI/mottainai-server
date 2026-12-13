/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mottainai

import (
	"errors"
	"fmt"
	"os"
	"strings"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"

	logrus "github.com/sirupsen/logrus"
)

// Bootstrap of the superadmin
//
// The users have three profiles:
//   - superadmin: global rights. The first one is created only by the
//     bootstrap (--setup-admin-user), then a superadmin can promote other
//     users to superadmin;
//   - manager: an user that is manager of at least one organization (it
//     created the organization or it was promoted by another manager of
//     the organization). It has no global rights;
//   - user: the registration always creates a simple user (also the
//     first one).
//
// The bootstrap is executed once: the instance that creates the
// superadmin takes an atomic lock on the database, so with more server
// instances (or a cluster) started with --setup-admin-user only the
// first one creates the superadmin and the others skip it.

const (
	// Name of the database lock of the superadmin bootstrap.
	SuperAdminBootstrapLock = "superadmin"

	EnvAdminUser     = setting.MOTTAINAI_ENV_PREFIX + "_ADMIN_USER"
	EnvAdminEmail    = setting.MOTTAINAI_ENV_PREFIX + "_ADMIN_EMAIL"
	EnvAdminPass     = setting.MOTTAINAI_ENV_PREFIX + "_ADMIN_PASS"
	EnvAdminPassFile = setting.MOTTAINAI_ENV_PREFIX + "_ADMIN_PASS_FILE"
	EnvAdminPassKey  = setting.MOTTAINAI_ENV_PREFIX + "_ADMIN_PASS_KEY"
	// File with the base64 key (alternative to EnvAdminPassKey).
	EnvAdminPassKeyFile = setting.MOTTAINAI_ENV_PREFIX + "_ADMIN_PASS_KEY_FILE"
)

// AdminSpec describes the superadmin to create.
type AdminSpec struct {
	Name     string
	Email    string
	Password []byte
}

// Wipe zeroes the password.
func (s *AdminSpec) Wipe() {
	for i := range s.Password {
		s.Password[i] = 0
	}
	s.Password = nil
}

// AdminSpecFromEnv reads the superadmin from the environment:
//
//	MOTTAINAI_ADMIN_USER, MOTTAINAI_ADMIN_EMAIL (mandatory) and the
//	password with MOTTAINAI_ADMIN_PASS (plain) or MOTTAINAI_ADMIN_PASS_FILE
//	(encrypted with lxd-compose security encrypt --secrets-file) with the
//	key in MOTTAINAI_ADMIN_PASS_KEY or MOTTAINAI_ADMIN_PASS_KEY_FILE.
//
// The encrypted file uses the same algorithms of the storage encryption
// (Argon2id + AES-256-GCM, lxd-compose format) with the DKA options of
// storage.encryption_dka (the lxd-compose defaults if not configured).
func AdminSpecFromEnv(getenv func(string) string, dka setting.StorageEncryptionDKA) (*AdminSpec, error) {
	spec := &AdminSpec{
		Name:  strings.TrimSpace(getenv(EnvAdminUser)),
		Email: strings.TrimSpace(getenv(EnvAdminEmail)),
	}
	if spec.Name == "" || spec.Email == "" {
		return nil, fmt.Errorf("%s and %s are mandatory", EnvAdminUser, EnvAdminEmail)
	}

	plain := getenv(EnvAdminPass)
	file := getenv(EnvAdminPassFile)
	switch {
	case plain != "" && file != "":
		return nil, fmt.Errorf("%s and %s can't be used together", EnvAdminPass, EnvAdminPassFile)
	case plain != "":
		spec.Password = []byte(plain)
	case file != "":
		key := getenv(EnvAdminPassKey)
		if keyFile := getenv(EnvAdminPassKeyFile); keyFile != "" {
			if key != "" {
				return nil, fmt.Errorf("%s and %s can't be used together", EnvAdminPassKey, EnvAdminPassKeyFile)
			}
			data, err := os.ReadFile(keyFile)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", EnvAdminPassKeyFile, err)
			}
			key = strings.TrimSpace(string(data))
		}
		if key == "" {
			return nil, fmt.Errorf("%s requires the key in %s or %s",
				EnvAdminPassFile, EnvAdminPassKey, EnvAdminPassKeyFile)
		}
		pass, err := storagecrypt.DecryptSecretFile(file, key, storagecrypt.DKAOptions{
			TimeIterations: dka.TimeIterations,
			MemoryUsage:    dka.MemoryUsage,
			KeyLength:      dka.KeyLength,
			Parallelism:    dka.Parallelism,
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", EnvAdminPassFile, err)
		}
		spec.Password = pass
	default:
		return nil, fmt.Errorf("missing password: set %s or %s", EnvAdminPass, EnvAdminPassFile)
	}
	return spec, nil
}

// BootstrapStore is the subset of the database driver used by the
// bootstrap.
type BootstrapStore interface {
	AllUsers() []user.User
	GetUserByName(name string) (user.User, error)
	GetUserByEmail(email string) (user.User, error)
	InsertAndSaltUser(t *user.User) (string, error)
	AcquireBootstrapLock(name, owner string) (bool, error)
	ReleaseBootstrapLock(name string) error
}

var _ BootstrapStore = database.DatabaseDriver(nil)

// ErrBootstrapDone is returned when the superadmin was already created.
var ErrBootstrapDone = errors.New("superadmin bootstrap already done")

// BootstrapSuperAdmin creates the superadmin if no superadmin exists and
// no other instance did the bootstrap. It returns ErrBootstrapDone when
// the bootstrap is skipped.
func BootstrapSuperAdmin(s BootstrapStore, spec *AdminSpec, owner string) (string, error) {
	if superAdminExists(s) {
		return "", ErrBootstrapDone
	}

	locked, err := s.AcquireBootstrapLock(SuperAdminBootstrapLock, owner)
	if err != nil {
		return "", fmt.Errorf("bootstrap lock: %w", err)
	}
	if !locked {
		return "", ErrBootstrapDone
	}

	id, err := createSuperAdmin(s, spec)
	if err != nil {
		// Permit a new bootstrap after the fix of the error.
		if rerr := s.ReleaseBootstrapLock(SuperAdminBootstrapLock); rerr != nil {
			return "", fmt.Errorf("%w (release of the bootstrap lock failed: %s)", err, rerr.Error())
		}
		return "", err
	}
	return id, nil
}

func superAdminExists(s BootstrapStore) bool {
	return len(superAdmins(s)) > 0
}

// superAdmins returns the names of the superadmins.
func superAdmins(s BootstrapStore) []string {
	var ans []string
	for _, u := range s.AllUsers() {
		if u.IsAdmin() {
			ans = append(ans, u.Name)
		}
	}
	return ans
}

func createSuperAdmin(s BootstrapStore, spec *AdminSpec) (string, error) {
	if u, err := s.GetUserByName(spec.Name); err == nil && u.ID != "" {
		return "", fmt.Errorf("the user %s already exists", spec.Name)
	}
	if u, err := s.GetUserByEmail(spec.Email); err == nil && u.ID != "" {
		return "", fmt.Errorf("the email %s is already used", spec.Email)
	}
	u := &user.User{
		Name:     spec.Name,
		Email:    spec.Email,
		Password: string(spec.Password),
		Admin:    "yes",
		Manager:  "no",
	}
	return s.InsertAndSaltUser(u)
}

func bootstrapOwner() string {
	host, _ := os.Hostname()
	return fmt.Sprintf("%s:%d", host, os.Getpid())
}

// SetupAdminUser executes the bootstrap of the superadmin with the
// options of the environment (see AdminSpecFromEnv).
func (m *Mottainai) SetupAdminUser() error {
	// With a superadmin the bootstrap is skipped without reading the
	// environment: the option could stay enabled after the bootstrap
	// (e.g. in the systemd unit) without the variables.
	log := m.Logger.WithFields(logrus.Fields{"component": "setup"})
	if u := os.Getenv("MOTTAINAI_ADMIN_USER"); u != "" {
		log = log.WithField("requested_user", u)
	}
	if admins := superAdmins(m.DB.Driver); len(admins) > 0 {
		log.WithField("superadmins", strings.Join(admins, ",")).Warn(
			"--setup-admin-user: superadmin already present, bootstrap skipped " +
				"(the option and the MOTTAINAI_ADMIN_* variables can be removed)")
		return nil
	}

	spec, err := AdminSpecFromEnv(os.Getenv, m.Config.GetStorage().EncryptionDKA)
	if err != nil {
		return err
	}
	defer spec.Wipe()

	_, err = BootstrapSuperAdmin(m.DB.Driver, spec, bootstrapOwner())
	switch {
	case errors.Is(err, ErrBootstrapDone):
		log.WithField("superadmins", strings.Join(superAdmins(m.DB.Driver), ",")).Warn(
			"--setup-admin-user: superadmin already present or bootstrap done by another instance, skipped")
	case err != nil:
		log.WithField("error", err.Error()).Error("--setup-admin-user: bootstrap of the superadmin failed")
		return err
	default:
		log.WithField("user", spec.Name).Info("--setup-admin-user: superadmin created")
	}
	return nil
}
