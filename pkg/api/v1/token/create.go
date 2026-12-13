/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apitoken

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	token "github.com/MottainaiCI/mottainai-server/pkg/token"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
)

// TokenForm contains the options of the creation of a token.
type TokenForm struct {
	Name        string `json:"name" form:"name" binding:"MaxSize(64)"`
	Description string `json:"description" form:"description" binding:"MaxSize(255)"`
	// Duration (e.g. 720h, 90d), RFC3339 date or "never". Empty: the
	// default of the server (web.token_default_ttl).
	Expires string `json:"expires" form:"expires"`
	// Scope: name of the organization and, optionally, of the project.
	Organization string `json:"organization" form:"organization"`
	Project      string `json:"project" form:"project"`
	// read or read-write (default).
	Access string `json:"access" form:"access"`
}

// ExpirationForm contains the new expiration of a token.
type ExpirationForm struct {
	Expires string `json:"expires" form:"expires"`
}

// Policy returns the validity policy of the tokens of the server.
func Policy(ctx *context.Context) token.Policy {
	web := ctx.Config().GetWeb()
	return token.Policy{DefaultTTL: web.TokenDefaultTTL, MaxTTL: web.TokenMaxTTL}
}

func CreateToken(ctx *context.Context, db *database.Database) (*token.Token, error) {
	return CreateTokenWithOptions(ctx, db, TokenForm{})
}

// CreateTokenWithOptions generates a token of the signed in user with the
// expiration resolved by the policy of the server.
func CreateTokenWithOptions(ctx *context.Context, db *database.Database, f TokenForm) (*token.Token, error) {
	if !ctx.IsLogged {
		return nil, errors.New("Not logged in")
	}
	now := time.Now().UTC()
	exp, err := Policy(ctx).Expiration(f.Expires, now)
	if err != nil {
		return nil, err
	}
	t, err := token.GenerateUserToken(ctx.User.ID)
	if err != nil {
		return nil, err
	}
	t.Name = strings.TrimSpace(f.Name)
	t.Description = f.Description
	t.CreatedTime = now.Format(time.RFC3339)
	t.ExpiresAt = exp
	if t.Access, err = token.ValidateAccess(f.Access); err != nil {
		return nil, fmt.Errorf("%w: %s", token.ErrInvalidExpiration, err.Error())
	}
	if err := setTokenScope(ctx, db, t, f.Organization, f.Project); err != nil {
		return nil, err
	}
	return t, nil
}

// ErrInvalidScope is returned for an organization/project not valid.
var ErrInvalidScope = errors.New("invalid scope")

// setTokenScope binds the token to the organization (the user must be a
// member) and to the project (the user must be associated to it). A token
// created with a scoped token keeps the same scope or a narrower one.
func setTokenScope(ctx *context.Context, db *database.Database, t *token.Token, orgName, projectName string) error {
	actor := ctx.Actor()
	if orgName == "" {
		if projectName != "" {
			return fmt.Errorf("%w: the project requires the organization", ErrInvalidScope)
		}
		if actor.IsScoped() {
			// Inherit the scope of the token of the request.
			t.OrgID, t.ProjectID = actor.ScopeOrg, actor.ScopeProject
		}
		return nil
	}
	m := orgmanager.NewManager(db.Driver)
	org, err := m.ShowOrganization(actor, orgName)
	if err != nil {
		return fmt.Errorf("%w: organization %s not available", ErrInvalidScope, orgName)
	}
	t.OrgID = org.ID
	if projectName != "" {
		p, err := m.ShowProject(actor, orgName, projectName)
		if err != nil || !p.IsAssociated(ctx.User.ID) && !org.IsManager(ctx.User.ID) {
			return fmt.Errorf("%w: project %s/%s not available", ErrInvalidScope, orgName, projectName)
		}
		t.ProjectID = p.ID
	} else if actor.ScopeProject != "" {
		return fmt.Errorf("%w: a project token can't create organization tokens", ErrInvalidScope)
	}
	return nil
}

// Create creates a token: the key is returned only now (data of the
// response); the expiration is in the field expires_at of the token
// returned by the list.
func Create(ctx *context.Context, db *database.Database) {
	var f TokenForm
	if err := ctx.Bind(&f); err != nil {
		ctx.APIActionFailed("", "token", err.Error(), "", http.StatusBadRequest)
		return
	}
	t, err := CreateTokenWithOptions(ctx, db, f)
	if err != nil {
		if errors.Is(err, token.ErrInvalidExpiration) || errors.Is(err, ErrInvalidScope) {
			ctx.APIActionFailed("", "token", err.Error(), "", http.StatusBadRequest)
			return
		}
		ctx.ServerError("Failed creating token", err)
		return
	}
	id, err := db.Driver.InsertToken(t)
	if err != nil {
		ctx.ServerError("Failed creating token", err)
		return
	}

	ctx.APIPayload(id, "token", t.Key)
}

// Renew changes the expiration of a token of the user (or of any user
// for the superadmins) with the policy of the server. The expired tokens
// can be renewed.
func Renew(f ExpirationForm, ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")
	t, err := db.Driver.GetToken(id)
	if err != nil || t.ID == "" {
		ctx.NotFound()
		return nil
	}
	if !ctx.IsLogged || (t.UserId != ctx.User.ID && !ctx.User.IsAdmin()) {
		ctx.NoPermission()
		return nil
	}
	now := time.Now().UTC()
	exp, err := Policy(ctx).Expiration(f.Expires, now)
	if err != nil {
		ctx.APIActionFailed(id, "token", err.Error(), "", http.StatusBadRequest)
		return nil
	}
	if err := db.Driver.UpdateToken(id, map[string]interface{}{"expires_at": exp}); err != nil {
		return err
	}
	t.ExpiresAt = exp
	ctx.JSON(http.StatusOK, t.Public(now))
	return nil
}
