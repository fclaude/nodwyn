package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/test/fakes/must"
)

// One rule places the flags: the shared ones go before the command, and a
// command refuses the ones it does not read, whether they come before it or
// after. They used to be taken in silence by sessions, replay, memory and
// the rest, or for a file name or an argument.
func TestSharedFlagsAreRefusedWhereTheyDoNothing(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) (string, error) {
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestCLIHelper$", "--"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "NODWYN_TEST_CLI=1", quickExit, "XDG_CONFIG_HOME="+filepath.Join(dir, "config"), "XDG_DATA_HOME="+filepath.Join(dir, "data"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--model", "x", "--yolo", "sessions"}, "sessions: --model is not an option of sessions"},
		{[]string{"--repo", "/tmp", "paths"}, "paths: --repo is not an option of paths"},
		{[]string{"--yolo", "memory", "search", "words"}, "memory: --yolo is not an option of memory"},
		{[]string{"--model", "x", "replay", "ID"}, "replay: --model is not an option of replay"},
		{[]string{"--repo", "/tmp", "eval", "-e", "1"}, "eval: --repo is not an option of eval"},
		{[]string{"versions", "foo.txt", "--repo", "/tmp"}, "versions: put --repo before versions"},
		{[]string{"replay", "ID", "--show-thinking"}, "replay: put --show-thinking before replay"},
		{[]string{"chat", "--repo", "/tmp"}, "chat: put --repo before chat"},
		{[]string{"chat", "garbage"}, `chat: unexpected argument "garbage"`},
		{[]string{"chat", "--url", "x"}, "chat: --url is no longer taken"},
		{[]string{"sessions", "--url", "x"}, "sessions: --url is no longer taken"},
		{[]string{"--url", "x", "chat"}, "chat: --url is no longer taken"},
	} {
		out, err := run(c.args...)
		if err == nil || !strings.Contains(out, c.want) {
			t.Errorf("%v: %v\n%s\nwant %q", c.args, err, out, c.want)
		}
	}
	// What a command does read goes before it, and the deprecated --plain,
	// which nothing reads, still passes where a script may have it.
	for _, args := range [][]string{{"--show-thinking", "replay", "missing.jsonl"}, {"--plain", "sessions", "--ids"}, {"--repo", dir, "versions", "x.txt"}} {
		if out, err := run(args...); strings.Contains(out, "option of") || strings.Contains(out, "put --") {
			t.Errorf("%v refused: %v\n%s", args, err, out)
		}
	}
	if out, err := run("--plain", "sessions", "--ids"); err != nil {
		t.Errorf("--plain sessions: %v\n%s", err, out)
	}
}

// A command's --help printed its usage and then failed with "nodwyn: flag:
// help requested"; nodwyn version took any argument and printed the version;
// and run status ID --socket PATH said the ID was missing. Help succeeds,
// version refuses what it does not read, and run says where the flag goes.
func TestHelpVersionAndAMisplacedRunFlagAnswerAsTheySay(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) (string, error) {
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestCLIHelper$", "--"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "NODWYN_TEST_CLI=1", quickExit, "XDG_CONFIG_HOME="+filepath.Join(dir, "config"), "XDG_DATA_HOME="+filepath.Join(dir, "data"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	for _, args := range [][]string{{"run", "--help"}, {"run", "status", "-h"}} {
		out, err := run(args...)
		if err != nil || strings.Contains(out, "help requested") || !strings.Contains(out, "Usage of nodwyn") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	for args, want := range map[string]string{
		"version --x":              "version takes no arguments",
		"version extra":            "version takes no arguments",
		"run status ID --socket x": "put --socket before the session ID",
	} {
		if out, err := run(strings.Fields(args)...); err == nil || !strings.Contains(out, want) {
			t.Errorf("%s: %v\n%s\nwant %q", args, err, out, want)
		}
	}
	if out, err := run("version"); err != nil || !strings.Contains(out, "nodwyn ") {
		t.Errorf("version: %v\n%s", err, out)
	}
}

// Every command is in the overview and has a page of its own, by help and by
// its --help, and no page is of a command that is gone: the one usage text
// listed a removed command, nodwyn help was unknown, and --help was refused
// or taken for an argument by most commands.
func TestEveryCommandHasItsHelp(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) (string, error) {
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestCLIHelper$", "--"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "NODWYN_TEST_CLI=1", quickExit, "XDG_CONFIG_HOME="+filepath.Join(dir, "config"), "XDG_DATA_HOME="+filepath.Join(dir, "data"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	all, err := run("help")
	if err != nil {
		t.Fatalf("help: %v\n%s", err, all)
	}
	known := map[string]bool{"version": true, "licenses": true}
	for name := range commands {
		if name != "" {
			known[name] = true
		}
	}
	for _, p := range pages {
		if p.name == "" {
			continue
		}
		if !known[p.name] {
			t.Errorf("help lists %s, which is no command", p.name)
		}
		delete(known, p.name)
		if !strings.Contains(all, "\n  "+p.name+" ") {
			t.Errorf("the overview leaves out %s", p.name)
		}
		for _, args := range [][]string{{"help", p.name}, {p.name, "--help"}, {p.name, "-h"}} {
			out, err := run(args...)
			if err != nil || !strings.HasPrefix(out, "nodwyn "+p.name+": "+p.brief) {
				t.Errorf("%v: %v\n%s", args, err, out)
			}
			if p.ownFlags != strings.Contains(out, "Usage of ") {
				t.Errorf("%v: its flags are not as the page says\n%s", args, out)
			}
		}
	}
	for name := range known {
		t.Errorf("%s has no page", name)
	}
	// A command's old name answers its help as the name it has now does.
	for _, args := range [][]string{{"help", "workflows"}, {"workflows", "--help"}, {"workflows", "-h"}} {
		out, err := run(args...)
		if err != nil || !strings.HasPrefix(out, "nodwyn schedules: ") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	if out, _ := run("help", "chat"); !strings.Contains(out, "-resume") {
		t.Errorf("help chat leaves out the flags that go before a command:\n%s", out)
	}
	for args, want := range map[string]string{"help nothing": "unknown command", "nothing": "nodwyn help lists them", "help run app": "help takes one command"} {
		if out, err := run(strings.Fields(args)...); err == nil || !strings.Contains(out, want) {
			t.Errorf("%s: %v\n%s", args, err, out)
		}
	}
	if out, err := run("fix the tests"); err == nil || !strings.Contains(out, `nodwyn run "fix the tests"`) {
		t.Errorf("a message in a command's place: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "data")); !os.IsNotExist(err) {
		t.Errorf("asking for help made nodwyn's data directory: %v", err)
	}
}

// A run's message is one argument or a file, never a guess between them.
func TestRunMessage(t *testing.T) {
	file := filepath.Join(t.TempDir(), "task.md")
	must.WriteFile(t, file, []byte("from the file"), 0o600)
	for _, c := range []struct {
		args       []string
		task, want string
		err        string
	}{
		{args: []string{"fix the tests"}, want: "fix the tests"},
		{task: file, want: "from the file"},
		{args: []string{"fix"}, task: file, err: "not both"},
		{args: []string{"fix", "the", "tests"}, err: "in quotes"},
		{args: []string{"fix the tests", "--yolo"}, err: "put --yolo before the message"},
		{args: []string{" "}, err: "empty"},
		{args: []string{strings.Repeat("x", 64<<10+1)}, err: "64 KiB"},
		{err: "run requires a message"},
	} {
		got, err := runMessage(c.args, c.task)
		if got != c.want || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%.40v --task %q: %q, %v", c.args, c.task, got, err)
		}
	}
}
