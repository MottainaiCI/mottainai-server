/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/MottainaiCI/mottainai-server/pkg/client"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// SecretsDirEnv is the environment variable with the directory of the
// secret files inside the container.
const SecretsDirEnv = "MOTTAINAI_SECRETS_DIR"

// secretsFetcher is the client method used to retrieve the secrets.
type secretsFetcher interface {
	TaskSecrets(taskid string, key *storagecrypt.Key) ([]storagecrypt.SecretValue, []string, error)
}

// tmpfsCandidates returns the directories (tmpfs) where the secret files
// can be written, in order of preference.
var tmpfsCandidates = func() []string {
	ans := []string{}
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		ans = append(ans, d)
	}
	return append(ans, "/run/user/"+strconv.Itoa(os.Getuid()), "/dev/shm", "/run")
}

// newSecretsDir creates a private directory (0700) on a tmpfs
// filesystem: the secret files are never written on disk.
func newSecretsDir(taskID string) (string, error) {
	for _, base := range tmpfsCandidates() {
		if !isTmpfs(base) {
			continue
		}
		d, err := os.MkdirTemp(base, "mottainai-secrets-"+taskID+"-")
		if err != nil {
			continue
		}
		if err := os.Chmod(d, 0700); err != nil {
			os.RemoveAll(d)
			continue
		}
		return d, nil
	}
	return "", errors.New("no tmpfs directory available for the secret files " +
		"(tried $XDG_RUNTIME_DIR, /run/user/<uid>, /dev/shm, /run)")
}

// writeSecretFiles writes the secret files (0600) in dir.
func writeSecretFiles(dir string, secrets []storagecrypt.SecretValue) error {
	for _, s := range secrets {
		if s.File == "" {
			continue
		}
		if !tasks.ValidSecretFile(s.File) {
			return fmt.Errorf("invalid secret file %q", s.File)
		}
		p := filepath.Join(dir, filepath.FromSlash(s.File))
		if !strings.HasPrefix(p, dir+string(os.PathSeparator)) {
			return fmt.Errorf("invalid secret file %q", s.File)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(s.Value)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// sessionKey returns the session key of the task: the handshake is
// executed only once per task.
func (d *TaskExecutor) sessionKey() (*storagecrypt.Key, error) {
	if d.Context.SessionKey != nil {
		return d.Context.SessionKey, nil
	}
	key, err := d.MottainaiClient.TaskStorageKey(d.Context.DocID)
	if err == nil && key == nil {
		err = errors.New("no key received")
	}
	if err != nil {
		return nil, err
	}
	d.Context.SessionKey = key
	return key, nil
}

// PrepareSecrets retrieves the secrets requested by the task (declared
// secrets and source clone credentials) through the handshake. The
// handshake is mandatory when the task declares secrets. The values are
// kept only in memory, the files are written on tmpfs and the values
// are masked in the task output.
func (d *TaskExecutor) PrepareSecrets(t *tasks.Task) error {
	if len(t.Secrets) == 0 && t.PrivKey == "" {
		return nil
	}
	if err := t.ValidateSecrets(); err != nil {
		return err
	}

	values, err := d.fetchSecrets()
	if err != nil {
		return fmt.Errorf("secrets not available: %w", err)
	}
	d.Context.Secrets = values

	all := make([][]byte, 0, len(values))
	files := false
	for _, s := range values {
		all = append(all, s.Value)
		files = files || s.File != ""
	}
	d.Context.Masker = storagecrypt.NewMasker(all...)
	client.SetOutputMasker(d.MottainaiClient, d.Context.Masker)

	// Every declared secret must be delivered.
	for _, ref := range t.Secrets {
		found := false
		for _, s := range values {
			if s.Name == ref.Name && s.Env == ref.Env && s.File == ref.File && !s.GitAuth {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("secret %s not delivered", ref.String())
		}
	}

	if files {
		dir, err := newSecretsDir(d.Context.DocID)
		if err != nil {
			return err
		}
		d.Context.SecretsDir = dir
		if err := writeSecretFiles(dir, values); err != nil {
			return fmt.Errorf("error on write secret files: %w", err)
		}
	}
	if len(t.Secrets) > 0 {
		d.Report(fmt.Sprintf("Secrets delivered: %d", len(t.Secrets)))
	}
	return nil
}

func (d *TaskExecutor) fetchSecrets() ([]storagecrypt.SecretValue, error) {
	sf, ok := d.MottainaiClient.(secretsFetcher)
	if !ok {
		return nil, errors.New("client without secrets support")
	}
	key, err := d.sessionKey()
	if err != nil {
		return nil, fmt.Errorf("handshake failed: %w", err)
	}
	values, warnings, err := sf.TaskSecrets(d.Context.DocID, key)
	for _, w := range warnings {
		d.Report("Warning: " + w)
	}
	return values, err
}

// gitAuthSecret returns the delivered credentials of the source clone.
func (d *TaskExecutor) gitAuthSecret() []byte {
	for _, s := range d.Context.Secrets {
		if s.GitAuth {
			return s.Value
		}
	}
	return nil
}

// HasSecretEnvs returns true if there are secrets to inject as env.
func (d *TaskExecutor) secretEnvs() map[string]string {
	ans := map[string]string{}
	for _, s := range d.Context.Secrets {
		if s.Env != "" && !s.GitAuth {
			ans[s.Env] = string(s.Value)
		}
	}
	return ans
}

// InjectSecretsEnv adds the env secrets and the secrets directory
// variable to the environment of the instruction.
func (d *TaskExecutor) InjectSecretsEnv(i Instruction) {
	env := i.EnvironmentMap()
	for k, v := range d.secretEnvs() {
		env[k] = v
	}
	if d.Context.SecretsDir != "" {
		env[SecretsDirEnv] = tasks.SecretsContainerDir
	}
}

// IsSecretEnv returns true if the variable is a secret.
func (d *TaskExecutor) IsSecretEnv(name string) bool {
	_, ok := d.secretEnvs()[name]
	return ok
}

// MaskOutput masks the secret values in s.
func (d *TaskExecutor) MaskOutput(s string) string {
	return d.Context.Masker.Mask(s)
}

// clearSecrets wipes the secrets of the task: values in memory, masker
// and tmpfs files.
func (d *TaskExecutor) clearSecrets() {
	if d.Context.SecretsDir != "" {
		// Overwrite the files before removing them.
		filepath.WalkDir(d.Context.SecretsDir, func(p string, e os.DirEntry, err error) error {
			if err == nil && e.Type().IsRegular() {
				if info, err := e.Info(); err == nil {
					os.WriteFile(p, make([]byte, info.Size()), 0600)
				}
			}
			return nil
		})
		os.RemoveAll(d.Context.SecretsDir)
		d.Context.SecretsDir = ""
	}
	storagecrypt.WipeSecrets(d.Context.Secrets)
	d.Context.Secrets = nil
	if d.Context.Masker != nil {
		client.SetOutputMasker(d.MottainaiClient, nil)
		d.Context.Masker.Wipe()
		d.Context.Masker = nil
	}
	if d.Context.SessionKey != nil {
		d.Context.SessionKey.Wipe()
		d.Context.SessionKey = nil
	}
}
