/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"os"
	"path/filepath"
	"testing"

	archive "github.com/MottainaiCI/mottainai-server/pkg/archive"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"

	tfspecs "github.com/geaaru/tar-formers/pkg/specs"
)

func TestTarStreams(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	if err := helpers.StartServer(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	c, _ := helpers.NewClient()
	f := c.(*client.Fetcher)
	rc := client.RefContext{Org: "org-test", Project: "project-test"}

	src := t.TempDir()
	os.MkdirAll(filepath.Join(src, "pkgs"), 0755)
	os.WriteFile(filepath.Join(src, "pkgs", "a.tar"), []byte("AAA"), 0644)
	os.Symlink("pkgs/a.tar", filepath.Join(src, "latest"))
	outside := filepath.Join(t.TempDir(), "outside")
	os.WriteFile(outside, []byte("OUTSIDE"), 0644)
	os.Symlink(outside, filepath.Join(src, "evil"))

	n, err := client.NamespaceCreate(c, client.NamespaceSpec{Organization: rc.Org, Project: rc.Project, Name: "tarns"})
	if err != nil {
		t.Fatal(err)
	}
	for _, comp := range []string{"none", "gz", "zstd", "xz", "bz2"} {
		report, err := f.UploadNamespaceArchiveTo(n.ID, src, "/"+comp, comp, nil, nil)
		if err != nil {
			t.Fatalf("%s: %v", comp, err)
		}
		if report.Files != 1 || report.Symlinks != 1 || len(report.Skipped) != 1 {
			t.Fatalf("%s: unexpected report %+v", comp, report)
		}
		dst := t.TempDir()
		f.SetRefContext(rc)
		report, err = f.DownloadNamespaceArchive(n.ID, dst, comp, []string{"^/" + comp + "/"}, nil)
		if err != nil {
			t.Fatalf("%s: %v", comp, err)
		}
		if data, _ := os.ReadFile(filepath.Join(dst, comp, "pkgs", "a.tar")); string(data) != "AAA" {
			t.Fatalf("%s: file not downloaded", comp)
		}
		if l, err := os.Readlink(filepath.Join(dst, comp, "latest")); err != nil || l != "pkgs/a.tar" {
			t.Fatalf("%s: symlink not downloaded: %s %v", comp, l, err)
		}
		if _, err := os.Lstat(filepath.Join(dst, comp, "evil")); err == nil {
			t.Fatalf("%s: symlink outside of the tree created", comp)
		}
	}

	// Agent: artefacts of the task as tar stream (agent.transfer_mode: tar).
	agent, err := helpers.NewAgentClient()
	if err != nil {
		t.Fatal(err)
	}
	agent.Doc(helpers.Tasks[0])
	helpers.Config.GetAgent().TransferMode = "tar"
	helpers.Config.GetAgent().TransferCompression = "zstd"
	defer func() { helpers.Config.GetAgent().TransferMode = "files" }()
	if ok, comp := agent.TarTransfer(); !ok || comp != "zstd" {
		t.Fatalf("unexpected transfer mode %v %s", ok, comp)
	}
	report, err := agent.UploadArtefactsArchive(src, "zstd", nil, nil)
	if err != nil || report.Files != 1 || report.Symlinks != 1 {
		t.Fatalf("unexpected artefacts upload %+v %v", report, err)
	}
	dst := t.TempDir()
	if err := agent.DownloadArtefactsFromTask(helpers.Tasks[0], dst, nil); err != nil {
		t.Fatal(err)
	}
	if l, err := os.Readlink(filepath.Join(dst, "latest")); err != nil || l != "pkgs/a.tar" {
		t.Fatalf("artefact symlink not downloaded: %s %v", l, err)
	}

	// Specfile: upload (multipart) with filters and renames applied by
	// the server, then export (POST) with other renames.
	spec, err := archive.ParseSpec([]byte(`
ignore_files: [/evil]
rename_paths: [{source: /pkgs/, dest: /dist/}]
`))
	if err != nil {
		t.Fatal(err)
	}
	f.SetRefContext(client.RefContext{})
	report, err = f.UploadNamespaceArchiveTo(n.ID, src, "/spec", "zstd", nil, spec)
	if err != nil || report.Files != 1 || report.Symlinks != 1 || report.Filtered != 1 || len(report.Skipped) != 0 {
		t.Fatalf("unexpected upload with spec %+v %v", report, err)
	}
	exportSpec, _ := archive.ParseSpec([]byte(`{"match_prefix": ["/spec/dist/"],
		"rename_paths": [{"source": "/spec/dist/", "dest": "/out/"}]}`))
	dst = t.TempDir()
	report, err = f.DownloadNamespaceArchive(n.ID, dst, "gz", nil, exportSpec)
	if err != nil || report.Files != 1 {
		t.Fatalf("unexpected export with spec %+v %v", report, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "out", "a.tar")); string(data) != "AAA" {
		t.Fatal("renamed file not exported")
	}
	if entries, _ := os.ReadDir(dst); len(entries) != 1 {
		t.Fatalf("unexpected exported tree %v", entries)
	}
	// Invalid specfile: 400.
	bad := &tfspecs.SpecFile{IgnoreRegexes: []string{"("}}
	if _, err := f.DownloadNamespaceArchive(n.ID, t.TempDir(), "none", nil, bad); err == nil {
		t.Fatal("expected an error with an invalid specfile")
	}

	// Agent: artefacts of the task with a specfile (always tar).
	helpers.Config.GetAgent().TransferMode = "files"
	report, err = agent.UploadArtefactsArchive(src, agent.TransferCompression(), nil, spec)
	if err != nil || report.Filtered != 1 {
		t.Fatalf("unexpected artefacts upload with spec %+v %v", report, err)
	}
	dst = t.TempDir()
	if err := agent.DownloadArtefactsWithSpec(helpers.Tasks[0], dst, "artefact", nil,
		&tfspecs.SpecFile{MatchPrefix: []string{"/dist/"}}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "dist", "a.tar")); string(data) != "AAA" {
		t.Fatal("artefacts not exported with the specfile")
	}
	if _, err := os.Lstat(filepath.Join(dst, "latest")); err == nil {
		t.Fatal("match_prefix not applied")
	}

	// Task with the specfiles of tar-stream: stored and returned to the
	// agent.
	task := agenttasks.Task{Name: "spec", Type: "docker", Image: "alpine", Script: []string{"true"},
		ProjectID: helpers.ProjectID, TarStreamInputSpec: exportSpec, TarStreamOutputSpec: spec}
	res, err := f.CreateTask(task.ToMap())
	if err != nil || res.ID == "" {
		t.Fatalf("task with spec not created %+v %v", res, err)
	}
	created, err := agenttasks.FetchTask(f, res.ID)
	in, out := created.TarStreamInputSpec, created.TarStreamOutputSpec
	if err != nil || in == nil || in.MatchPrefix[0] != "/spec/dist/" ||
		out == nil || out.IgnoreFiles[0] != "/evil" {
		t.Fatalf("specs of the task not stored %+v %+v %v", in, out, err)
	}
	task.ArtefactPushFilters = []string{"x"}
	if res, err := f.CreateTask(task.ToMap()); err == nil && res.Status == "ok" {
		t.Fatal("expected an error with tarstream_output_spec and artefact_push_filters")
	}
}
