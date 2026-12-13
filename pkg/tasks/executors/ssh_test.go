/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	sshc "github.com/MottainaiCI/ssh-compose/pkg/executor"
	sshc_specs "github.com/MottainaiCI/ssh-compose/pkg/specs"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type testReporter struct {
	mu  sync.Mutex
	out []string
}

func (r *testReporter) Report(v ...interface{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.out = append(r.out, fmt.Sprint(v...))
}

func TestSshRemoteTaskDir(t *testing.T) {
	d, err := sshRemoteTaskDir("/var/tmp/mottainai/", "abc-1")
	if err != nil || d != "/var/tmp/mottainai/abc-1" {
		t.Fatalf("unexpected %s %v", d, err)
	}
	for _, c := range [][2]string{
		{"", "a"}, {"/", "a"}, {"relative", "a"}, {"/tmp", ""},
		{"/tmp", ".."}, {"/tmp", "a/b"}, {"/tmp", "a b"},
	} {
		if _, err := sshRemoteTaskDir(c[0], c[1]); err == nil {
			t.Fatalf("expected error for %v", c)
		}
	}
}

func TestSshRemoteTPath(t *testing.T) {
	r := sshc_specs.NewRemote("10.0.0.1", "tcp", "password", 22)
	if b := sshRemoteBase(r, "/var/tmp/mottainai"); b != "/var/tmp/mottainai" {
		t.Fatalf("default: %s", b)
	}
	r.Options = map[string]string{SshRemoteTPathOption: " /home/ci/build "}
	if b := sshRemoteBase(r, "/var/tmp/mottainai"); b != "/home/ci/build" {
		t.Fatalf("option of the remote: %s", b)
	}
	if d, err := sshRemoteTaskDir(sshRemoteBase(r, ""), "t1"); err != nil || d != "/home/ci/build/t1" {
		t.Fatalf("task dir: %s %v", d, err)
	}
	r.Options[SshRemoteTPathOption] = "relative/path"
	if _, err := sshRemoteTaskDir(sshRemoteBase(r, "/var/tmp/mottainai"), "t1"); err == nil ||
		!strings.Contains(err.Error(), SshRemoteTPathOption) {
		t.Fatalf("invalid option accepted: %v", err)
	}
	if b := sshRemoteBase(nil, "/x"); b != "/x" {
		t.Fatal("nil remote")
	}
}

func TestResolveSshRemote(t *testing.T) {
	rc := sshc_specs.NewRemotesConfig()
	rc.AddRemote("r1", sshc_specs.NewRemote("10.0.0.1", "tcp", "password", 22))
	rc.AddRemote("r2", sshc_specs.NewRemote("10.0.0.2", "tcp", "password", 22))
	cisco := sshc_specs.NewRemote("10.0.0.3", "tcp", "password", 22)
	cisco.CiscoDevice = true
	rc.AddRemote("cisco", cisco)

	if _, _, err := resolveSshRemote(rc, "", ""); err == nil {
		t.Fatal("expected error without remote")
	}
	rc.SetDefault("r1")
	if n, r, err := resolveSshRemote(rc, "", ""); err != nil || n != "r1" || r.GetHost() != "10.0.0.1" {
		t.Fatalf("expected config default: %s %v", n, err)
	}
	if n, _, err := resolveSshRemote(rc, "", "r2"); err != nil || n != "r2" {
		t.Fatalf("expected agent default: %s %v", n, err)
	}
	if n, _, err := resolveSshRemote(rc, "r2", "r1"); err != nil || n != "r2" {
		t.Fatalf("expected task remote: %s %v", n, err)
	}
	if _, _, err := resolveSshRemote(rc, "missing", ""); err == nil {
		t.Fatal("expected error for missing remote")
	}
	if _, _, err := resolveSshRemote(rc, "cisco", ""); err == nil {
		t.Fatal("expected error for cisco remote")
	}
}

func TestLoadSshRemotes(t *testing.T) {
	dir := t.TempDir()
	agent := &setting.AgentConfig{SshConfigDir: dir}
	if _, err := loadSshRemotes(agent); err == nil {
		t.Fatal("expected error without config.yml")
	}
	if _, err := os.Stat(filepath.Join(dir, "config.yml")); err == nil {
		t.Fatal("config.yml must not be created")
	}
	os.WriteFile(filepath.Join(dir, "config.yml"), []byte(`default-remote: r1
remotes:
  r1:
    host: 127.0.0.1
    port: 2222
    auth_type: password
    user: u
    pass: p
`), 0600)
	rc, err := loadSshRemotes(agent)
	if err != nil || !rc.HasRemote("r1") || rc.GetRemote("r1").GetPort() != 2222 {
		t.Fatalf("unexpected remotes %v %v", rc, err)
	}
}

func TestShellQuote(t *testing.T) {
	for _, s := range []string{"", "a b", "it's", `"$HOME" $(id) ; rm -rf /`, "a\nb"} {
		out, err := exec.Command("/bin/sh", "-c", "printf %s "+shellQuote(s)).Output()
		if err != nil || string(out) != s {
			t.Fatalf("quote of %q: got %q %v", s, out, err)
		}
	}
}

// runLocalScript executes the script like the remote shell (sh -s).
func runLocalScript(t *testing.T, script string) (string, int) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-s")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

func TestBuildSshScript(t *testing.T) {
	dir := t.TempDir()
	pid := filepath.Join(dir, "pid")
	env := map[string]string{
		"MY_VAR":   "it's $HOME",
		"SECRET":   "s3cr3t",
		"BAD-NAME": "x",
	}
	script, skipped := buildSshScript(dir, pid, env,
		[]string{"/bin/sh", "-c", `echo "$MY_VAR|$SECRET|$(pwd)"; exit 3`})
	if len(skipped) != 1 || skipped[0] != "BAD-NAME" {
		t.Fatalf("unexpected skipped %v", skipped)
	}
	out, code := runLocalScript(t, script)
	if code != 3 {
		t.Fatalf("unexpected exit code %d (%s)", code, out)
	}
	real, _ := filepath.EvalSymlinks(dir)
	if strings.TrimSpace(out) != "it's $HOME|s3cr3t|"+real && strings.TrimSpace(out) != "it's $HOME|s3cr3t|"+dir {
		t.Fatalf("unexpected output %q", out)
	}
	if data, err := os.ReadFile(pid); err != nil || len(strings.Fields(string(data))) != 2 {
		t.Fatalf("pid file not written: %q %v", data, err)
	}

	// Missing work directory: error.
	script, _ = buildSshScript(filepath.Join(dir, "missing"), pid, nil, []string{"true"})
	if _, code := runLocalScript(t, script); code == 0 {
		t.Fatal("expected error for missing workdir")
	}
}

func TestSshKillScript(t *testing.T) {
	if out, err := exec.Command("/bin/sh", "-n", "-c", sshKillScript("/tmp/x'y")).CombinedOutput(); err != nil {
		t.Fatalf("invalid kill script: %v %s", err, out)
	}
	// Command not leader of its group: only the command is killed (the
	// group of the test isn't touched).
	cmd := exec.Command("/bin/sh", "-c", "sleep 60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(t.TempDir(), "pid")
	os.WriteFile(pidFile, []byte(fmt.Sprintf("%d %d\n", cmd.Process.Pid, syscall.Getpgrp())), 0600)
	if out, err := exec.Command("/bin/sh", "-c", sshKillScript(pidFile)).CombinedOutput(); err != nil {
		t.Fatalf("kill script: %v %s", err, out)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		t.Fatal("command not killed")
	}
	// Invalid pid file: nothing to do.
	os.WriteFile(pidFile, []byte("-1 x\n"), 0600)
	if err := exec.Command("/bin/sh", "-c", sshKillScript(pidFile)).Run(); err != nil {
		t.Fatal(err)
	}
	// Without pid file: no error.
	if err := exec.Command("/bin/sh", "-c", sshKillScript(filepath.Join(t.TempDir(), "none"))).Run(); err != nil {
		t.Fatal(err)
	}
}

func TestSshExitStatus(t *testing.T) {
	if c, err := sshExitStatus(nil); c != 0 || err != nil {
		t.Fatal("unexpected status for nil")
	}
	if c, err := sshExitStatus(errors.New("conn lost")); c != 1 || err == nil {
		t.Fatal("expected error")
	}
}

// --- In-process SSH server (password auth, exec and sftp subsystem) ---

type testSshServer struct {
	addr     string
	listener net.Listener
}

func startTestSshServer(t *testing.T, user, pass string) *testSshServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if c.User() == user && string(p) == pass {
				return nil, nil
			}
			return nil, errors.New("denied")
		},
	}
	cfg.AddHostKey(signer)

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go serveSshConn(c, cfg)
		}
	}()
	return &testSshServer{addr: l.Addr().String(), listener: l}
}

func serveSshConn(c net.Conn, cfg *ssh.ServerConfig) {
	_, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			nc.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go serveSshSession(ch, creqs)
	}
}

func serveSshSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for req := range reqs {
		switch req.Type {
		case "subsystem":
			if len(req.Payload) < 4 || string(req.Payload[4:]) != "sftp" {
				req.Reply(false, nil)
				continue
			}
			req.Reply(true, nil)
			srv, err := sftp.NewServer(ch)
			if err != nil {
				return
			}
			srv.Serve()
			return
		case "exec":
			l := binary.BigEndian.Uint32(req.Payload)
			command := string(req.Payload[4 : 4+l])
			req.Reply(true, nil)
			cmd := exec.Command("/bin/sh", "-c", command)
			// Like sshd: every session in a new session/process group.
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			cmd.Stdin = ch
			cmd.Stdout = ch
			cmd.Stderr = ch.Stderr()
			status := 0
			if err := cmd.Run(); err != nil {
				var ee *exec.ExitError
				status = 255
				if errors.As(err, &ee) {
					status = ee.ExitCode()
				}
			}
			b := make([]byte, 4)
			binary.BigEndian.PutUint32(b, uint32(status))
			ch.SendRequest("exit-status", false, b)
			return
		default:
			req.Reply(false, nil)
		}
	}
}

func TestSshExecutorEndToEnd(t *testing.T) {
	srv := startTestSshServer(t, "mottainai", "secret-pass")
	host, port, _ := net.SplitHostPort(srv.addr)
	var p int
	fmt.Sscanf(port, "%d", &p)

	initSshComposeLogger()
	remote := sshc_specs.NewRemote(host, "tcp", "password", p)
	remote.SetUser("mottainai")
	remote.SetPass("secret-pass")
	ex, err := sshc.NewSshCExecutorFromRemote("test", remote)
	if err != nil {
		t.Fatal(err)
	}
	rep := &testReporter{}
	if err := ex.Setup(); err != nil {
		t.Fatalf("ssh setup: %v", err)
	}
	defer ex.Close()
	if err := ex.SetupSftp(); err != nil {
		t.Fatalf("sftp setup: %v", err)
	}

	// Local task files.
	local := t.TempDir()
	os.MkdirAll(filepath.Join(local, "src", "sub"), 0755)
	os.WriteFile(filepath.Join(local, "src", "build.sh"), []byte("#!/bin/sh\necho build\n"), 0755)
	os.WriteFile(filepath.Join(local, "src", "sub", "data"), []byte("data"), 0644)
	os.Symlink("build.sh", filepath.Join(local, "src", "link"))
	os.MkdirAll(filepath.Join(local, "secrets"), 0700)
	os.WriteFile(filepath.Join(local, "secrets", "token"), []byte("tok"), 0644)

	remoteRoot := filepath.Join(t.TempDir(), "task1")
	if err := ex.SftpClient.MkdirAll(remoteRoot); err != nil {
		t.Fatal(err)
	}
	if err := sshPushDir(ex, "test", filepath.Join(local, "src"), remoteRoot, nil, rep); err != nil {
		t.Fatal(err)
	}
	secretsDir := filepath.Join(remoteRoot, sshSecretsDirName)
	if err := sshPushDir(ex, "test", filepath.Join(local, "secrets"), secretsDir,
		&sftpPerms{Dir: 0700, File: 0600}, rep); err != nil {
		t.Fatal(err)
	}

	// Checks of the pushed files.
	if fi, err := os.Stat(filepath.Join(remoteRoot, "build.sh")); err != nil || fi.Mode().Perm() != 0755 {
		t.Fatalf("build.sh not pushed: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(remoteRoot, "sub", "data")); string(data) != "data" {
		t.Fatal("sub/data not pushed")
	}
	if l, err := os.Readlink(filepath.Join(remoteRoot, "link")); err != nil || l != "build.sh" {
		t.Fatalf("symlink not pushed: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(secretsDir, "token")); err != nil || fi.Mode().Perm() != 0600 {
		t.Fatalf("secret file mode: %v %v", fi, err)
	}
	if fi, err := os.Stat(secretsDir); err != nil || fi.Mode().Perm() != 0700 {
		t.Fatalf("secret dir mode: %v %v", fi, err)
	}

	// Execution of the script: env and script on stdin, exit code.
	artefacts := filepath.Join(remoteRoot, "artefacts")
	script, _ := buildSshScript(remoteRoot, filepath.Join(remoteRoot, sshPidFileName),
		map[string]string{"SECRET_ENV": "v4lue", "MOTTAINAI_SECRETS_DIR": secretsDir},
		[]string{"/bin/sh", "-c",
			`./build.sh && mkdir -p artefacts/out && cat "$MOTTAINAI_SECRETS_DIR/token" > artefacts/out/token && echo "$SECRET_ENV" > artefacts/env && ln -s /etc/passwd artefacts/evil && ln -s out/token artefacts/good && exit 5`})
	sess, err := ex.Client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	out := &syncBuffer{}
	sess.Stdin = strings.NewReader(script)
	sess.Stdout = out
	sess.Stderr = out
	code, err := sshExitStatus(sess.Run("/bin/sh -s"))
	sess.Close()
	if err != nil || code != 5 || !strings.Contains(out.String(), "build") {
		t.Fatalf("unexpected result %d %v %q", code, err, out.String())
	}

	// Pull of the artefacts: symlinks skipped.
	pulled := t.TempDir()
	if err := sshPullDir(ex, "test", artefacts, pulled, rep); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(pulled, "out", "token")); string(data) != "tok" {
		t.Fatal("artefact out/token not pulled")
	}
	if data, _ := os.ReadFile(filepath.Join(pulled, "env")); strings.TrimSpace(string(data)) != "v4lue" {
		t.Fatal("artefact env not pulled")
	}
	// Symlinks: never followed, recreated only inside the artefacts.
	if _, err := os.Lstat(filepath.Join(pulled, "evil")); err == nil {
		t.Fatal("symlink outside of the artefacts pulled")
	}
	if l, err := os.Readlink(filepath.Join(pulled, "good")); err != nil || l != "out/token" {
		t.Fatalf("symlink inside the artefacts not recreated: %s %v", l, err)
	}
	// Missing directory: no error.
	if err := sshPullDir(ex, "test", filepath.Join(remoteRoot, "missing"), pulled, rep); err != nil {
		t.Fatal(err)
	}

	// Stop of a running command with the kill script.
	sess, _ = ex.Client.NewSession()
	script, _ = buildSshScript(remoteRoot, filepath.Join(remoteRoot, sshPidFileName), nil,
		[]string{"/bin/sh", "-c", "sleep 60"})
	sess.Stdin = strings.NewReader(script)
	if err := sess.Start("/bin/sh -s"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- sess.Wait() }()
	time.Sleep(500 * time.Millisecond)
	k, _ := ex.Client.NewSession()
	if err := k.Run(sshKillScript(filepath.Join(remoteRoot, sshPidFileName))); err != nil {
		t.Fatalf("kill script: %v", err)
	}
	k.Close()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("remote command not stopped")
	}
	sess.Close()

	// Cleanup of the task directory.
	if err := ex.SftpClient.RemoveAll(remoteRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(remoteRoot); err == nil {
		t.Fatal("task directory not removed")
	}
}

// syncBuffer is a bytes.Buffer safe for the concurrent writes of stdout
// and stderr of a session.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
