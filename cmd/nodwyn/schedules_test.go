package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/internal/frontend/rpc"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/schedule"
)

// nodwyn schedules reads what the console's Schedules page shows, in the same
// words, and acts the same way: a schedule is paused and resumed, and a
// reference that means nothing is refused. The daemon is in this process.
func TestSchedulesFromTheCommandLine(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "nodwyn-wf-cli-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "sock")
	listener, err := rpc.Listen(socket)
	if err != nil {
		t.Fatal(err)
	}
	paths := config.PathsUnder(filepath.Join(dir, "config"), filepath.Join(dir, "data"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- rpc.Serve(ctx, listener, core.Options{Config: config.Default(), Paths: paths}) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	invoke := func(args ...string) (string, error) {
		t.Helper()
		callCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		cmd := exec.CommandContext(callCtx, os.Args[0], append([]string{"-test.run=^TestCLIHelper$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "NODWYN_TEST_CLI=1", quickExit, "XDG_CONFIG_HOME="+filepath.Join(dir, "cli-config"), "XDG_DATA_HOME="+filepath.Join(dir, "cli-data"))
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if err != nil {
			return stdout.String() + stderr.String(), err
		}
		return stdout.String(), nil
	}
	// A task with a schedule is listed, paused and resumed.
	cfg := config.Default()
	session, err := core.New(core.Options{Config: cfg, Paths: paths, Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	taskID := session.ID()
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	rule := schedule.Rule{At: []string{"15:00"}, Days: []string{"tue", "thu"}, From: "2099-10-16T00:00"}
	if err := (core.Store{Dir: paths.SessionsDir}).SetSchedule(taskID, log.SessionSchedule{Definition: schedule.Definition{Message: "Draft the notes.", Rule: &rule}}); err != nil {
		t.Fatal(err)
	}
	ref := scheduleRef(taskID)
	if out, err := invoke("schedules", "--socket", socket); err != nil || !strings.Contains(out, "["+ref+"]\n") || !strings.Contains(out, "Tuesdays and Thursdays at 15:00") || !strings.Contains(out, "Next: Tue 20 Oct 2099 15:00") {
		t.Fatalf("%q %v", out, err)
	}
	if out, err := invoke("workflows", "--socket", socket); err != nil || !strings.Contains(out, "["+ref+"]") {
		t.Fatalf("by its old name: %v\n%s", err, out)
	}
	if out, err := invoke("schedules", "--socket", socket, "pause", ref); err != nil || !strings.Contains(out, "paused.") {
		t.Fatalf("%q %v", out, err)
	}
	if out, err := invoke("schedules", "--socket", socket); err != nil || !strings.Contains(out, "  Paused") {
		t.Fatalf("%q %v", out, err)
	}
	if out, err := invoke("schedules", "--socket", socket, "resume", ref); err != nil || !strings.Contains(out, "resumed.") {
		t.Fatalf("%q %v", out, err)
	}
	if out, err := invoke("schedules", "--socket", socket, "pause", "zzzzzzzz"); err == nil || !strings.Contains(out, "no schedule ends with") {
		t.Fatalf("%q %v", out, err)
	}
	if err := (core.Store{Dir: paths.SessionsDir}).SetSchedule(taskID, log.SessionSchedule{Removed: true}); err != nil {
		t.Fatal(err)
	}
	if out, err := invoke("schedules", "--socket", socket); err != nil || !strings.Contains(out, "No schedules") {
		t.Fatalf("%q %v", out, err)
	}
	if out, err := invoke("schedules", "--socket", socket, "frobnicate"); err == nil || !strings.Contains(out, "use nodwyn schedules") {
		t.Fatalf("%q %v", out, err)
	}
	if out, err := invoke("schedules", "--socket", filepath.Join(dir, "none")); err == nil || !strings.Contains(out, "needs a running nodwyn daemon") {
		t.Fatalf("%q %v", out, err)
	}
}

// scheduleRef is the reference the list shows for an id.
func scheduleRef(id string) string { return id[len(id)-8:] }
