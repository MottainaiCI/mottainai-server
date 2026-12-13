/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apidocs

import (
	"encoding/json"
	"strings"
	"testing"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func TestConvertPath(t *testing.T) {
	p, params := convertPath("/api/orgs/:org/projects/:project")
	if p != "/api/orgs/{org}/projects/{project}" || len(params) != 2 || params[1] != "project" {
		t.Fatalf("unexpected %s %v", p, params)
	}
}

func TestBuild(t *testing.T) {
	config := setting.NewConfig(nil)
	config.Unmarshal()
	config.GetWeb().AppURL = "https://ci.example.org/mottainai"
	config.GetWeb().AppSubURL = "/mottainai"

	sw := Build(config, v1.Schema.Groups())
	if sw.Host != "ci.example.org" || sw.BasePath != "/mottainai" || sw.Schemes[0] != "https" {
		t.Fatalf("unexpected host info %s %s %v", sw.Host, sw.BasePath, sw.Schemes)
	}
	item, ok := sw.Paths.Paths["/api/v1/namespaces/{id}/sync"]
	if !ok || item.Post == nil || len(item.Post.Parameters) != 2 {
		t.Fatalf("missing namespace sync route: %+v", item)
	}
	if _, ok := sw.Paths.Paths["/api/v1/stats/daily"]; !ok {
		t.Fatal("missing stats daily route")
	}
	// hide_internal is enabled by default
	for p := range sw.Paths.Paths {
		if strings.HasPrefix(p, "/api/v1/schedulers") || strings.HasPrefix(p, "/api/v1/queues") {
			t.Fatalf("internal route exposed %s", p)
		}
	}

	// include/exclude
	config.GetSwagger().Include = []string{"orgs", "stats", "auth"}
	config.GetSwagger().Exclude = []string{"stats"}
	sw = Build(config, v1.Schema.Groups())
	tags := []string{}
	for _, tag := range sw.Tags {
		tags = append(tags, tag.Name)
	}
	if strings.Join(tags, ",") != "auth,orgs" {
		t.Fatalf("unexpected tags %v", tags)
	}

	doc := NewDoc(config, v1.Schema.Groups())
	if !json.Valid([]byte(doc.ReadDoc())) {
		t.Fatal("invalid json")
	}
}
