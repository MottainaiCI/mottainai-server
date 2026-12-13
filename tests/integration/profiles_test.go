/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	node "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	task "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	token "github.com/MottainaiCI/mottainai-server/pkg/token"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

// newUser creates a simple user and returns its id and API token.
func newUser(t *testing.T, name string) (string, string) {
	t.Helper()
	db := helpers.DB
	u := &user.User{Name: name, Email: name + "@example.org", Password: "pass"}
	id, err := db.Driver.InsertAndSaltUser(u)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := token.GenerateUserToken(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Driver.InsertToken(tok); err != nil {
		t.Fatal(err)
	}
	return id, tok.Key
}

// call executes the request with the token and decodes the JSON body in
// out (when not nil). It returns the status code.
func call(t *testing.T, method, path, tok string, out interface{}) int {
	t.Helper()
	req, err := http.NewRequest(method, helpers.Config.GetWeb().AppURL+path, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "token "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if out != nil && resp.StatusCode == 200 {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s %s: invalid body %q: %v", method, path, data, err)
		}
	}
	return resp.StatusCode
}

func taskIDs(l []task.Task) map[string]bool {
	ans := map[string]bool{}
	for _, t := range l {
		ans[t.ID] = true
	}
	return ans
}

// TestProfiles checks the profiles superadmin, manager and user over
// nodes, queues and tasks.
func TestProfiles(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	if err := helpers.StartServer(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	db := helpers.DB
	m := orgmanager.NewManager(db.Driver)
	fixtureNode := node.NodeDocID(helpers.Nodes[0].TokenID, helpers.Nodes[0].NodeID)
	tid := helpers.Tasks[0]
	admin := helpers.Tokens[0].Key

	bobID, bob := newUser(t, "bob")
	carolID, carol := newUser(t, "carol")

	// bob creates its organization: it becomes manager.
	other, err := m.CreateOrganization(orgmanager.Actor{ID: bobID}, "other", "")
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := db.Driver.GetUser(bobID); !u.IsManager() || u.IsAdmin() {
		t.Fatalf("bob must be manager only: %+v", u)
	}

	// --- Nodes: the manager sees only the nodes of its organizations.
	var nodesList []node.Node
	if code := call(t, "GET", "/api/v1/nodes", bob, &nodesList); code != 200 || len(nodesList) != 0 {
		t.Fatalf("bob: expected no nodes, got %d %v", code, nodesList)
	}
	if code := call(t, "GET", "/api/v1/nodes/"+fixtureNode, bob, nil); code != 403 {
		t.Fatalf("bob: expected 403 on a node of another organization, got %d", code)
	}
	if code := call(t, "DELETE", "/api/v1/nodes/"+fixtureNode, bob, nil); code != 403 {
		t.Fatalf("bob: expected 403 deleting a node of another organization, got %d", code)
	}
	if code := call(t, "GET", "/api/v1/nodes", carol, nil); code != 403 {
		t.Fatalf("carol (user): expected 403, got %d", code)
	}
	if code := call(t, "GET", "/api/v1/nodes", admin, &nodesList); code != 200 || len(nodesList) == 0 {
		t.Fatalf("superadmin: expected all the nodes, got %d %v", code, nodesList)
	}

	// --- Queues: created and listed only in the managed organizations.
	if code := call(t, "POST", "/api/v1/queues/name/q1?org="+helpers.OrgID, bob, nil); code != 403 {
		t.Fatalf("bob: expected 403 creating a queue in another organization, got %d", code)
	}
	if code := call(t, "POST", "/api/v1/queues/name/q1?org="+other.ID, bob, nil); code != 200 {
		t.Fatalf("bob: queue creation failed: %d", code)
	}
	if code := call(t, "POST", "/api/v1/queues/name/q2?org="+helpers.OrgID, admin, nil); code != 200 {
		t.Fatalf("superadmin: queue creation failed: %d", code)
	}
	var qs []queues.Queue
	if code := call(t, "GET", "/api/v1/queues", bob, &qs); code != 200 || len(qs) != 1 || qs[0].Name != "q1" {
		t.Fatalf("bob: expected only q1, got %d %+v", code, qs)
	}
	q2, err := db.Driver.GetQueueByOrgName(helpers.OrgID, "q2")
	if err != nil || q2.ID == "" {
		t.Fatalf("q2 not found: %v", err)
	}
	if code := call(t, "DELETE", "/api/v1/queues/"+q2.Qid, bob, nil); code != 403 {
		t.Fatalf("bob: expected 403 deleting a queue of another organization, got %d", code)
	}
	if code := call(t, "POST", "/api/v1/queues/"+q2.Qid+"/reset", bob, nil); code != 403 {
		t.Fatalf("bob: expected 403 resetting a queue of another organization, got %d", code)
	}

	// --- Tasks: carol is an user of the organization of the fixture
	// task but she isn't associated to the project.
	if _, err := m.SetOrganizationRole(orgmanager.Actor{SysAdmin: true}, "org-test", carolID, "member"); err != nil {
		t.Fatal(err)
	}
	var tasks []task.Task
	if code := call(t, "GET", "/api/v1/tasks", carol, &tasks); code != 200 || taskIDs(tasks)[tid] {
		t.Fatalf("carol must not see the task: %d %v", code, taskIDs(tasks))
	}
	if code := call(t, "GET", "/api/v1/tasks/"+tid, carol, nil); code != 403 {
		t.Fatalf("carol: expected 403 on the task, got %d", code)
	}
	if _, err := m.SetProjectRole(orgmanager.Actor{SysAdmin: true}, "org-test", "project-test", carolID, "member"); err != nil {
		t.Fatal(err)
	}
	if code := call(t, "GET", "/api/v1/tasks", carol, &tasks); code != 200 || !taskIDs(tasks)[tid] {
		t.Fatalf("carol must see the task of her project: %d %v", code, taskIDs(tasks))
	}
	if code := call(t, "GET", "/api/v1/tasks/"+tid, carol, nil); code != 200 {
		t.Fatalf("carol: expected 200 on the task, got %d", code)
	}

	// --- bob promoted to manager of org-test: it sees the node and
	// the tasks of all the projects of the organization.
	if _, err := m.SetOrganizationRole(orgmanager.Actor{SysAdmin: true}, "org-test", bobID, "manager"); err != nil {
		t.Fatal(err)
	}
	if code := call(t, "GET", "/api/v1/nodes/"+fixtureNode, bob, nil); code != 200 {
		t.Fatalf("bob (manager of org-test): expected 200, got %d", code)
	}
	if code := call(t, "GET", "/api/v1/tasks", bob, &tasks); code != 200 || !taskIDs(tasks)[tid] {
		t.Fatalf("bob must see the tasks of the organization: %d %v", code, taskIDs(tasks))
	}

	// --- Superadmin profile: only a superadmin promotes, the last one
	// can't be removed.
	if code := call(t, "POST", "/api/v1/users/"+carolID+"/admin", bob, nil); code != 403 {
		t.Fatalf("a manager must not promote superadmins, got %d", code)
	}
	if code := call(t, "DELETE", "/api/v1/users/"+helpers.UserID+"/admin", admin, nil); code == 200 {
		t.Fatal("the last superadmin must not be removed")
	}
	if code := call(t, "POST", "/api/v1/users/"+carolID+"/admin", admin, nil); code != 200 {
		t.Fatalf("superadmin promotion failed: %d", code)
	}
	if u, _ := db.Driver.GetUser(carolID); !u.IsAdmin() {
		t.Fatal("carol must be superadmin")
	}
	var users struct {
		Items []user.User `json:"items"`
		Total int         `json:"total"`
	}
	if code := call(t, "GET", "/api/v1/users", admin, &users); code != 200 {
		t.Fatalf("user list failed: %d", code)
	}
	if users.Total < 3 || len(users.Items) != users.Total {
		t.Fatalf("unexpected user page: %+v", users)
	}
	// Paginated on the database: one user per page.
	var page struct {
		Items []user.User `json:"items"`
		Total int         `json:"total"`
	}
	if code := call(t, "GET", "/api/v1/users?page=2&page_size=1&search=CAR", admin, &page); code != 200 ||
		page.Total != 1 || len(page.Items) != 0 {
		t.Fatalf("user search page 2: %d %+v", code, page)
	}
	if code := call(t, "GET", "/api/v1/users?page=1&page_size=1&search=CAR", admin, &page); code != 200 ||
		page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != carolID {
		t.Fatalf("user search: %d %+v", code, page)
	}
	for _, u := range users.Items {
		if u.Password != "" {
			t.Fatalf("the password hash of %s is exposed", u.Name)
		}
	}
}
