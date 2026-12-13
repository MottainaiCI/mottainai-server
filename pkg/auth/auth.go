/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package auth

import (
	"net/http"
	"strings"
	"time"

	log "gopkg.in/clog.v1"

	token "github.com/MottainaiCI/mottainai-server/pkg/token"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"

	utils "github.com/MottainaiCI/mottainai-server/pkg/utils"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func IsAPIPath(url string, c *setting.WebConfig) bool {
	return strings.HasPrefix(url, c.BuildURI("/api/"))
}

// requestToken returns the API token of the request: query parameter
// token/access_token or header "Authorization: token <key>".
func requestToken(req *http.Request) string {
	q := req.URL.Query()
	tokenSHA := q.Get("token")
	if len(tokenSHA) == 0 {
		tokenSHA = q.Get("access_token")
	}
	if len(tokenSHA) == 0 {
		auths := strings.Fields(req.Header.Get("Authorization"))
		if len(auths) == 2 && strings.EqualFold(auths[0], "token") {
			tokenSHA = auths[1]
		}
	}
	return tokenSHA
}

// HasToken returns true if the request contains an API token.
func HasToken(req *http.Request) bool {
	return requestToken(req) != ""
}

// TokenTouchInterval is the min interval between the updates of the last
// usage of a token.
const TokenTouchInterval = 5 * time.Minute

// touchToken updates the last usage of the token (at most every
// TokenTouchInterval).
func touchToken(t *token.Token, now time.Time) {
	if t.LastUsed != "" {
		if last, err := time.Parse(time.RFC3339, t.LastUsed); err == nil &&
			now.Sub(last) < TokenTouchInterval {
			return
		}
	}
	err := database.Instance().Driver.UpdateToken(t.ID, map[string]interface{}{
		"last_used": now.Format(time.RFC3339),
	})
	if err != nil {
		log.Error(2, "Update last usage of the token %s: %v", t.ID, err)
	}
}

// SignedInID returns the id of signed in user: the user of the API
// token or the user of the session (sessionUID).
func SignedInID(req *http.Request, sessionUID string) string {
	uid, _ := signedIn(req, sessionUID)
	return uid
}

// signedIn returns the id of the user and the API token of the request
// (nil for the sessions).
func signedIn(req *http.Request, sessionUID string) (string, *token.Token) {
	db := database.Instance().Driver

	// Let's see if token is valid.
	if tokenSHA := requestToken(req); len(tokenSHA) > 0 {
		t, err := db.GetTokenByKey(tokenSHA)
		if err != nil {
			log.Error(2, "GetTokenByKey: %v", err)
			return "", nil
		}
		now := time.Now().UTC()
		if t.IsExpired(now) {
			log.Warn("API token %s of the user %s expired at %s", t.ID, t.UserId, t.ExpiresAt)
			return "", nil
		}
		touchToken(&t, now)
		return t.UserId, &t
	}

	if sessionUID == "" {
		return "", nil
	}
	if _, err := db.GetUser(sessionUID); err != nil {
		log.Error(2, "GetUserByID: %v", err)
		return "", nil
	}
	return sessionUID, nil
}

// SignedInUserToken returns the user of the request, the API token used
// (nil for sessions and basic auth) and true for the basic auth. The
// user of a token bound to an organization or a project never has the
// superadmin profile.
func SignedInUserToken(req *http.Request, sessionUID string) (*user.User, *token.Token, bool) {
	uid, t := signedIn(req, sessionUID)
	if uid == "" {
		u, basic := basicAuthUser(req)
		return u, nil, basic
	}
	u, err := database.Instance().Driver.GetUser(uid)
	if err != nil {
		log.Error(4, "GetUser Error: %v", err)
		return nil, nil, false
	}
	if t != nil && t.IsScoped() {
		u.RemoveAdmin()
	}
	return &u, t, false
}

// SignedInUser returns the user object of signed user.
// It returns a bool value to indicate whether user uses basic auth or not.
func SignedInUser(req *http.Request, sessionUID string) (*user.User, bool) {
	u, _, basic := SignedInUserToken(req, sessionUID)
	return u, basic
}

// basicAuthUser verifies the basic auth of the request with the password
// providers.
func basicAuthUser(req *http.Request) (*user.User, bool) {
	var u user.User
	var err error
	db := database.Instance().Driver

	baHead := req.Header.Get("Authorization")
	if len(baHead) == 0 {
		return nil, false
	}
	auths := strings.Fields(baHead)
	if len(auths) != 2 || auths[0] != "Basic" {
		return nil, false
	}
	uname, passwd, _ := utils.BasicAuthDecode(auths[1])
	onlyuser_val, serr := db.GetSettingByKey(
		setting.SYSTEM_SIGNIN_ONLY_USERVALIDATION)
	if serr == nil && onlyuser_val.IsEnabled() {
		u, err = db.GetUserByName(uname)
	} else if r := Default(); r != nil {
		var pu *user.User
		pu, err = r.PasswordLogin(req.Context(), "", uname, passwd)
		if pu != nil {
			u = *pu
		}
	} else {
		u, err = db.SignIn(uname, passwd)
	}
	if err != nil {
		log.Error(4, "SignIn error : %v", err)
		return nil, false
	}
	return &u, true
}
