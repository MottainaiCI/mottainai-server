/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package instances

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Consistency of the storage between the instances: all the instances
// must see the same backends with the same names (a namespace stores
// only the name of its backend). Every instance compares its layout
// (types, directories, endpoints, buckets and prefixes, no credentials)
// with the configuration registered by the other running instances. The
// differences are warnings: the same storage could be reached with
// another path (mount point of a shared filesystem) or endpoint (other
// network).

// StorageLayout returns the layout of the storage of a configuration
// (map of the registered configuration): "<backend>.<field>" -> value.
func StorageLayout(conf map[string]interface{}) map[string]string {
	ans := map[string]string{}
	st, _ := conf["storage"].(map[string]interface{})
	if st == nil {
		return ans
	}
	str := func(m map[string]interface{}, k string) string {
		if v, ok := m[k]; ok && v != nil {
			return strings.TrimSpace(fmt.Sprint(v))
		}
		return ""
	}
	addS3 := func(name string, s3 map[string]interface{}) {
		if s3 == nil {
			return
		}
		for _, k := range []string{"endpoint", "bucket", "prefix", "bucket_per_org", "bucket_prefix"} {
			if v := str(s3, k); v != "" && v != "false" {
				ans[name+".s3."+k] = v
			}
		}
		nb, _ := s3["namespace_buckets"].(map[string]interface{})
		ext, _ := nb["external"].(map[string]interface{})
		for e, v := range ext {
			m, _ := v.(map[string]interface{})
			b := str(m, "bucket")
			if b == "" {
				b = e
			}
			ans[name+".external."+e] = strings.Trim(b+"/"+str(m, "prefix"), "/")
		}
	}
	typ := str(st, "type")
	if typ == "" {
		typ = "dir"
	}
	ans["default.type"] = typ
	if typ == "s3" {
		s3, _ := st["s3"].(map[string]interface{})
		addS3("default", s3)
	} else {
		ans["default.namespace_path"] = str(st, "namespace_path")
	}
	// Artefacts and storages are on the default backend.
	for _, k := range []string{"artefact_path", "storage_path"} {
		if typ != "s3" {
			ans["default."+k] = str(st, k)
		}
	}
	nbs, _ := st["namespace_backends"].(map[string]interface{})
	for name, v := range nbs {
		m, _ := v.(map[string]interface{})
		t := str(m, "type")
		if t == "" {
			t = "dir"
		}
		ans[name+".type"] = t
		if t == "s3" {
			s3, _ := m["s3"].(map[string]interface{})
			addS3(name, s3)
		} else {
			ans[name+".path"] = str(m, "path")
		}
	}
	return ans
}

// isPath returns true for the fields that could differ for the same
// storage (directories: mount points).
func isPath(k string) bool {
	return strings.HasSuffix(k, ".path") || strings.HasSuffix(k, "_path")
}

// CompareStorage returns the differences between the layout of the
// configuration and the layouts of the other running instances.
func CompareStorage(own map[string]interface{}, others []View) []string {
	mine := StorageLayout(own)
	ans := []string{}
	for _, o := range others {
		if !o.Alive || o.Config == nil {
			continue
		}
		theirs := StorageLayout(o.Config)
		keys := map[string]bool{}
		for k := range mine {
			keys[k] = true
		}
		for k := range theirs {
			keys[k] = true
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		who := fmt.Sprintf("instance %s (%s)", o.ID, o.Hostname)
		// A backend configured only on an instance: one message.
		missing := map[string]bool{}
		for _, k := range sorted {
			if name, ok := strings.CutSuffix(k, ".type"); ok && (mine[k] == "" || theirs[k] == "") {
				missing[name] = true
				where := "here"
				if theirs[k] == "" {
					where = "there"
				}
				ans = append(ans, fmt.Sprintf("%s: backend %s not configured %s", who, name, where))
			}
		}
		for _, k := range sorted {
			a, b := mine[k], theirs[k]
			if a == b || missing[strings.SplitN(k, ".", 2)[0]] {
				continue
			}
			switch {
			case a == "":
				ans = append(ans, fmt.Sprintf("%s: %s=%q not configured here", who, k, b))
			case b == "":
				ans = append(ans, fmt.Sprintf("%s: %s=%q not configured there", who, k, a))
			case isPath(k):
				ans = append(ans, fmt.Sprintf("%s: %s %q here, %q there (the same shared filesystem?)", who, k, a, b))
			default:
				ans = append(ans, fmt.Sprintf("%s: %s %q here, %q there", who, k, a, b))
			}
		}
	}
	return ans
}

// CheckStorage compares the storage of the running instance with the
// other running instances and stores the differences in the instance.
func (r *Registry) CheckStorage() ([]string, error) {
	r.mu.Lock()
	id, conf := r.instance.ID, r.instance.Config
	r.mu.Unlock()
	list, err := List(r.Store, Filter{Status: StatusRunning})
	if err != nil {
		return nil, err
	}
	others := []View{}
	for _, v := range list {
		if v.ID != id {
			// The configuration of the other instances.
			if full, err := Get(r.Store, v.ID); err == nil && full != nil {
				others = append(others, *full)
			}
		}
	}
	diff := CompareStorage(conf, others)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.instance.StorageWarnings = diff
	r.instance.StorageCheckedTime = time.Now().UTC().Format(time.RFC3339)
	return diff, r.save()
}
