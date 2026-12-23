package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"

	"github.com/creack/pty"
)

// typist runs the CLI in a pseudo-terminal, as a person at one does, and
// answers what it asks.
type typist struct {
	t    *testing.T
	tty  *os.File
	mu   sync.Mutex
	seen strings.Builder
	at   int
	done chan struct{} // closed when the command ends
}

func typeAt(t *testing.T, dir string, args ...string) *typist {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestCLIHelper$", "--"}, args...)...)
	// The task's folder is beside the configuration, never around it.
	cmd.Dir = filepath.Join(dir, "work")
	must.MkdirAll(t, cmd.Dir, 0o755)
	cmd.Env = lineEnv(t, dir)
	tty, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	p := &typist{t: t, tty: tty, done: make(chan struct{})}
	go func() {
		defer close(p.done)
		buf := make([]byte, 4096)
		for {
			n, err := tty.Read(buf)
			p.mu.Lock()
			p.seen.Write(buf[:n])
			p.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		tty.Close()
		<-p.done
	})
	return p
}

func (p *typist) all() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.seen.String()
}

// waits waits for text after what was last waited for.
func (p *typist) waits(text string) {
	p.t.Helper()
	ended := false
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline) && !ended; time.Sleep(10 * time.Millisecond) {
		select {
		case <-p.done:
			ended = true
		default:
		}
		if i := strings.Index(p.all()[p.at:], text); i >= 0 {
			p.at += i + len(text)
			return
		}
	}
	p.t.Fatalf("the terminal never said %q:\n%s", text, p.all())
}

// answers waits for a question and types a line.
func (p *typist) answers(question, line string) {
	p.t.Helper()
	p.waits(question)
	if _, err := fmt.Fprintf(p.tty, "%s\r", line); err != nil {
		p.t.Fatal(err)
	}
}

// nodwyn in a terminal with no model set up printed a table to paste. It asks
// for one, saves it as the default, and goes on to the task in the same run.
func TestLineModeAsksForTheFirstModel(t *testing.T) {
	dir := t.TempDir()
	srv := fake.NewT(t, fake.Turn{Content: "hello from the model"})
	p := typeAt(t, dir)
	p.answers("Number [1]: ", "9")
	p.waits("A number from 1 to 5.")
	p.answers("Number [1]: ", "")
	p.answers("Address [http://localhost:11434]: ", srv.URL)
	p.answers("Model, by number or name: ", "1")
	p.waits("is the default for new tasks")
	p.waits("log: ")
	if conf := readConfig(t, dir); !strings.Contains(conf, "[control]") || !strings.Contains(conf, srv.URL) {
		t.Fatalf("config.toml:\n%s", conf)
	}
}

// A server that wants a key gets one that is asked for unseen and kept in a
// keychain made on the way; a mistyped key is put right without starting over.
func TestLineModeKeepsTheFirstModelsKeyInTheKeychain(t *testing.T) {
	const key = "sk-test-first-model"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"small"},{"id":"large"}]}`)
	}))
	defer srv.Close()
	dir := t.TempDir()
	p := typeAt(t, dir)
	p.answers("Number [1]: ", "5")
	p.answers("Address, with /v1 where the server has it: ", srv.URL+"/v1")
	p.answers("Enter for none): ", "sk-test-mistyped")
	p.answers("new keychain passphrase: ", "short")
	p.answers("again: ", "short")
	p.answers("new keychain passphrase: ", "a long passphrase")
	p.answers("again: ", "a long passphrase")
	p.answers("Enter to give the address and key again): ", "")
	p.answers("Address, with /v1 where the server has it: ", srv.URL+"/v1")
	p.answers("Enter for none): ", key)
	p.answers("Model, by number or name: ", "large")
	p.waits("large is the default for new tasks")
	p.waits("log: ")
	conf := readConfig(t, dir)
	if !strings.Contains(conf, `"large"`) || strings.Contains(conf, "sk-test") {
		t.Fatalf("config.toml:\n%s", conf)
	}
	if seen := p.all(); strings.Contains(seen, "sk-test") || strings.Contains(seen, "a long passphrase") {
		t.Fatalf("a secret was shown:\n%s", seen)
	}
}

func readConfig(t *testing.T, dir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "config", "nodwyn", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
