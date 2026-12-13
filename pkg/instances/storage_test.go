/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package instances

import (
	"strings"
	"testing"
)

func storageConf(nsPath, s3Endpoint string, extra map[string]interface{}) map[string]interface{} {
	backends := map[string]interface{}{
		"pub": map[string]interface{}{"type": "s3", "s3": map[string]interface{}{
			"endpoint": s3Endpoint, "bucket": "ns", "secret_key": "***",
			"namespace_buckets": map[string]interface{}{"external": map[string]interface{}{
				"site": map[string]interface{}{"bucket": "shared", "prefix": "web"}}}}},
	}
	for k, v := range extra {
		backends[k] = v
	}
	return map[string]interface{}{"storage": map[string]interface{}{
		"type": "dir", "namespace_path": nsPath, "artefact_path": "/a", "storage_path": "/s",
		"namespace_backends": backends}}
}

func TestCompareStorage(t *testing.T) {
	own := storageConf("/srv/ns", "s3.internal:9000", nil)
	l := StorageLayout(own)
	if l["pub.external.site"] != "shared/web" || l["pub.s3.endpoint"] != "s3.internal:9000" || l["default.namespace_path"] != "/srv/ns" {
		t.Fatalf("layout: %v", l)
	}
	for k := range l {
		if strings.Contains(k, "secret") {
			t.Fatal("credentials in the layout")
		}
	}
	same := View{Instance: Instance{ID: "b", Hostname: "h2", Config: storageConf("/srv/ns", "s3.internal:9000", nil)}, Alive: true}
	if d := CompareStorage(own, []View{same}); len(d) != 0 {
		t.Fatalf("same storage: %v", d)
	}
	other := View{Instance: Instance{ID: "c", Hostname: "h3", Config: storageConf("/mnt/ns", "rustfs:9000",
		map[string]interface{}{"local": map[string]interface{}{"type": "dir", "path": "/x"}})}, Alive: true}
	d := CompareStorage(own, []View{other})
	joined := strings.Join(d, "\n")
	if len(d) != 3 || !strings.Contains(joined, "same shared filesystem") || !strings.Contains(joined, "rustfs:9000") ||
		!strings.Contains(joined, "backend local not configured here") {
		t.Fatalf("differences: %v", d)
	}
	// The stopped instances aren't compared.
	other.Alive = false
	if d := CompareStorage(own, []View{other}); len(d) != 0 {
		t.Fatal("stopped instance compared")
	}
}
