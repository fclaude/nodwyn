package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/test/fakes/logbuf"
	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// A run asks what its turn changed (ADR 18): the folder's files and those of a
// folder mounted for writing count, by what they hold and not when they were
// touched; a folder it may only read is another's to change. No work box is
// needed.
func TestTheWorkspacesStateFollowsWhatATurnMayWrite(t *testing.T) {
	repo, out, ref := t.TempDir(), t.TempDir(), t.TempDir()
	letter, sum := filepath.Join(repo, "letter.txt"), filepath.Join(out, "sum.csv")
	must.WriteFile(t, letter, []byte("Dear Ada"), 0o644)
	must.WriteFile(t, sum, []byte("1"), 0o644)
	srv := fake.NewT(t)
	t.Cleanup(srv.Close)
	cfg := config.Default()
	cfg.Control.URL, cfg.Control.Model = srv.URL, "test-model"
	s, err := New(Options{Config: cfg, Repo: repo, Version: "test", Provider: llm.NewOllama(srv.URL), LogWriter: &logbuf.Buffer{},
		Paths: mounted(t, repo, config.Mount{Path: out, Access: "write"}, config.Mount{Path: ref, Access: "read"})})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	state := func() string {
		t.Helper()
		got, err := s.WorkspaceState(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	start := state()
	must.WriteFile(t, filepath.Join(ref, "theirs.txt"), []byte("new"), 0o644)
	if err := os.Chtimes(letter, time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if state() != start {
		t.Error("a file only touched, or one in a folder mounted to read, is a change")
	}
	must.WriteFile(t, sum, []byte("2"), 0o644)
	if state() == start {
		t.Error("a change in a folder mounted to write is not seen")
	}
	must.WriteFile(t, sum, []byte("1"), 0o644)
	if state() != start {
		t.Error("the same files are another state")
	}
	must.WriteFile(t, filepath.Join(repo, "new.txt"), nil, 0o644)
	if state() == start {
		t.Error("a new, empty file is not seen")
	}
}
