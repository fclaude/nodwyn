package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/config"
	fakecontainer "github.com/fclaude/nodwyn/test/fakes/container"
)

// The test binary is also the fake container runtime.
var desktopTestMain func()

func TestMain(m *testing.M) {
	fakecontainer.Main()
	// These tests predate the work box (ADR 65), as those home.Isolate
	// serves do, and the Linux runner's container has no user namespaces
	// for one.
	os.Setenv("NODWYN_BOX", "off")
	if desktopTestMain != nil && os.Getenv("NODWYN_TEST_DESKTOP_HELPER") == "1" {
		desktopTestMain()
		return
	}
	// Line mode reaches the daemon on the standard socket, under
	// XDG_RUNTIME_DIR: a command these tests run must never find the
	// person's own daemon there, with its configuration and keys. In /tmp,
	// since a socket's path is short.
	if os.Getenv("NODWYN_TEST_CLI") != "1" {
		run, err := os.MkdirTemp("/tmp", "nodwyn-run-")
		if err != nil {
			panic(err)
		}
		os.Setenv("XDG_RUNTIME_DIR", run)
		code := m.Run()
		os.RemoveAll(run)
		os.Exit(code)
	}
	os.Exit(m.Run())
}

// nodwyn mcp lists servers and pulls a contained server's image by its
// digest, with the runtime config.toml names; a remote server, and a boxed
// one, have nothing to pull.
func TestCLIMCPPull(t *testing.T) {
	fake := fakecontainer.New(t, "podman")
	dir := t.TempDir()
	paths := config.PathsUnder(filepath.Join(dir, "config", "nodwyn"), filepath.Join(dir, "data", "nodwyn"))
	os.MkdirAll(paths.ConfigDir, 0o700)
	os.WriteFile(paths.ConfigFile, []byte("[mcp]\nruntime = \"podman\"\n"), 0o600)
	image := "ghcr.io/example/mcp-notes@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, s := range []config.MCPServer{{Name: "notes", Transport: config.TransportContainer, Image: image}, {Name: "chat", URL: "https://mcp.example.com/mcp"},
		{Name: "files", Transport: config.TransportBox, Command: "uvx", Args: []string{"mcp-files"}}} {
		if err := config.SaveMCPServer(config.MCPFile(paths), s); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) (string, error) {
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestCLIHelper$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "NODWYN_TEST_CLI=1", quickExit, "XDG_CONFIG_HOME="+filepath.Join(dir, "config"), "XDG_DATA_HOME="+filepath.Join(dir, "data"),
			"PATH="+filepath.Dir(fake.Path)+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := run("mcp")
	if err != nil || !strings.Contains(out, "image not pulled: nodwyn mcp pull notes") || !strings.Contains(out, "remote") || !strings.Contains(out, "boxed      uvx mcp-files") {
		t.Fatalf("list: %v\n%s", err, out)
	}
	if out, err := run("mcp", "pull", "notes"); err != nil || !strings.Contains(out, "notes is on this computer") || !fake.HasImage(image) {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	if out, _ := run("mcp", "list"); !strings.Contains(out, "image present") {
		t.Fatalf("list after pull:\n%s", out)
	}
	if out, err := run("mcp", "pull", "chat"); err == nil || !strings.Contains(out, "remote server") {
		t.Fatalf("pulled a remote server: %v\n%s", err, out)
	}
	if out, err := run("mcp", "pull", "files"); err == nil || !strings.Contains(out, "boxed server") {
		t.Fatalf("pulled a boxed server: %v\n%s", err, out)
	}
}
