/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package githubapp

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	ggithub "github.com/google/go-github/v93/github"
)

// HTTPClient is the client used for the GitHub requests (replaced by the
// tests).
var HTTPClient = &http.Client{Timeout: 60 * time.Second}

func newGitHub(apiBase string, token string) (*ggithub.Client, error) {
	opts := []ggithub.ClientOptionsFunc{ggithub.WithHTTPClient(HTTPClient)}
	if token != "" {
		opts = append(opts, ggithub.WithAuthToken(token))
	}
	if apiBase != DefaultAPIURL {
		opts = append(opts, ggithub.WithURLs(&apiBase, &apiBase))
	}
	return ggithub.NewClient(opts...)
}

// ParsePrivateKey parses the PEM private key of an app.
func ParsePrivateKey(data string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(data))
	if block == nil {
		return nil, errors.New("invalid private key: PEM block not found")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("invalid private key: %w", err)
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("invalid private key: RSA key expected")
	}
	return rk, nil
}

// Client is the GitHub API of an app with its decrypted credentials.
type Client struct {
	App          *App
	Key          *rsa.PrivateKey
	ClientSecret string
}

// JWT returns the token of the app (RS256, valid 9 minutes).
func (c *Client) JWT(now time.Time) (string, error) {
	if c.Key == nil || c.App.AppID == 0 {
		return "", errors.New("the app has no private key or app id")
	}
	enc := base64.RawURLEncoding
	header := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, _ := json.Marshal(map[string]interface{}{
		// 60 seconds in the past against the clock drift.
		"iat": now.Add(-60 * time.Second).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": fmt.Sprint(c.App.AppID),
	})
	payload := header + "." + enc.EncodeToString(claims)
	h := sha256.Sum256([]byte(payload))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.Key, crypto.SHA256, h[:])
	if err != nil {
		return "", err
	}
	return payload + "." + enc.EncodeToString(sig), nil
}

func (c *Client) appClient() (*ggithub.Client, error) {
	jwt, err := c.JWT(time.Now())
	if err != nil {
		return nil, err
	}
	return newGitHub(c.App.APIBase(), jwt)
}

type cachedToken struct {
	token   string
	expires time.Time
}

var (
	tokensMu sync.Mutex
	tokens   = map[string]cachedToken{}
)

// InstallationToken returns a token of the installation (cached until
// 5 minutes before the expiration).
func (c *Client) InstallationToken(ctx context.Context, installationID int64) (string, error) {
	key := c.App.ID + "-" + itoa(installationID)
	tokensMu.Lock()
	t, ok := tokens[key]
	tokensMu.Unlock()
	if ok && time.Until(t.expires) > 5*time.Minute {
		return t.token, nil
	}
	gh, err := c.appClient()
	if err != nil {
		return "", err
	}
	it, _, err := gh.Apps.CreateInstallationToken(ctx, installationID, nil)
	if err != nil {
		return "", fmt.Errorf("installation token: %w", err)
	}
	t = cachedToken{token: it.GetToken(), expires: it.GetExpiresAt().Time}
	tokensMu.Lock()
	tokens[key] = t
	tokensMu.Unlock()
	return t.token, nil
}

// ForgetTokens removes the cached tokens of an installation.
func ForgetTokens(appID string, installationID int64) {
	tokensMu.Lock()
	delete(tokens, appID+"-"+itoa(installationID))
	tokensMu.Unlock()
}

// GetInstallation returns the installation (app token).
func (c *Client) GetInstallation(ctx context.Context, installationID int64) (*ggithub.Installation, error) {
	gh, err := c.appClient()
	if err != nil {
		return nil, err
	}
	i, _, err := gh.Apps.GetInstallation(ctx, installationID)
	return i, err
}

// InstallationRepos returns the full names of the repositories that the
// installation can access.
func (c *Client) InstallationRepos(ctx context.Context, installationID int64) ([]string, error) {
	token, err := c.InstallationToken(ctx, installationID)
	if err != nil {
		return nil, err
	}
	gh, err := newGitHub(c.App.APIBase(), token)
	if err != nil {
		return nil, err
	}
	var ans []string
	opts := &ggithub.ListOptions{PerPage: 100}
	for {
		l, resp, err := gh.Apps.ListRepos(ctx, opts)
		if err != nil {
			return nil, err
		}
		for _, r := range l.Repositories {
			ans = append(ans, r.GetFullName())
		}
		if resp.NextPage == 0 {
			return ans, nil
		}
		opts.Page = resp.NextPage
	}
}

// ExchangeCode exchanges the OAuth code of the installation (request
// user authorization during installation) with an user token.
func (c *Client) ExchangeCode(ctx context.Context, code string) (string, error) {
	form := url.Values{"client_id": {c.App.ClientID}, "client_secret": {c.ClientSecret}, "code": {code}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.App.WebBase()+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var r struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return "", fmt.Errorf("oauth code exchange: %s", resp.Status)
	}
	if r.AccessToken == "" {
		return "", fmt.Errorf("oauth code exchange: %s %s", r.Error, r.Description)
	}
	return r.AccessToken, nil
}

// UserAccess returns the GitHub user of the token and true if the user
// can access the installation.
func (c *Client) UserAccess(ctx context.Context, userToken string, installationID int64) (login string, id int64, ok bool, err error) {
	gh, err := newGitHub(c.App.APIBase(), userToken)
	if err != nil {
		return "", 0, false, err
	}
	u, _, err := gh.Users.Get(ctx, "")
	if err != nil {
		return "", 0, false, err
	}
	opts := &ggithub.ListOptions{PerPage: 100}
	for {
		l, resp, err := gh.Apps.ListUserInstallations(ctx, opts)
		if err != nil {
			return u.GetLogin(), u.GetID(), false, err
		}
		for _, i := range l {
			if i.GetID() == installationID {
				return u.GetLogin(), u.GetID(), true, nil
			}
		}
		if resp.NextPage == 0 {
			return u.GetLogin(), u.GetID(), false, nil
		}
		opts.Page = resp.NextPage
	}
}

// ConvertManifest completes the manifest flow: it returns the
// configuration (with the credentials) of the app created by GitHub.
func ConvertManifest(ctx context.Context, apiBase, code string) (*ggithub.AppConfig, error) {
	gh, err := newGitHub(apiBase, "")
	if err != nil {
		return nil, err
	}
	cfg, _, err := gh.Apps.CompleteAppManifest(ctx, code)
	return cfg, err
}

// Installation client: check runs.

// CheckRun is the state of a check run to report.
type CheckRun struct {
	Name       string
	HeadSHA    string
	Status     string // queued, in_progress, completed
	Conclusion string // success, failure, cancelled, ...
	DetailsURL string
	ExternalID string
	Title      string
	Summary    string
}

// ReportCheckRun creates (id 0) or updates the check run and returns its
// id.
func (c *Client) ReportCheckRun(ctx context.Context, installationID int64, owner, repo string, id int64, r *CheckRun) (int64, error) {
	token, err := c.InstallationToken(ctx, installationID)
	if err != nil {
		return 0, err
	}
	gh, err := newGitHub(c.App.APIBase(), token)
	if err != nil {
		return 0, err
	}
	var out *ggithub.CheckRunOutput
	if r.Title != "" {
		out = &ggithub.CheckRunOutput{Title: ggithub.Ptr(r.Title), Summary: ggithub.Ptr(r.Summary)}
	}
	ptr := func(s string) *string {
		if s == "" {
			return nil
		}
		return ggithub.Ptr(s)
	}
	var completed *ggithub.Timestamp
	if r.Status == "completed" {
		completed = &ggithub.Timestamp{Time: time.Now()}
	}
	if id == 0 {
		cr, _, err := gh.Checks.CreateCheckRun(ctx, owner, repo, ggithub.CreateCheckRunOptions{
			Name: r.Name, HeadSHA: r.HeadSHA, DetailsURL: ptr(r.DetailsURL), ExternalID: ptr(r.ExternalID),
			Status: ptr(r.Status), Conclusion: ptr(r.Conclusion), CompletedAt: completed, Output: out,
		})
		if err != nil {
			return 0, err
		}
		return cr.GetID(), nil
	}
	_, _, err = gh.Checks.UpdateCheckRun(ctx, owner, repo, id, ggithub.UpdateCheckRunOptions{
		Name: r.Name, DetailsURL: ptr(r.DetailsURL), ExternalID: ptr(r.ExternalID),
		Status: ptr(r.Status), Conclusion: ptr(r.Conclusion), CompletedAt: completed, Output: out,
	})
	return id, err
}
