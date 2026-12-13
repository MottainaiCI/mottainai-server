/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"fmt"
	"os"
	"path"
	"testing"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	node "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

func TestUpload(t *testing.T) {
	dir := t.TempDir()
	// The test database is removed at the end of the test.
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	if err := helpers.StartServer(dir); err != nil {
		t.Fatal(err)
	}
	config := helpers.Config
	db := helpers.DB
	tid := helpers.Tasks[0]
	fmt.Println("Created Task:", tid)

	// Registration of a new node with the agent token of the
	// organization.
	agentTok, err := db.Driver.GetAgentToken(helpers.Nodes[0].TokenID)
	if err != nil || agentTok == nil {
		t.Fatalf("agent token not found: %v", err)
	}
	newAgent := client.NewAgentClient(config.GetWeb().AppURL, helpers.AgentToken, "foo", config)
	if _, err := newAgent.RegisterNode("foo", "bar", false, map[string]int{"test": 1}, nil, 1); err != nil {
		t.Fatal(err)
	}
	nd, err := db.Driver.GetNode(node.NodeDocID(agentTok.ID, "foo"))
	if err != nil {
		t.Fatal(err)
	}
	if nd.NodeID != "foo" || nd.OrgID != helpers.OrgID {
		t.Fatal("Failed registering node", nd)
	}

	// Upload of an artefact from the agent of the node of the task.
	testFile := path.Join(dir, "test_upload")
	if err := helpers.CreateFile(100, testFile); err != nil {
		t.Fatal(err)
	}
	agent, err := helpers.NewAgentClient()
	if err != nil {
		t.Fatal(err)
	}
	agent.Doc(tid)
	if err := agent.UploadArtefactRetry(testFile, "/", 5); err != nil {
		t.Fatal(err)
	}

	fi, err := os.Stat(path.Join(config.GetStorage().ArtefactPath, helpers.TaskArtefactsDir(tid), "test_upload"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() != 100*1024*1024 {
		t.Fatalf("unexpected size %d", fi.Size())
	}

	// The node "foo" isn't assigned to the task: upload refused.
	newAgent.Doc(tid)
	if err := newAgent.UploadArtefactRetry(testFile, "/other", 1); err == nil {
		t.Fatal("upload allowed to an agent not assigned to the task")
	}
	if _, err := os.Stat(path.Join(config.GetStorage().ArtefactPath, tid, "other", "test_upload")); err == nil {
		t.Fatal("artefact written by an agent not assigned to the task")
	}
}
