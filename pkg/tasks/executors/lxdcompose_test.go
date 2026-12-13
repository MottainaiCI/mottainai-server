/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	sshc_specs "github.com/MottainaiCI/ssh-compose/pkg/specs"
)

func TestParseComposeOptions(t *testing.T) {
	dirs := map[string]bool{"envs/prod": true}
	isDir := func(p string) bool { return dirs[p] }

	o, err := parseComposeOptions(&tasks.Task{Properties: []string{
		"project=web", "environment=envs/prod", "group=front, back",
	}}, lxdComposeDefaultConfig, isDir)
	if err != nil {
		t.Fatal(err)
	}
	if o.Project != "web" || o.Config != ".lxd-compose.yml" || o.EnvDir != "envs/prod" || o.VarsFile != "" ||
		!reflect.DeepEqual(o.Groups, []string{"front", "back"}) {
		t.Errorf("options %+v", o)
	}

	o, err = parseComposeOptions(&tasks.Task{Properties: []string{
		"environment=vars/prod.yml", "config=deploy/lxd.yml",
	}}, lxdComposeDefaultConfig, isDir)
	if err != nil {
		t.Fatal(err)
	}
	if o.VarsFile != "vars/prod.yml" || o.EnvDir != "" || o.Config != "deploy/lxd.yml" {
		t.Errorf("options %+v", o)
	}

	for _, bad := range [][]string{
		{"config=../x.yml"},
		{"config=/etc/lxd-compose.yml"},
		{"environment=../../etc"},
		{"project=--debug"},
		{"group=--all"},
	} {
		if _, err := parseComposeOptions(&tasks.Task{Properties: bad}, lxdComposeDefaultConfig, isDir); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}
}

func TestLxdComposeArgs(t *testing.T) {
	o := &composeOptions{Project: "web", Config: ".lxd-compose.yml", Groups: []string{"g1", "g2"}, VarsFile: "vars.yml"}
	cases := map[string]string{
		"apply":    "apply web --enable-group g1 --enable-group g2 --vars-file vars.yml -c .lxd-compose.yml --lxd-config-dir /etc/lxd",
		"deploy":   "apply web --enable-group g1 --enable-group g2 --upgrade --vars-file vars.yml -c .lxd-compose.yml --lxd-config-dir /etc/lxd",
		"destroy":  "destroy web --enable-group g1 --enable-group g2 -c .lxd-compose.yml --lxd-config-dir /etc/lxd",
		"validate": "validate -c .lxd-compose.yml --lxd-config-dir /etc/lxd",
	}
	for action, want := range cases {
		args, err := lxdComposeArgs(action, o, "/etc/lxd")
		if err != nil || strings.Join(args, " ") != want {
			t.Errorf("%s: %q %v\nwant %q", action, strings.Join(args, " "), err, want)
		}
	}
	args, _ := lxdComposeArgs("validate", &composeOptions{Config: "c.yml"}, "")
	if strings.Join(args, " ") != "validate -c c.yml" {
		t.Errorf("validate without lxd config: %v", args)
	}
	for _, a := range []string{"apply", "deploy", "destroy"} {
		if _, err := lxdComposeArgs(a, &composeOptions{Config: "c.yml"}, ""); err == nil {
			t.Errorf("%s without project accepted", a)
		}
	}
	if _, err := lxdComposeArgs("plan", o, ""); err == nil {
		t.Error("unknown action accepted")
	}
}

func TestSshComposeArgs(t *testing.T) {
	o := &composeOptions{Project: "infra", Config: ".ssh-compose.yml", Groups: []string{"db"}, Remote: "builder1"}
	args, err := sshComposeArgs("apply", o)
	if err != nil || strings.Join(args, " ") != "apply infra --enable-group db -c .ssh-compose.yml --render-env remote=builder1" {
		t.Errorf("apply: %v %v", args, err)
	}
	args, err = sshComposeArgs("validate", &composeOptions{Config: ".ssh-compose.yml"})
	if err != nil || strings.Join(args, " ") != "validate -c .ssh-compose.yml" {
		t.Errorf("validate: %v %v", args, err)
	}
	if _, err := sshComposeArgs("apply", &composeOptions{Config: "c"}); err == nil {
		t.Error("apply without project accepted")
	}
	if _, err := sshComposeArgs("destroy", o); err == nil {
		t.Error("destroy accepted by ssh-compose")
	}
}

func TestComposeEnv(t *testing.T) {
	env := composeEnv("LXD_COMPOSE", &composeOptions{EnvDir: "envs/prod"})
	if env["LXD_COMPOSE_ENV_DIRS"] != "envs/prod" || env["LXD_COMPOSE_LOGGING__COLOR"] != "false" {
		t.Errorf("env %v", env)
	}
	if _, ok := composeEnv("SSH_COMPOSE", &composeOptions{})["SSH_COMPOSE_ENV_DIRS"]; ok {
		t.Error("env dirs without environment")
	}
}

func TestComposeGroups(t *testing.T) {
	lxd := `[{"name":"front","connection":"lxd1","nodes":[{"name":"web2"},{"name":"web1"}],"hooks":[]},
	         {"name":"back","connection":"lxd2","nodes":[{"name":"db1"}]}]`
	res, sum, err := composeGroups([]byte(lxd), "web", "lxd-node", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []repository.Resource{
		{Address: "web/back/db1", Type: "lxd-node", Name: "db1", Provider: "lxd2", Mode: "managed"},
		{Address: "web/front/web1", Type: "lxd-node", Name: "web1", Provider: "lxd1", Mode: "managed"},
		{Address: "web/front/web2", Type: "lxd-node", Name: "web2", Provider: "lxd1", Mode: "managed"},
	}
	if !reflect.DeepEqual(res, want) || !reflect.DeepEqual(sum, map[string]int{"groups": 2, "nodes": 3}) {
		t.Errorf("resources %+v summary %v", res, sum)
	}

	// Selected groups and endpoint of the nodes (ssh-compose).
	ssh := `[{"name":"g1","nodes":[{"name":"n1","endpoint":"remote1"}]},{"name":"g2","nodes":[{"name":"n2"}]}]`
	res, sum, err = composeGroups([]byte(ssh), "p", "ssh-node", []string{"g1"})
	if err != nil || len(res) != 1 || res[0].Provider != "remote1" || res[0].Address != "p/g1/n1" ||
		sum["groups"] != 1 || sum["nodes"] != 1 {
		t.Errorf("ssh resources %+v %v %v", res, sum, err)
	}

	if _, _, err := composeGroups([]byte("Project not found\n"), "p", "x", nil); err == nil {
		t.Error("expected error")
	}
}

func TestSshRemoteKeyFiles(t *testing.T) {
	rc := &sshc_specs.RemotesConfig{Remotes: map[string]*sshc_specs.Remote{
		"a": {PrivateKeyFile: "/etc/keys/a"},
		"b": {PrivateKeyFile: "relative/key", Chain: []sshc_specs.Remote{{PrivateKeyFile: "/etc/keys/hop"}}},
		"c": {PrivateKeyFile: "/etc/keys/a"},
		"d": nil,
	}}
	got := sshRemoteKeyFiles(rc)
	if !reflect.DeepEqual(got, []string{"/etc/keys/a", "/etc/keys/hop"}) {
		t.Errorf("key files %v", got)
	}
}

func TestComposeEnvironmentDirDetection(t *testing.T) {
	// The detection used by runCompose: a directory of the task dir.
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "envs", "prod"), 0755)
	os.WriteFile(filepath.Join(dir, "vars.yml"), []byte("envs: {}\n"), 0644)
	isDir := func(p string) bool {
		st, err := os.Stat(filepath.Join(dir, p))
		return err == nil && st.IsDir()
	}
	o, err := parseComposeOptions(&tasks.Task{Properties: []string{"environment=envs/prod/"}}, sshComposeDefaultConfig, isDir)
	if err != nil || o.EnvDir != "envs/prod" {
		t.Errorf("dir env: %+v %v", o, err)
	}
	o, err = parseComposeOptions(&tasks.Task{Properties: []string{"environment=vars.yml"}}, sshComposeDefaultConfig, isDir)
	if err != nil || o.VarsFile != "vars.yml" || o.Config != ".ssh-compose.yml" {
		t.Errorf("file env: %+v %v", o, err)
	}
}
