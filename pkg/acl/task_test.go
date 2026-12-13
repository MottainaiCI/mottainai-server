/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package acl

import "testing"

func TestTaskCanRead(t *testing.T) {
	entry := func(s, id, p string) Entry { return Entry{Subject: s, ID: id, Perm: p} }
	cases := []struct {
		name    string
		acl     *ResourceACL
		org     string
		project string
		exp     bool
	}{
		{"no acl", nil, "o1", "p1", false},
		{"other org", &ResourceACL{OrgID: "o2", Visibility: VisibilityPublic}, "o1", "p1", false},
		{"no project", &ResourceACL{OrgID: "o1", Visibility: VisibilityPublic}, "o1", "", false},
		{"no task org", &ResourceACL{OrgID: "", Visibility: VisibilityPublic}, "", "p1", false},
		{"private no entries", &ResourceACL{OrgID: "o1", Visibility: VisibilityPrivate}, "o1", "p1", false},
		{"internal", &ResourceACL{OrgID: "o1", Visibility: VisibilityInternal}, "o1", "p1", true},
		{"public", &ResourceACL{OrgID: "o1", Visibility: VisibilityPublic}, "o1", "p1", true},
		{"project read", &ResourceACL{OrgID: "o1", Visibility: VisibilityPrivate,
			Entries: []Entry{entry(SubjectProject, "p1", "read")}}, "o1", "p1", true},
		{"project admin", &ResourceACL{OrgID: "o1",
			Entries: []Entry{entry(SubjectProject, "p1", "admin")}}, "o1", "p1", true},
		{"other project", &ResourceACL{OrgID: "o1",
			Entries: []Entry{entry(SubjectProject, "p2", "write")}}, "o1", "p1", false},
		{"org entry", &ResourceACL{OrgID: "o1",
			Entries: []Entry{entry(SubjectOrg, "o1", "read")}}, "o1", "p1", true},
		{"other org entry", &ResourceACL{OrgID: "o1",
			Entries: []Entry{entry(SubjectOrg, "o2", "admin")}}, "o1", "p1", false},
		{"user entry", &ResourceACL{OrgID: "o1",
			Entries: []Entry{entry(SubjectUser, "p1", "admin")}}, "o1", "p1", false},
		{"invalid perm", &ResourceACL{OrgID: "o1",
			Entries: []Entry{entry(SubjectProject, "p1", "none")}}, "o1", "p1", false},
	}
	for _, c := range cases {
		if got := TaskCanRead(c.acl, c.org, c.project); got != c.exp {
			t.Errorf("%s: got %v, expected %v", c.name, got, c.exp)
		}
	}
}
