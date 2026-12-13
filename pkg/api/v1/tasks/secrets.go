/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"encoding/base64"
	"fmt"
	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
	providers "github.com/MottainaiCI/mottainai-server/pkg/integration/providers"
	"net/http"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	context "github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	secret "github.com/MottainaiCI/mottainai-server/pkg/secret"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// secretStore is the subset of the database driver used to resolve the
// secrets of a task.
type secretStore interface {
	GetSecret(docID string) (secret.Secret, error)
	GetSecretsByName(name string) ([]secret.Secret, error)
	GetResourceACL(kind acl.Kind, resource string) (*acl.ResourceACL, error)
}

// findTaskSecret returns the secret named ref (or with id ref) granted
// to the project of the task by the ACL of the secret (see
// acl.TaskCanRead). Secrets with the same name of other organizations
// are ignored; more secrets granted with the same name are ambiguous.
func findTaskSecret(store secretStore, ref, orgID, projectID string) (*secret.Secret, error) {
	candidates := []secret.Secret{}
	if list, err := store.GetSecretsByName(ref); err == nil {
		candidates = append(candidates, list...)
	}
	if s, err := store.GetSecret(ref); err == nil && s.ID != "" {
		candidates = append(candidates, s)
	}
	var ans *secret.Secret
	for i := range candidates {
		s := candidates[i]
		if s.ID == "" || (ans != nil && ans.ID == s.ID) {
			continue
		}
		a, err := store.GetResourceACL(acl.KindSecret, s.ID)
		if err != nil || !acl.TaskCanRead(a, orgID, projectID) {
			continue
		}
		if ans != nil {
			return nil, fmt.Errorf("secret %s is ambiguous: more secrets with the same name are granted to the project", ref)
		}
		ans = &s
	}
	if ans == nil {
		return nil, fmt.Errorf("secret %s not found or not granted to the project of the task", ref)
	}
	return ans, nil
}

// resolveTaskSecrets returns the values of the secrets requested by the
// task. A declared secret that can't be resolved is an error, the same
// for the secret of the credentials of the source clone (privkey).
// sourceCredentials resolves the credentials of the source references
// of the integrations (integration:<provider>:...); nil to disable them.
type sourceCredentials func(ref, orgID, projectID string) ([]byte, error)

func resolveTaskSecrets(store secretStore, t *agenttasks.Task, orgID string, sources sourceCredentials) ([]storagecrypt.SecretValue, []string, error) {
	if orgID == "" || t.ProjectID == "" {
		return nil, nil, fmt.Errorf("the task doesn't belong to a project of an organization")
	}
	if err := t.ValidateSecrets(); err != nil {
		return nil, nil, err
	}
	ans := []storagecrypt.SecretValue{}
	warnings := []string{}
	for _, ref := range t.Secrets {
		s, err := findTaskSecret(store, ref.Name, orgID, t.ProjectID)
		if err != nil {
			storagecrypt.WipeSecrets(ans)
			return nil, nil, err
		}
		ans = append(ans, storagecrypt.SecretValue{
			Name:  ref.Name,
			Env:   ref.Env,
			File:  ref.File,
			Value: []byte(s.Secret),
		})
	}
	if integration.IsSourceRef(t.PrivKey) {
		if sources == nil {
			storagecrypt.WipeSecrets(ans)
			return nil, nil, fmt.Errorf("source credentials: integrations not available")
		}
		v, err := sources(t.PrivKey, orgID, t.ProjectID)
		if err != nil {
			storagecrypt.WipeSecrets(ans)
			return nil, nil, fmt.Errorf("source credentials: %w", err)
		}
		ans = append(ans, storagecrypt.SecretValue{Name: "integration", GitAuth: true, Value: v})
	} else if t.PrivKey != "" {
		s, err := findTaskSecret(store, t.PrivKey, orgID, t.ProjectID)
		if err != nil {
			storagecrypt.WipeSecrets(ans)
			return nil, nil, fmt.Errorf("source credentials: %w", err)
		}
		ans = append(ans, storagecrypt.SecretValue{
			Name:    t.PrivKey,
			GitAuth: true,
			Value:   []byte(s.Secret),
		})
	}
	return ans, warnings, nil
}

// TaskSecrets delivers to the agent the secrets requested by the task,
// sealed with a key derived from the session key of the handshake
// (storagecrypt.SealSecrets). Reserved to the agent of the task with the
// ticket of the handshake (bound to the node and organization of the
// agent), only while the task is in setup/running state. The values are
// never logged.
func TaskSecrets(ctx *context.Context, db *database.Database) {
	task, ok := taskForAgent(ctx, db)
	if !ok {
		return
	}
	tkey, ok := storageTicketKey(ctx, db, task)
	if !ok {
		return
	}
	defer tkey.Wipe()

	orgID := context.TaskOrgID(db.Driver, task)
	if orgID == "" || orgID != ctx.Agent.OrgID() {
		cryptError(ctx, http.StatusForbidden, "the task doesn't belong to the organization of the agent")
		return
	}
	registry := providers.NewRegistry(db.Driver, ctx.Config())
	values, warnings, err := resolveTaskSecrets(db.Driver, task, orgID,
		func(ref, orgID, projectID string) ([]byte, error) {
			return registry.SourceCredentials(ctx.Request().Context(), ref, orgID, projectID)
		})
	if err != nil {
		cryptError(ctx, http.StatusForbidden, err.Error())
		return
	}
	defer storagecrypt.WipeSecrets(values)

	sealed, err := tkey.SealSecrets(task.ID, values)
	if err != nil {
		cryptError(ctx, http.StatusInternalServerError, "error on seal secrets")
		return
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, storagecrypt.SecretsResponse{
		Status:   "ok",
		Scheme:   storagecrypt.SecretsScheme,
		Payload:  base64.StdEncoding.EncodeToString(sealed),
		Warnings: warnings,
	})
}
