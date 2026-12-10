package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

// nodwyn hosts lists the hosts people allowed a project (ADR 65) and takes
// one off; a later list no longer has it.
func TestCLIHostsListAndRemove(t *testing.T) {
	dir, repo := t.TempDir(), t.TempDir()
	run := func(wantOK bool, args ...string) string {
		t.Helper()
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestCLIHelper$", "--", "hosts", "--repo", repo}, args...)...)
		cmd.Env = append(os.Environ(), "NODWYN_TEST_CLI=1", quickExit, "XDG_CONFIG_HOME="+filepath.Join(dir, "config"), "XDG_DATA_HOME="+filepath.Join(dir, "data"))
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantOK {
			t.Fatalf("hosts %v: %v\n%s", args, err, out)
		}
		// The helper is a test binary, which says PASS as it ends.
		return strings.TrimSuffix(string(out), "PASS\n")
	}
	if out := run(true); !strings.Contains(out, "No host was allowed") {
		t.Fatalf("an empty list: %s", out)
	}
	// The list a person's yes writes, in the project's folder of nodwyn's
	// data directory.
	file := core.ProjectHostsFile(config.Paths{DataDir: filepath.Join(dir, "data", "nodwyn")}, config.CanonicalPath(repo))
	must.MkdirAll(t, filepath.Dir(file), 0o700)
	must.WriteFile(t, file, []byte(`{"hosts":[{"host":"github.com","actor":"person","at":"2026-12-10T00:00:00Z"},{"host":"example.org:8443","at":"2026-12-10T00:00:00Z"}]}`), 0o600)
	if out := run(true); out != "example.org:8443\ngithub.com\n" {
		t.Fatalf("the list: %q", out)
	}
	run(true, "--remove", "github.com")
	if out := run(true); out != "example.org:8443\n" {
		t.Fatalf("after removing github.com: %q", out)
	}
	if out := run(false, "--remove", "github.com"); !strings.Contains(out, "not on the project's hosts") {
		t.Fatalf("removing it twice: %s", out)
	}
}
