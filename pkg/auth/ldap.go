/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package auth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	ldap "github.com/go-ldap/ldap/v3"
)

// LDAPConn is the subset of the LDAP connection used by the provider
// (replaced by the tests).
type LDAPConn interface {
	Bind(username, password string) error
	Search(req *ldap.SearchRequest) (*ldap.SearchResult, error)
	Close() error
}

// LDAPProvider verifies user and password with a LDAP server: the user
// is searched with the service account and the password is verified
// with a bind as the DN of the user.
type LDAPProvider struct {
	cfg  setting.AuthProviderConfig
	Dial func(cfg setting.LDAPConfig) (LDAPConn, error)
}

func NewLDAPProvider(cfg setting.AuthProviderConfig) *LDAPProvider {
	l := &cfg.LDAP
	if l.UserFilter == "" {
		l.UserFilter = "(uid=%s)"
	}
	if l.AttrUsername == "" {
		l.AttrUsername = "uid"
	}
	if l.AttrEmail == "" {
		l.AttrEmail = "mail"
	}
	if l.AttrName == "" {
		l.AttrName = "cn"
	}
	if l.TimeoutSec <= 0 {
		l.TimeoutSec = 10
	}
	return &LDAPProvider{cfg: cfg, Dial: dialLDAP}
}

func (p *LDAPProvider) Info() ProviderInfo {
	return ProviderInfo{Name: p.cfg.Name, Type: setting.AuthProviderLDAP,
		Label: label(p.cfg, "LDAP"), Kind: KindPassword, LinkOnly: p.cfg.LinkOnly}
}

func tlsConfig(cfg setting.LDAPConfig, host string) (*tls.Config, error) {
	t := &tls.Config{ServerName: host, InsecureSkipVerify: cfg.InsecureSkipVerify, MinVersion: tls.VersionTLS12}
	if cfg.CACertFile != "" {
		data, err := os.ReadFile(cfg.CACertFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(data) {
			return nil, fmt.Errorf("invalid CA certificate %s", cfg.CACertFile)
		}
		t.RootCAs = pool
	}
	return t, nil
}

func dialLDAP(cfg setting.LDAPConfig) (LDAPConn, error) {
	host := cfg.URL
	if i := strings.Index(host, "://"); i >= 0 {
		host = host[i+3:]
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	tc, err := tlsConfig(cfg, host)
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(cfg.TimeoutSec) * time.Second
	conn, err := ldap.DialURL(cfg.URL, ldap.DialWithTLSConfig(tc),
		ldap.DialWithDialer(&net.Dialer{Timeout: timeout}))
	if err != nil {
		return nil, err
	}
	conn.SetTimeout(timeout)
	if cfg.StartTLS {
		if err := conn.StartTLS(tc); err != nil {
			conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

// Authenticate searches the user and verifies its password.
func (p *LDAPProvider) Authenticate(ctx context.Context, username, password string) (*Identity, error) {
	// An empty password is an anonymous bind on many servers: never
	// accepted.
	if username == "" || password == "" {
		return nil, ErrInvalidCredentials
	}
	cfg := p.cfg.LDAP
	conn, err := p.Dial(cfg)
	if err != nil {
		return nil, fmt.Errorf("ldap server not available: %w", err)
	}
	defer conn.Close()

	if cfg.BindDN != "" {
		if err := conn.Bind(cfg.BindDN, cfg.BindPassword); err != nil {
			return nil, fmt.Errorf("ldap service bind failed: %w", err)
		}
	}

	filter := fmt.Sprintf(cfg.UserFilter, ldap.EscapeFilter(username))
	res, err := conn.Search(ldap.NewSearchRequest(cfg.BaseDN,
		ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, cfg.TimeoutSec, false,
		filter, []string{"dn", cfg.AttrUsername, cfg.AttrEmail, cfg.AttrName}, nil))
	if err != nil {
		var le *ldap.Error
		if errors.As(err, &le) && le.ResultCode == ldap.LDAPResultNoSuchObject {
			return nil, ErrInvalidCredentials
		}
		return nil, fmt.Errorf("ldap search failed: %w", err)
	}
	if len(res.Entries) != 1 {
		return nil, ErrInvalidCredentials
	}
	entry := res.Entries[0]
	if err := conn.Bind(entry.DN, password); err != nil {
		return nil, ErrInvalidCredentials
	}

	login := entry.GetAttributeValue(cfg.AttrUsername)
	if login == "" {
		login = username
	}
	return &Identity{
		Provider: p.cfg.Name,
		ID:       entry.DN,
		Username: login,
		Email:    entry.GetAttributeValue(cfg.AttrEmail),
		Name:     entry.GetAttributeValue(cfg.AttrName),
	}, nil
}
