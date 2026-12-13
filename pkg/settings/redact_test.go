/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"strings"
	"testing"
)

func TestRedactedMap(t *testing.T) {
	c := &Config{}
	c.Web.SessionKey = "sess"
	c.Web.WebHookToken = "wh"
	c.Web.WebHookGitHubTokenUser = "bot"
	c.Web.TokenMaxTTL = "720h"
	c.Storage.EncryptionKey = "enc"
	c.Storage.S3.AccessKey = "ak"
	c.Storage.S3.SecretKey = "sk"
	c.Database.Password = "dbpass"
	c.Database.MongoURI = "mongodb://user:pass@host1:27017/?replicaSet=rs0"
	c.Database.Endpoints = []string{"http://root:pwd@arango:8529"}
	c.Agent.Token = "mta_x_y"
	c.Agent.TokenFile = "/etc/token"
	c.General.TLSKey = "/etc/tls.key"
	c.Auth.Providers = []AuthProviderConfig{{}}
	c.Auth.Providers[0].OAuth.ClientSecret = "cs"
	c.Auth.Providers[0].LDAP.BindPassword = "bp"

	m, err := c.RedactedMap()
	if err != nil {
		t.Fatal(err)
	}
	get := func(path ...string) interface{} {
		var cur interface{} = m
		for _, p := range path {
			cur = cur.(map[string]interface{})[p]
		}
		return cur
	}
	for _, p := range [][]string{
		{"web", "session_key"}, {"web", "webhook_token"},
		{"storage", "encryption_key"}, {"storage", "s3", "access_key"}, {"storage", "s3", "secret_key"},
		{"db", "db_password"}, {"agent", "token"},
	} {
		if v := get(p...); v != redactedSecret {
			t.Errorf("%v not redacted: %v", p, v)
		}
	}
	for p, want := range map[string][]string{
		"bot":          {"web", "github_token_user"},
		"720h":         {"web", "token_max_ttl"},
		"/etc/token":   {"agent", "token_file"},
		"/etc/tls.key": {"general", "tls_key"},
	} {
		if v := get(want...); v != p {
			t.Errorf("%v changed: %v", want, v)
		}
	}
	uri := get("db", "mongo_uri").(string)
	if strings.Contains(uri, "pass@") || !strings.Contains(uri, "user:"+redactedSecret+"@host1") {
		t.Errorf("mongo uri not redacted: %s", uri)
	}
	ep := get("db", "db_endpoints").([]interface{})[0].(string)
	if strings.Contains(ep, "pwd") {
		t.Errorf("endpoint not redacted: %s", ep)
	}
	if v := get("auth", "providers").([]interface{})[0].(map[string]interface{})["oauth"].(map[string]interface{})["client_secret"]; v != redactedSecret {
		t.Errorf("oauth client secret not redacted: %v", v)
	}
	if v := get("auth", "providers").([]interface{})[0].(map[string]interface{})["ldap"].(map[string]interface{})["bind_password"]; v != redactedSecret {
		t.Errorf("ldap bind password not redacted: %v", v)
	}
	if c.Web.SessionKey != "sess" {
		t.Errorf("original config modified")
	}
}
