/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package auth is the API of the authentication: login with the
// providers configured (local, LDAP, GitHub, Gitea/Forgejo), session,
// registration of the local users, linking of the external accounts.
package auth

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	mauth "github.com/MottainaiCI/mottainai-server/pkg/auth"
	binding "github.com/MottainaiCI/mottainai-server/pkg/binding"
	"github.com/MottainaiCI/mottainai-server/pkg/context"
	oauth "github.com/MottainaiCI/mottainai-server/pkg/oauth"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"

	"github.com/dchest/captcha"
	echo "github.com/labstack/echo/v5"
)

// Size of the captcha images.
const (
	CaptchaWidth  = 240
	CaptchaHeight = 80
)

// Register registers the routes of the authentication.
func Register(h *api.Handler) {
	g := h.Group()
	reqSignOut := context.Toggle(&context.ToggleOptions{SignOutRequired: true})
	r := v1.Schema.GetAuthRoute

	r("providers").ToEcho(g, Providers(h))
	r("login").ToEcho(g, Login(h), reqSignOut)
	r("logout").ToEcho(g, Logout(h), common.SignIn)
	r("register").ToEcho(g, RegisterUser(h), reqSignOut)
	r("user").ToEcho(g, CurrentUser(h), common.SignIn)
	r("password").ToEcho(g, context.FormE(ChangePassword), common.SignIn)

	r("oauth_begin").ToEcho(g, OAuthBegin(h))
	r("oauth_callback").ToEcho(g, OAuthCallback(h))
	r("oauth_unlink").ToEcho(g, OAuthUnlink(h), common.SignIn)

	r("captcha_new").ToEcho(g, context.V(CaptchaNew))
	r("captcha_image").ToEcho(g, context.H(CaptchaImage))
}

// ProvidersResp is the list of the providers.
type ProvidersResp struct {
	Providers []mauth.ProviderInfo `json:"providers"`
	// Registration of the local users enabled.
	Signup bool `json:"signup"`
}

// Providers returns the authentication providers enabled.
//
// GET /api/v1/auth/providers
func Providers(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		signup := h.Auth.HasLocalProvider()
		if s, err := h.DB().Driver.GetSettingByKey(setting.SYSTEM_SIGNUP_ENABLED); err == nil && s.IsDisabled() {
			signup = false
		}
		return c.JSON(http.StatusOK, ProvidersResp{Providers: h.Auth.Providers(), Signup: signup})
	}
}

// LoginForm is the login with user and password.
type LoginForm struct {
	// Provider (local, ldap name). Empty: the password providers in
	// order.
	Provider string `form:"provider" json:"provider"`
	UserName string `form:"username" json:"username" binding:"Required;MaxSize(254)"`
	Password string `form:"password" json:"password" binding:"Required;MaxSize(255)"`
}

// UserResp is the signed in user.
type UserResp struct {
	ID         string                   `json:"id"`
	Name       string                   `json:"name"`
	Email      string                   `json:"email"`
	Admin      string                   `json:"is_admin"`
	Manager    string                   `json:"is_manager"`
	Identities map[string]user.Identity `json:"identities"`
	// The user has a local password.
	LocalPassword bool `json:"local_password"`
}

func userResp(u *user.User) UserResp {
	ids := u.Identities
	if ids == nil {
		ids = map[string]user.Identity{}
	}
	return UserResp{
		ID: u.ID, Name: u.Name, Email: u.Email,
		Admin: u.Admin, Manager: u.Manager, Identities: ids,
		LocalPassword: u.Password != "",
	}
}

// startSession saves the user in the session.
func startSession(ctx *context.Context, u *user.User) error {
	if ctx.Session == nil {
		return errors.New("sessions not available")
	}
	if err := ctx.Session.Set("uid", u.ID); err != nil {
		return err
	}
	return ctx.Session.Set("uname", u.Name)
}

func authError(c *echo.Context, err error) error {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, mauth.ErrUnknownProvider):
		status = http.StatusNotFound
	case errors.Is(err, mauth.ErrConflict):
		status = http.StatusConflict
	case errors.Is(err, mauth.ErrNotLinked):
		status = http.StatusForbidden
	case errors.Is(err, mauth.ErrInvalidCredentials):
		status = http.StatusUnauthorized
	}
	return common.Error(c, echo.NewHTTPError(status, err.Error()))
}

// Login verifies user and password with the providers and starts the
// session.
//
// POST /api/v1/auth/login
func Login(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		var f LoginForm
		if err := binding.Bind(c, &f); err != nil {
			return common.Error(c, err)
		}
		ctx := common.Ctx(c)

		var u *user.User
		var err error
		if s, serr := h.DB().Driver.GetSettingByKey(setting.SYSTEM_SIGNIN_ONLY_USERVALIDATION); serr == nil && s.IsEnabled() {
			// Testing installations: only the username is verified.
			var lu user.User
			if lu, err = h.DB().Driver.GetUserByName(f.UserName); err == nil {
				u = &lu
			}
		} else {
			u, err = h.Auth.PasswordLogin(c.Request().Context(), f.Provider, f.UserName, f.Password)
		}
		if err != nil {
			return authError(c, err)
		}
		if err := startSession(ctx, u); err != nil {
			return common.Error(c, err)
		}
		return c.JSON(http.StatusOK, userResp(u))
	}
}

// Logout closes the session.
//
// POST /api/v1/auth/logout
func Logout(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		ctx := common.Ctx(c)
		if ctx.Session != nil {
			ctx.Session.Destroy()
		}
		return common.Reply(c, nil, nil)
	}
}

// SignUp is the registration of a local user.
type SignUp struct {
	UserName        string `form:"username" json:"username" binding:"Required;AlphaDashDot;MaxSize(35)"`
	Email           string `form:"email" json:"email" binding:"Required;Email;MaxSize(254)"`
	Password        string `form:"password" json:"password" binding:"Required;MaxSize(255)"`
	PasswordConfirm string `form:"password_confirm" json:"password_confirm"`
	Captcha         string `form:"captcha" json:"captcha" binding:"Required;MaxSize(10)"`
	CaptchaId       string `form:"captcha_id" json:"captcha_id" binding:"Required;MaxSize(30)"`
}

// RegisterUser registers a local user. The registration always creates
// a simple user: the superadmin is created only by the bootstrap
// (--setup-admin-user), an user becomes manager creating an
// organization.
//
// POST /api/v1/auth/register
func RegisterUser(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if !h.Auth.HasLocalProvider() {
			return common.Error(c, echo.NewHTTPError(http.StatusServiceUnavailable, "local accounts disabled"))
		}
		if s, err := h.DB().Driver.GetSettingByKey(setting.SYSTEM_SIGNUP_ENABLED); err == nil && s.IsDisabled() {
			return common.Error(c, echo.NewHTTPError(http.StatusServiceUnavailable, "signup disabled"))
		}
		var f SignUp
		if err := binding.Bind(c, &f); err != nil {
			return common.Error(c, err)
		}
		if !captcha.VerifyString(f.CaptchaId, f.Captcha) {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, "captcha verification failed"))
		}
		if f.Password != f.PasswordConfirm {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, "passwords don't match"))
		}
		if u, err := h.DB().Driver.GetUserByName(f.UserName); err == nil && u.ID != "" {
			return common.Error(c, echo.NewHTTPError(http.StatusConflict, "username already used"))
		}
		u := &user.User{Name: f.UserName, Email: f.Email, Password: f.Password, Admin: "no", Manager: "no"}
		id, err := h.DB().Driver.InsertAndSaltUser(u)
		if err != nil {
			return common.Error(c, err)
		}
		return common.Created(c, id, "user")
	}
}

// CurrentUser returns the signed in user.
//
// GET /api/v1/auth/user
func CurrentUser(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		u, err := h.DB().Driver.GetUser(common.Ctx(c).User.ID)
		if err != nil {
			return common.Error(c, err)
		}
		return c.JSON(http.StatusOK, userResp(&u))
	}
}

// sessionFlowKey is the session key of the OAuth flow of a provider.
func sessionFlowKey(provider string) string { return "oauth_flow_" + provider }

// OAuthBegin starts the OAuth flow: the login or, with ?link=true and
// a signed in user, the link of the account. It returns {"url": ...}
// or, with ?redirect=true, redirects the browser to the provider.
//
// GET /api/v1/auth/oauth/:provider
func OAuthBegin(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		ctx := common.Ctx(c)
		p, err := h.Auth.OAuth(c.Param("provider"))
		if err != nil {
			return authError(c, err)
		}
		link := c.QueryParam("link") == "true"
		if link && !ctx.IsLogged {
			return common.Error(c, echo.NewHTTPError(http.StatusForbidden, "the link requires a signed in user"))
		}
		if !link && p.Info().LinkOnly {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, "the provider is used only to link the accounts"))
		}
		if ctx.Session == nil {
			return common.Error(c, errors.New("sessions not available"))
		}
		authURL, flow, err := p.Begin(time.Now())
		if err != nil {
			return common.Error(c, err)
		}
		flow.Link = link
		if err := ctx.Session.Set(sessionFlowKey(c.Param("provider")), flow.Encode()); err != nil {
			return common.Error(c, err)
		}
		if c.QueryParam("redirect") == "true" {
			return c.Redirect(http.StatusFound, authURL)
		}
		return c.JSON(http.StatusOK, map[string]string{"url": authURL})
	}
}

// completeOAuth ends the flow of the session: login or link.
func completeOAuth(h *api.Handler, c *echo.Context) (*user.User, bool, error) {
	ctx := common.Ctx(c)
	provider := c.Param("provider")
	p, err := h.Auth.OAuth(provider)
	if err != nil {
		return nil, false, err
	}
	if ctx.Session == nil {
		return nil, false, oauth.ErrNoFlow
	}
	q := c.Request().URL.Query()
	flow, ferr := oauth.DecodeFlow(ctx.Session.GetString(sessionFlowKey(provider)))
	// One-shot flow.
	ctx.Session.Delete(sessionFlowKey(provider))
	if ferr != nil {
		return nil, false, ferr
	}
	if e := q.Get("error"); e != "" {
		return nil, flow.Link, errors.New(e)
	}
	id, err := p.Complete(c.Request().Context(), flow, q.Get("code"), q.Get("state"), time.Now())
	if err != nil {
		return nil, flow.Link, err
	}

	if flow.Link {
		if !ctx.IsLogged || ctx.User == nil {
			return nil, true, errors.New("user not logged in")
		}
		u, err := h.DB().Driver.GetUser(ctx.User.ID)
		if err != nil {
			return nil, true, err
		}
		return &u, true, h.Auth.Link(&u, id)
	}

	u, err := h.Auth.ResolveUser(id)
	if err != nil {
		return nil, false, err
	}
	return u, false, startSession(ctx, u)
}

// OAuthCallback is the callback of the provider: it completes the login
// (or the link) and redirects the browser to the root of the
// application with oauth=ok or oauth=error&reason=<message>. With
// ?format=json (dashboard that forwards code and state) the result is
// JSON.
//
// GET /api/v1/auth/oauth/:provider/callback
func OAuthCallback(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		u, link, err := completeOAuth(h, c)
		if c.QueryParam("format") == "json" {
			if err != nil {
				return authError(c, err)
			}
			return c.JSON(http.StatusOK, userResp(u))
		}
		result := url.Values{}
		result.Set("provider", c.Param("provider"))
		if link {
			result.Set("action", "link")
		} else {
			result.Set("action", "login")
		}
		if err != nil {
			result.Set("oauth", "error")
			result.Set("reason", err.Error())
		} else {
			result.Set("oauth", "ok")
		}
		common.Ctx(c).SubURLRedirect("/?" + result.Encode())
		return nil
	}
}

// OAuthUnlink removes the identity of the provider from the signed in
// user.
//
// DELETE /api/v1/auth/oauth/:provider
func OAuthUnlink(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		u, err := h.DB().Driver.GetUser(common.Ctx(c).User.ID)
		if err != nil {
			return common.Error(c, err)
		}
		if err := h.Auth.Unlink(&u, c.Param("provider")); err != nil {
			return authError(c, err)
		}
		return common.Reply(c, nil, nil)
	}
}

// CaptchaNew creates a captcha.
func CaptchaNew(c *context.Context) {
	c.JSON(200, map[string]string{"code": captcha.New()})
}

// CaptchaImage writes the PNG image of the captcha :id (with or without
// the .png suffix).
func CaptchaImage(c *context.Context) error {
	id := strings.TrimSuffix(c.Param("id"), ".png")
	w := c.Response()
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	if err := captcha.WriteImage(w, id, CaptchaWidth, CaptchaHeight); err != nil {
		w.Header().Del("Content-Type")
		w.Header().Del("Cache-Control")
		if errors.Is(err, captcha.ErrNotFound) {
			c.NotFound()
			return nil
		}
		return err
	}
	return nil
}
