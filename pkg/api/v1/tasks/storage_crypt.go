/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	context "github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	storage "github.com/MottainaiCI/mottainai-server/pkg/storage"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	logrus "github.com/sirupsen/logrus"
)

// StorageKeyForm is the handshake request of the agent: ephemeral
// X25519 public key, nonce and supported schemes.
type StorageKeyForm storagecrypt.HandshakeRequest

// storageKeyring contains the server master key used to seal the
// tickets, the DKA options and the tickets validity.
type storageKeyring struct {
	master []byte
	dka    storagecrypt.DKAOptions
	ttl    time.Duration
	err    error
}

var (
	keyringOnce sync.Once
	keyring     *storageKeyring
)

func newStorageKeyring(c *setting.StorageConfig, taskDeadline int, log logrus.FieldLogger) *storageKeyring {
	ttl := c.EncryptionTicketTTL
	if ttl <= 0 {
		ttl = taskDeadline
	}
	if ttl <= 0 {
		ttl = 6 * 3600
	}
	k := &storageKeyring{
		ttl: time.Duration(ttl) * time.Second,
		dka: storagecrypt.DKAOptions{
			TimeIterations: c.EncryptionDKA.TimeIterations,
			MemoryUsage:    c.EncryptionDKA.MemoryUsage,
			KeyLength:      c.EncryptionDKA.KeyLength,
			Parallelism:    c.EncryptionDKA.Parallelism,
		},
	}
	if k.err = k.dka.Validate(); k.err != nil {
		k.err = fmt.Errorf("storage.encryption_dka: %w", k.err)
		log.WithField("error", k.err.Error()).Error("Storage encryption disabled")
		return k
	}
	if c.EncryptionKey != "" {
		k.master, k.err = storagecrypt.ParseKey(c.EncryptionKey)
		if k.err != nil {
			k.err = fmt.Errorf("storage.encryption_key: %w", k.err)
			log.WithField("error", k.err.Error()).Error("Storage encryption disabled")
		}
		return k
	}
	k.master, k.err = storagecrypt.GenerateKey(storagecrypt.DefaultKeyLength)
	if k.err == nil {
		log.Warn("storage.encryption_key not configured: generated a random storage " +
			"master key valid only for this process (the storage tickets of the " +
			"running tasks aren't valid after a restart or on other server instances)")
	}
	return k
}

// initStorageKeyring loads the master key (once per process).
func initStorageKeyring(config *setting.Config, log logrus.FieldLogger) *storageKeyring {
	keyringOnce.Do(func() {
		if log == nil {
			log = logrus.StandardLogger()
		}
		keyring = newStorageKeyring(config.GetStorage(), config.GetWeb().TaskDeadline, log)
	})
	return keyring
}

func cryptError(ctx *context.Context, status int, msg string) {
	ctx.JSON(status, map[string]string{"status": "ko", "error": msg})
}

// taskForAgent returns the task if the caller is an agent assigned to
// the task (agent-only routes: handshake, storage download, secrets).
func taskForAgent(ctx *context.Context, db *database.Database) (*agenttasks.Task, bool) {
	if !ctx.CheckAgentRequest() {
		return nil, false
	}
	task, err := db.Driver.GetTask(db.Config, ctx.Param("id"))
	if err != nil || task.ID == "" {
		cryptError(ctx, http.StatusNotFound, "task not found")
		return nil, false
	}
	// CheckTaskAccess writes the response on failure.
	if !ctx.CheckTaskAccess(&task) {
		return nil, false
	}
	if !task.Working() {
		cryptError(ctx, http.StatusConflict, "the task isn't in setup/running state")
		return nil, false
	}
	return &task, true
}

// taskForStorage returns the task if the agent can access it. The
// storages are always sent encrypted to the agents.
func taskForStorage(ctx *context.Context, db *database.Database) (*agenttasks.Task, bool) {
	return taskForAgent(ctx, db)
}

// StorageKeyExchange is the server side of the storage key handshake
// (TLS-like): the server generates an ephemeral X25519 key pair, derives
// the session key from the shared secret (HKDF-SHA256) and returns its
// public key, its nonce and a ticket (session key, task id and expiry
// sealed with the master key). Nothing is stored: the server private
// key is discarded and the session key never travels on the wire. It's
// accepted only while the task is in setup/running state, i.e. when
// it's assigned to an agent.
//
// The handshake is reserved to the agents and the ticket is bound to the
// node and to the organization of the agent. It's accepted when
// the agent can access the task (the encryption is always enabled).
func StorageKeyExchange(f StorageKeyForm, ctx *context.Context, db *database.Database) {
	task, ok := taskForAgent(ctx, db)
	if !ok {
		return
	}
	if len(f.Schemes) > 0 {
		supported := false
		for _, s := range f.Schemes {
			if s == storagecrypt.Scheme {
				supported = true
				break
			}
		}
		if !supported {
			cryptError(ctx, http.StatusNotAcceptable, "no supported encryption scheme (server: "+storagecrypt.Scheme+")")
			return
		}
	}
	if f.PublicKey == "" {
		cryptError(ctx, http.StatusBadRequest, "public_key is required")
		return
	}

	kr := initStorageKeyring(db.Config, nil)
	if kr.err != nil {
		cryptError(ctx, http.StatusInternalServerError, "storage encryption misconfigured on server")
		return
	}
	req := storagecrypt.HandshakeRequest(f)
	secret, pub, nonce, err := storagecrypt.ServerHandshake(&req, task.ID)
	if err != nil {
		cryptError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	expires := time.Now().Add(kr.ttl).Unix()
	ticket := &storagecrypt.Ticket{
		TaskID:  task.ID,
		NodeID:  ctx.Agent.Node.ID,
		OrgID:   ctx.Agent.OrgID(),
		Key:     secret,
		Expires: expires,
	}
	sealed, err := storagecrypt.SealTicket(kr.master, kr.dka, ticket)
	ticket.Wipe()
	if err != nil {
		ctx.ServerError("Error on seal ticket", err)
		return
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, storagecrypt.HandshakeResponse{
		Status:    "ok",
		Scheme:    storagecrypt.Scheme,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
		Nonce:     base64.StdEncoding.EncodeToString(nonce),
		Ticket:    sealed,
		Expires:   expires,
		DKA:       kr.dka,
		ChunkSize: storagecrypt.DefaultChunkSize,
	})
}

// storageTicketKey opens the ticket sent by the agent and returns the
// session key. The ticket must be of the task and of the node and
// organization of the agent.
func storageTicketKey(ctx *context.Context, db *database.Database, task *agenttasks.Task) (*storagecrypt.Key, bool) {
	sealed := ctx.Request().Header.Get(storagecrypt.HeaderTicket)
	if sealed == "" {
		cryptError(ctx, http.StatusPreconditionFailed, "storage ticket missing: storage key handshake required")
		return nil, false
	}
	kr := initStorageKeyring(db.Config, nil)
	if kr.err != nil {
		cryptError(ctx, http.StatusInternalServerError, "storage encryption misconfigured on server")
		return nil, false
	}
	ticket, err := storagecrypt.OpenTicket(kr.master, kr.dka, sealed, task.ID, time.Now())
	if err != nil {
		cryptError(ctx, http.StatusUnauthorized, err.Error())
		return nil, false
	}
	defer ticket.Wipe()
	if !ctx.IsAgent() || ctx.Agent.Node == nil ||
		ticket.CheckAgent(ctx.Agent.Node.ID, ctx.Agent.OrgID()) != nil {
		cryptError(ctx, http.StatusUnauthorized, storagecrypt.ErrTicketAgent.Error())
		return nil, false
	}
	key, err := storagecrypt.NewKey(ticket.Key, kr.dka)
	if err != nil {
		cryptError(ctx, http.StatusUnauthorized, err.Error())
		return nil, false
	}
	return key, true
}

// StorageDownload streams a file of a storage used by the task
// encrypted with the session key carried by the ticket.
func StorageDownload(ctx *context.Context, db *database.Database) {
	task, ok := taskForStorage(ctx, db)
	if !ok {
		return
	}
	tkey, ok := storageTicketKey(ctx, db, task)
	if !ok {
		return
	}
	defer tkey.Wipe()

	st, ok := taskStorage(ctx, db, task)
	if !ok {
		return
	}

	key, err := blobstore.CleanKey(st.Path, ctx.Param("*"))
	if err != nil || key == "" || key == strings.Trim(st.Path, "/") {
		cryptError(ctx, http.StatusBadRequest, "invalid file")
		return
	}

	store := blobstore.Default()
	r, _, err := store.Get(ctx.Request().Context(), blobstore.AreaStorages, key)
	if err == blobstore.ErrNotFound || errors.Is(err, blobstore.ErrSymlink) {
		// The symlinks are recreated by the agent from the list.
		cryptError(ctx, http.StatusNotFound, "file not found")
		return
	} else if err != nil {
		ctx.ServerError("Error on read file", err)
		return
	}
	defer r.Close()

	ctx.Response().Header().Set("Content-Type", "application/octet-stream")
	ctx.Response().Header().Set("Cache-Control", "no-store")
	ctx.Response().Header().Set(storagecrypt.HeaderEncryption, storagecrypt.Scheme)

	// The header (salt, nonce) is written immediately.
	w, err := tkey.NewWriter(ctx.Response())
	if err != nil {
		return
	}
	// On read error the stream isn't closed: without the final chunk
	// the agent detects the truncation on decrypt.
	if _, err := io.Copy(w, r); err != nil {
		return
	}
	w.Close()
}

// taskStorage returns the storage :sid if it's used by the task.
func taskStorage(ctx *context.Context, db *database.Database, task *agenttasks.Task) (*storage.Storage, bool) {
	sid := ctx.Param("sid")
	allowed := false
	for _, s := range strings.Split(task.Storage, ",") {
		if strings.TrimSpace(s) == sid && sid != "" {
			allowed = true
			break
		}
	}
	if !allowed {
		cryptError(ctx, http.StatusForbidden, "storage not used by the task")
		return nil, false
	}

	// The task references the storages by id (resolved on creation).
	m := orgmanager.NewManager(db.Driver)
	st, err := m.LookupStorage(sid, taskRefContext(db, task))
	if err != nil {
		cryptError(ctx, http.StatusNotFound, "storage not found")
		return nil, false
	}
	agentToken := ""
	if ctx.IsAgent() {
		agentToken = ctx.Agent.Token.ID
	}
	if err := m.TaskStorageAccess(st, task.Owner, task.ProjectID, agentToken); err != nil {
		cryptError(ctx, http.StatusForbidden, err.Error())
		return nil, false
	}
	return st, true
}

// StorageFiles returns the files of a storage used by the task (paths
// relative to the storage). Reserved to the agent of the task with the
// ticket of the handshake: the agents can't use the storage routes.
func StorageFiles(ctx *context.Context, db *database.Database) {
	task, ok := taskForStorage(ctx, db)
	if !ok {
		return
	}
	tkey, ok := storageTicketKey(ctx, db, task)
	if !ok {
		return
	}
	tkey.Wipe()

	st, ok := taskStorage(ctx, db, task)
	if !ok {
		return
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	if ctx.QueryParam("details") == "true" {
		// Files with size and symlink targets: the agent recreates the
		// links without downloading them.
		entries, err := blobstore.ListEntries(ctx.Request().Context(), blobstore.Default(),
			blobstore.AreaStorages, st.Path)
		if err != nil {
			ctx.ServerError("Error on list storage files", err)
			return
		}
		ctx.JSON(http.StatusOK, entries)
		return
	}
	files, err := blobstore.Default().List(ctx.Request().Context(), blobstore.AreaStorages, st.Path)
	if err != nil {
		ctx.ServerError("Error on list storage files", err)
		return
	}
	ctx.JSON(http.StatusOK, files)
}
