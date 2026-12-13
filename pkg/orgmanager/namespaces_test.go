/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	namespace "github.com/MottainaiCI/mottainai-server/pkg/namespace"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	storage "github.com/MottainaiCI/mottainai-server/pkg/storage"
)

// setupAcme creates the organization acme (manager alice, members bob
// and carol) with the project ci (bob member).
func setupAcme(t *testing.T) (*Manager, map[string]string, blobstore.Backend) {
	t.Helper()
	m, _, u := newManager(t)
	alice := Actor{ID: u["alice"]}
	if _, err := m.CreateOrganization(alice, "acme", ""); err != nil {
		t.Fatal(err)
	}
	m.SetOrganizationRole(alice, "acme", u["bob"], "member")
	m.SetOrganizationRole(alice, "acme", u["carol"], "member")
	if _, err := m.CreateProject(alice, "acme", ProjectSpec{Name: "ci"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetProjectRole(alice, "acme", "ci", u["bob"], "member"); err != nil {
		t.Fatal(err)
	}
	store := blobstore.NewDirBackend(map[blobstore.Area]string{
		blobstore.AreaArtefacts:  t.TempDir(),
		blobstore.AreaNamespaces: t.TempDir(),
		blobstore.AreaStorages:   t.TempDir(),
	})
	return m, u, store
}

func putFile(t *testing.T, s blobstore.Backend, area blobstore.Area, key, data string) {
	t.Helper()
	if err := s.Put(context.Background(), area, key, strings.NewReader(data), int64(len(data))); err != nil {
		t.Fatal(err)
	}
}

func TestNamespaces(t *testing.T) {
	m, u, store := setupAcme(t)
	alice := Actor{ID: u["alice"]}
	bob := Actor{ID: u["bob"]}
	carol := Actor{ID: u["carol"]}
	dave := Actor{ID: u["dave"]}
	anonymous := Actor{}

	// carol isn't associated to the project: no user namespaces.
	if _, err := m.CreateNamespace(carol, NamespaceSpec{Organization: "acme", Project: "ci", Name: "x"}, store); err == nil {
		t.Fatal("expected error for an user not associated to the project")
	}
	// bob can't create project namespaces.
	if _, err := m.CreateNamespace(bob, NamespaceSpec{Organization: "acme", Project: "ci",
		Scope: namespace.ScopeProject, Name: "x"}, store); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}

	mine, err := m.CreateNamespace(bob, NamespaceSpec{Organization: "acme", Project: "ci", Name: "repo"}, store)
	if err != nil {
		t.Fatal(err)
	}
	if mine.Path != "acme/ci/users/bob/repo" || mine.Ref != "acme/ci/~bob/repo" {
		t.Fatalf("unexpected user namespace %+v", mine)
	}
	if _, err := m.CreateNamespace(bob, NamespaceSpec{Organization: "acme", Project: "ci", Name: "repo"}, store); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}

	pns, err := m.CreateNamespace(alice, NamespaceSpec{Organization: "acme", Project: "ci",
		Scope: namespace.ScopeProject, Name: "stable"}, store)
	if err != nil {
		t.Fatal(err)
	}
	if pns.Path != "acme/ci/ns/stable" {
		t.Fatalf("unexpected project namespace path %s", pns.Path)
	}

	// The manager creates a namespace for carol.
	cns, err := m.CreateNamespace(alice, NamespaceSpec{Organization: "acme", Project: "ci",
		Owner: "carol", Name: "dev"}, store)
	if err != nil || cns.Owner != u["carol"] {
		t.Fatalf("unexpected namespace for carol %+v %v", cns, err)
	}

	// References
	rc := RefContext{OrgID: mine.OrgID, ProjectID: mine.ProjectID, UserID: u["bob"]}
	for _, ref := range []string{mine.ID, "acme/ci/users/bob/repo", "acme/ci/~bob/repo", "~/repo", "~bob/repo"} {
		n, err := m.LookupNamespace(ref, rc)
		if err != nil || n.ID != mine.ID {
			t.Fatalf("reference %s: %+v %v", ref, n, err)
		}
	}
	for _, ref := range []string{"stable", "acme/ci/stable", "acme/ci/ns/stable"} {
		n, err := m.LookupNamespace(ref, rc)
		if err != nil || n.ID != pns.ID {
			t.Fatalf("reference %s: %+v %v", ref, n, err)
		}
	}
	if _, err := m.LookupNamespace("../x", rc); err == nil {
		t.Fatal("expected invalid reference")
	}

	perm := func(a Actor, id string) acl.Perm {
		n, err := m.getNamespace(id)
		if err != nil {
			t.Fatal(err)
		}
		return m.NamespacePermission(a, n)
	}
	if perm(bob, mine.ID) != acl.PermAdmin || perm(carol, mine.ID) != acl.PermNone ||
		perm(alice, mine.ID) != acl.PermAdmin || perm(bob, pns.ID) != acl.PermRead ||
		perm(carol, pns.ID) != acl.PermNone {
		t.Fatal("unexpected namespace permissions")
	}

	// bob shares its namespace with carol (same organization), not with
	// dave (external).
	entries := []acl.Entry{{Subject: acl.SubjectUser, ID: "dave", Perm: "read"}}
	if _, err := m.UpdateNamespace(bob, mine.ID, rc, NamespaceUpdate{ACL: &entries}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	entries = []acl.Entry{{Subject: acl.SubjectUser, ID: "carol", Perm: "write"}}
	if _, err := m.UpdateNamespace(bob, mine.ID, rc, NamespaceUpdate{ACL: &entries}); err != nil {
		t.Fatal(err)
	}
	if perm(carol, mine.ID) != acl.PermWrite || perm(dave, mine.ID) != acl.PermNone {
		t.Fatal("unexpected permissions after the ACL")
	}

	// Public: read for everyone.
	public := namespace.VisibilityPublic
	ttl := 60
	if _, err := m.UpdateNamespace(bob, mine.ID, rc, NamespaceUpdate{Visibility: &public,
		Cache: &namespace.CacheOptions{TTL: &ttl, Rules: []namespace.CacheRule{{Pattern: `\.json$`, TTL: 0}}}}); err != nil {
		t.Fatal(err)
	}
	if perm(dave, mine.ID) != acl.PermRead || perm(anonymous, mine.ID) != acl.PermRead {
		t.Fatal("public namespaces are readable by everyone")
	}
	n, _ := m.getNamespace(mine.ID)
	if cc := n.CacheControl("/a.tar", 300); cc != "public, max-age=60" {
		t.Fatalf("unexpected cache control %s", cc)
	}
	if cc := n.CacheControl("/index.json", 300); cc != "public, no-cache" {
		t.Fatalf("unexpected cache control %s", cc)
	}

	// Tag: the namespace becomes equal to the artefacts of the task.
	putFile(t, store, blobstore.AreaArtefacts, "acme/ci/users/bob/t1/a.txt", "aaa")
	putFile(t, store, blobstore.AreaArtefacts, "acme/ci/users/bob/t1/b.txt", "bbb")
	putFile(t, store, blobstore.AreaNamespaces, "acme/ci/users/bob/repo/old.txt", "old")
	task := TaskArtefacts{TaskID: "t1", Key: "acme/ci/users/bob/t1", ProjectID: mine.ProjectID}
	r, err := m.PublishArtefacts(context.Background(), bob, "~/repo", rc, task, true, nil, store)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Copied, []string{"/a.txt", "/b.txt"}) || !reflect.DeepEqual(r.Deleted, []string{"/old.txt"}) {
		t.Fatalf("unexpected tag report %+v", r)
	}
	// Second tag with a changed file: only the changed file is copied.
	putFile(t, store, blobstore.AreaArtefacts, "acme/ci/users/bob/t1/b.txt", "BBB")
	r, err = m.PublishArtefacts(context.Background(), bob, "~/repo", rc, task, true, nil, store)
	if err != nil || !reflect.DeepEqual(r.Copied, []string{"/b.txt"}) || r.Unchanged != 1 {
		t.Fatalf("unexpected second tag report %+v %v", r, err)
	}
	// carol (write via ACL) can't publish on the project namespace.
	if _, err := m.PublishArtefacts(context.Background(), carol, "stable", rc, task, true, nil, store); err == nil {
		t.Fatal("expected error")
	}

	// Sync between namespaces: alice syncs stable from bob's namespace.
	r, err = m.SyncNamespace(context.Background(), alice, "stable", rc,
		NamespaceSyncSpec{Source: "~bob/repo", SyncOptions: blobstore.SyncOptions{Delete: true}}, store)
	if err != nil || len(r.Copied) != 2 {
		t.Fatalf("unexpected sync report %+v %v", r, err)
	}

	// Aliases are unique in the installation.
	if _, err := m.SetAlias(bob, "repo", AliasSpec{Namespace: "~/repo"}, rc); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetAlias(alice, "repo", AliasSpec{Namespace: "stable"}, rc); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	if _, err := m.SetAlias(bob, "Bad/Alias", AliasSpec{Namespace: "~/repo"}, rc); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	if n, err := m.ResolveAlias("repo"); err != nil || n.ID != mine.ID {
		t.Fatalf("unexpected alias resolution %+v %v", n, err)
	}
	if err := m.DeleteAlias(carol, "repo"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}

	// The delete of the namespace removes the aliases.
	if err := m.DeleteNamespace(bob, "~/repo", rc, store); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ResolveAlias("repo"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestStorages(t *testing.T) {
	m, u, store := setupAcme(t)
	alice := Actor{ID: u["alice"]}
	bob := Actor{ID: u["bob"]}
	carol := Actor{ID: u["carol"]}

	if _, err := m.CreateProject(alice, "acme", ProjectSpec{Name: "web"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateStorage(bob, StorageSpec{Organization: "acme", Scope: storage.ScopeOrg, Name: "x"}, store); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}

	paths := map[string]StorageSpec{
		"org/acme/_org/shared":         {Organization: "acme", Scope: storage.ScopeOrg, Name: "shared"},
		"org/acme/ci/cache":            {Organization: "acme", Project: "ci", Scope: storage.ScopeProject, Name: "cache"},
		"org/acme/ci/users/alice/mine": {Organization: "acme", Project: "ci", Name: "mine"},
		"users/alice/personal":         {Name: "personal"},
	}
	ids := map[string]string{}
	for p, spec := range paths {
		s, err := m.CreateStorage(alice, spec, store)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if s.Path != p {
			t.Fatalf("unexpected path %s instead of %s", s.Path, p)
		}
		ids[p] = s.ID
	}

	bs, err := m.CreateStorage(bob, StorageSpec{Organization: "acme", Project: "ci", Name: "bobcache"}, store)
	if err != nil {
		t.Fatal(err)
	}
	if !bs.OwnerTasksOnly {
		t.Fatal("the user storages are reserved to the tasks of the owner by default")
	}

	cache, _ := m.getStorage(ids["org/acme/ci/cache"])
	webP, _ := m.Driver.GetProjectByName(cache.OrgID, "web")

	// Tasks of the project ci can use the cache; web only after the
	// update of the projects.
	if err := m.TaskStorageAccess(cache, u["bob"], cache.ProjectID, ""); err != nil {
		t.Fatal(err)
	}
	if err := m.TaskStorageAccess(cache, u["carol"], webP.ID, ""); err == nil {
		t.Fatal("expected error for the project web")
	}
	if _, err := m.SetStorageProjects(bob, cache.ID, RefContext{}, []string{"web"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if _, err := m.SetStorageProjects(alice, cache.ID, RefContext{}, []string{"web"}); err != nil {
		t.Fatal(err)
	}
	cache, _ = m.getStorage(cache.ID)
	if err := m.TaskStorageAccess(cache, u["carol"], webP.ID, ""); err != nil {
		t.Fatal(err)
	}

	// The user storage of bob is reserved to the tasks of bob.
	bst, _ := m.getStorage(bs.ID)
	if err := m.TaskStorageAccess(bst, u["alice"], bst.ProjectID, ""); err == nil {
		t.Fatal("expected error for the tasks of other users")
	}

	// ACL with an agent token: only the agent listed downloads it.
	tok, err := m.CreateAgentToken(alice, "acme", AgentTokenSpec{Name: "runner"})
	if err != nil {
		t.Fatal(err)
	}
	entries := []acl.Entry{{Subject: acl.SubjectAgent, ID: tok.ID, Perm: "read"},
		{Subject: acl.SubjectUser, ID: u["carol"], Perm: "read"}}
	if _, err := m.UpdateStorage(alice, cache.ID, RefContext{}, StorageUpdate{ACL: &entries}); err != nil {
		t.Fatal(err)
	}
	cache, _ = m.getStorage(cache.ID)
	if err := m.TaskStorageAccess(cache, u["bob"], cache.ProjectID, "other-token"); err == nil {
		t.Fatal("expected error for an agent not listed")
	}
	if err := m.TaskStorageAccess(cache, u["bob"], cache.ProjectID, tok.ID); err != nil {
		t.Fatal(err)
	}
	if m.StoragePermission(carol, cache) != acl.PermRead {
		t.Fatal("carol must read the storage with the ACL")
	}

	// Clone in the project web.
	putFile(t, store, blobstore.AreaStorages, "org/acme/ci/cache/data.bin", "data")
	rc := RefContext{OrgID: cache.OrgID, ProjectID: cache.ProjectID, UserID: u["alice"]}
	cl, report, err := m.CloneStorage(context.Background(), alice, "cache", rc,
		StorageSpec{Project: "web", Scope: storage.ScopeProject}, store)
	if err != nil {
		t.Fatal(err)
	}
	if cl.Path != "org/acme/web/cache" || len(report.Copied) != 1 || cl.ClonedFrom != cache.ID {
		t.Fatalf("unexpected clone %+v %+v", cl, report)
	}
}

func TestSchedulers(t *testing.T) {
	m, u, _ := setupAcme(t)
	org, _ := m.GetOrganization("acme")
	// The schedulers use tokens of the organization.
	if _, err := m.SchedulerHeartbeat(Actor{ID: u["alice"]}, "s1", queues.SchedulerHeartbeat{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden without an organization token, got %v", err)
	}
	alice := Actor{ID: u["alice"]}.WithScope(org.ID, "")
	bob := Actor{ID: u["bob"]}.WithScope(org.ID, "")

	hb := queues.SchedulerHeartbeat{Organization: "acme", Hostname: "sched1",
		Config: queues.SchedulerQueues{Queues: []string{"lxd", "docker"}}}
	if _, err := m.SchedulerHeartbeat(bob, "s1", hb); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	as, err := m.SchedulerHeartbeat(alice, "s1", hb)
	if err != nil || as.Override || !reflect.DeepEqual(as.Queues, []string{"lxd", "docker"}) {
		t.Fatalf("unexpected assignment %+v %v", as, err)
	}

	list, err := m.ListSchedulers(alice, "acme")
	if err != nil || len(list) != 1 || !list[0].Alive {
		t.Fatalf("unexpected schedulers %+v %v", list, err)
	}
	if _, err := m.ListSchedulers(bob, "acme"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}

	// Runtime remapping.
	if _, err := m.SetSchedulerQueues(alice, "acme", "s1",
		queues.SchedulerQueues{Queues: []string{"arm64"}, Excluded: []string{"docker"}}); err != nil {
		t.Fatal(err)
	}
	as, err = m.SchedulerHeartbeat(alice, "s1", hb)
	if err != nil || !as.Override || !reflect.DeepEqual(as.Queues, []string{"arm64"}) {
		t.Fatalf("unexpected assignment after the override %+v %v", as, err)
	}
	if _, err := m.ClearSchedulerQueues(alice, "acme", "s1"); err != nil {
		t.Fatal(err)
	}
	as, _ = m.SchedulerHeartbeat(alice, "s1", hb)
	if as.Override {
		t.Fatal("override not removed")
	}
	if err := m.DeleteScheduler(alice, "acme", "s1"); err != nil {
		t.Fatal(err)
	}
}
