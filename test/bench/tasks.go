package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// task is one line of a manifest: a commit of this repository
// ("commit:HASH"), a SWE-bench Verified instance ("swebench:ID") or one of
// the everyday tasks written here ("everyday:ID", everyday_tasks.go).
type task struct {
	kind string // "commit", "swebench" or "everyday"
	id   string
}

func (t task) String() string { return t.kind + ":" + t.id }

// slug is the task as a directory name.
func (t task) slug() string {
	return t.kind + "-" + strings.NewReplacer("/", "_", ":", "_").Replace(t.id)
}

var (
	commitID   = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	instanceID = regexp.MustCompile(`^[A-Za-z0-9_.-]+__[A-Za-z0-9_.-]+-[0-9]+$`)
)

// readManifest reads a task manifest: one task a line, "#" to the end of a
// line a comment. The manifests in test/bench/tasks are identifiers only; a
// commit's or an instance's text is read at run time, from git or SWE-bench's
// own dataset, and never kept in the repository. An everyday task's is in
// this package, invented for it.
func readManifest(file string) ([]task, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var tasks []task
	seen := map[task]bool{}
	for n, line := range strings.Split(string(data), "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		kind, id, ok := strings.Cut(line, ":")
		t := task{kind: kind, id: id}
		switch {
		case !ok:
			return nil, fmt.Errorf("%s:%d: a task is commit:HASH, swebench:INSTANCE or everyday:ID, not %q", file, n+1, line)
		case kind == "commit" && !commitID.MatchString(id):
			return nil, fmt.Errorf("%s:%d: %q is not a commit hash", file, n+1, id)
		case kind == "swebench" && !instanceID.MatchString(id):
			return nil, fmt.Errorf("%s:%d: %q is not a SWE-bench instance id", file, n+1, id)
		case kind == "everyday" && !isEveryday(id):
			return nil, fmt.Errorf("%s:%d: no everyday task is named %q", file, n+1, id)
		case kind != "commit" && kind != "swebench" && kind != "everyday":
			return nil, fmt.Errorf("%s:%d: unknown task kind %q", file, n+1, kind)
		case seen[t]:
			return nil, fmt.Errorf("%s:%d: %s is listed twice", file, n+1, t)
		}
		seen[t] = true
		tasks = append(tasks, t)
	}
	if len(tasks) == 0 {
		return nil, fmt.Errorf("%s lists no task", file)
	}
	return tasks, nil
}

// commitTask is a commit-bench task: the commit's parent is the checkout,
// its message the task, and its tests the grade. Hidden are the test files
// the commit changed, which the attempt never sees and grading writes over
// whatever the attempt left at their paths.
type commitTask struct {
	Commit  string   `json:"commit"`
	Parent  string   `json:"parent"`
	Message string   `json:"message"`
	Hidden  []string `json:"hidden_files"`
	// Packages are the Go packages the hidden files are in, as go test
	// takes them ("./internal/guard").
	Packages []string `json:"packages"`
	// FailToPass are the tests that pass at the commit and not at its
	// parent with the hidden files in place; PassToPass pass at both. Each
	// is "import/path/TestName".
	FailToPass []string `json:"fail_to_pass"`
	PassToPass []string `json:"pass_to_pass"`
}

// prepareCommit derives a commit-bench task from a commit, by running the
// hidden files' packages at the commit and at its parent, and keeps it in
// cache so a second run or replicate does not run them again.
func prepareCommit(ctx context.Context, src, commit, cache string) (commitTask, error) {
	file := filepath.Join(cache, "commit-"+commit+".json")
	var ct commitTask
	if data, err := os.ReadFile(file); err == nil && json.Unmarshal(data, &ct) == nil {
		return ct, nil
	}
	full, err := git(ctx, src, "rev-parse", "--verify", commit+"^{commit}")
	if err != nil {
		return ct, err
	}
	ct.Commit = strings.TrimSpace(full)
	parents, err := git(ctx, src, "show", "-s", "--format=%P", ct.Commit)
	if err != nil {
		return ct, err
	}
	fields := strings.Fields(parents)
	if len(fields) != 1 {
		return ct, fmt.Errorf("commit %s has %d parents: commit-bench takes commits with one", commit, len(fields))
	}
	ct.Parent = fields[0]
	if ct.Message, err = git(ctx, src, "show", "-s", "--format=%B", ct.Commit); err != nil {
		return ct, err
	}
	ct.Message = strings.TrimSpace(ct.Message)
	changed, err := git(ctx, src, "diff", "--name-only", "--no-renames", ct.Parent, ct.Commit)
	if err != nil {
		return ct, err
	}
	packages := map[string]bool{}
	for _, f := range strings.Fields(changed) {
		if strings.HasSuffix(f, "_test.go") {
			ct.Hidden = append(ct.Hidden, f)
			packages["./"+path.Dir(f)] = true
		}
	}
	if len(ct.Hidden) == 0 {
		return ct, fmt.Errorf("commit %s changes no Go test file: commit-bench grades by the commit's tests", commit)
	}
	for p := range packages {
		ct.Packages = append(ct.Packages, p)
	}
	sort.Strings(ct.Packages)
	work, err := os.MkdirTemp(cache, "derive-")
	if err != nil {
		return ct, err
	}
	defer os.RemoveAll(work)
	after, err := testsAt(ctx, src, ct.Commit, "", nil, ct.Packages, filepath.Join(work, "commit"), true)
	if err != nil {
		return ct, fmt.Errorf("the tests at %s: %w", commit, err)
	}
	// At the parent a hidden test may not build, since it calls what the
	// commit adds: every test in its package is then one that does not pass.
	before, err := testsAt(ctx, src, ct.Parent, ct.Commit, ct.Hidden, ct.Packages, filepath.Join(work, "parent"), false)
	if err != nil {
		return ct, fmt.Errorf("the tests at %s's parent: %w", commit, err)
	}
	for name, action := range after {
		if action != "pass" {
			continue
		}
		if before[name] == "pass" {
			ct.PassToPass = append(ct.PassToPass, name)
		} else {
			ct.FailToPass = append(ct.FailToPass, name)
		}
	}
	sort.Strings(ct.FailToPass)
	sort.Strings(ct.PassToPass)
	if len(ct.FailToPass) == 0 {
		return ct, fmt.Errorf("commit %s: no test passes at the commit that does not pass at its parent", commit)
	}
	data, err := json.MarshalIndent(ct, "", "  ")
	if err != nil {
		return ct, err
	}
	return ct, os.WriteFile(file, data, 0o644)
}

// testsAt checks rev out of src into dir, puts the hidden files there as
// overlay has them (when overlay is set), and runs packages' tests. With
// mustRun, a run that reports no test at all is an error.
func testsAt(ctx context.Context, src, rev, overlay string, hidden, packages []string, dir string, mustRun bool) (map[string]string, error) {
	if err := checkout(ctx, src, rev, dir); err != nil {
		return nil, err
	}
	if overlay != "" {
		if err := writeHidden(ctx, src, overlay, hidden, dir); err != nil {
			return nil, err
		}
	}
	results, out, err := goTest(ctx, dir, packages, "")
	if mustRun && len(results) == 0 {
		return nil, fmt.Errorf("%v\n%s", err, tail(out, 2000))
	}
	return results, nil
}

// checkout writes rev's tree, and no history, into dir.
func checkout(ctx context.Context, src, rev, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	archive := exec.CommandContext(ctx, "git", "-C", src, "archive", "--format=tar", rev)
	extract := exec.CommandContext(ctx, "tar", "-x", "-C", dir)
	pipe, err := archive.StdoutPipe()
	if err != nil {
		return err
	}
	extract.Stdin = pipe
	// Each has a buffer of its own: they write at the same time.
	var archiveErr, extractErr bytes.Buffer
	archive.Stderr, extract.Stderr = &archiveErr, &extractErr
	if err := archive.Start(); err != nil {
		return err
	}
	if err := extract.Run(); err != nil {
		_ = archive.Wait()
		return fmt.Errorf("extracting %s: %v %s %s", rev, err, extractErr.String(), archiveErr.String())
	}
	if err := archive.Wait(); err != nil {
		return fmt.Errorf("git archive %s: %v %s", rev, err, archiveErr.String())
	}
	return nil
}

// writeHidden puts each hidden file in dir as rev has it, and takes away
// the ones rev does not have.
func writeHidden(ctx context.Context, src, rev string, hidden []string, dir string) error {
	for _, f := range hidden {
		dest := filepath.Join(dir, filepath.FromSlash(f))
		content, err := exec.CommandContext(ctx, "git", "-C", src, "show", rev+":"+f).Output()
		if err != nil {
			if err := os.Remove(dest); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// goTest runs go test -json in dir and returns each top-level test's last
// action ("pass", "fail", "skip"), keyed "import/path/TestName". A package
// that does not build has no tests in the map.
func goTest(ctx context.Context, dir string, packages []string, run string) (map[string]string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	args := []string{"test", "-json", "-count=1"}
	if run != "" {
		args = append(args, "-run", run)
	}
	cmd := exec.CommandContext(ctx, "go", append(args, packages...)...)
	cmd.Dir = dir
	// The tests are this checkout's and nothing else's: no workspace file
	// of the person's joins it, and the tests, the model's code when they
	// grade, do not see the endpoint's key in their environment.
	cmd.Env = append(attemptEnviron(), "GOWORK=off", "GOFLAGS=-mod=mod")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	results := map[string]string{}
	sc := bufio.NewScanner(&stdout)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var ev struct{ Action, Package, Test string }
		if json.Unmarshal(sc.Bytes(), &ev) != nil || ev.Test == "" || strings.Contains(ev.Test, "/") {
			continue
		}
		switch ev.Action {
		case "pass", "fail", "skip":
			results[ev.Package+"/"+ev.Test] = ev.Action
		}
	}
	return results, stdout.String() + stderr.String(), err
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %v %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// sweInstance is the part of a SWE-bench Verified row an attempt needs.
type sweInstance struct {
	InstanceID       string `json:"instance_id"`
	Repo             string `json:"repo"`
	BaseCommit       string `json:"base_commit"`
	ProblemStatement string `json:"problem_statement"`
	TestPatch        string `json:"test_patch"`
}

// sweDataset is SWE-bench Verified's name on the Hugging Face hub, where
// SWE-bench's own evaluation reads it too.
const sweDataset = "princeton-nlp/SWE-bench_Verified"

// loadSWEBench reads the instances the manifest names from a local copy of
// SWE-bench Verified (NODWYN_BENCH_SWEBENCH_DATASET, JSONL), or fetches the
// dataset once with the datasets package into the run's directory. The
// dataset is not vendored in the repository.
func loadSWEBench(ctx context.Context, out string, want []task) (map[string]sweInstance, error) {
	file := os.Getenv("NODWYN_BENCH_SWEBENCH_DATASET")
	if file == "" {
		file = filepath.Join(out, "swebench-verified.jsonl")
		if _, err := os.Stat(file); err != nil {
			fetch := `import json, sys
from datasets import load_dataset
with open(sys.argv[2], "w") as f:
    for row in load_dataset(sys.argv[1], split="test"):
        f.write(json.dumps(dict(row)) + "\n")`
			cmd := exec.CommandContext(ctx, python(), "-c", fetch, sweDataset, file+".part")
			if out, err := cmd.CombinedOutput(); err != nil {
				return nil, fmt.Errorf("fetching %s (pip install swebench, or set NODWYN_BENCH_SWEBENCH_DATASET): %v\n%s", sweDataset, err, tail(string(out), 2000))
			}
			if err := os.Rename(file+".part", file); err != nil {
				return nil, err
			}
		}
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	wanted := map[string]bool{}
	for _, t := range want {
		wanted[t.id] = true
	}
	found := map[string]sweInstance{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var row sweInstance
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			return nil, fmt.Errorf("%s: %v", file, err)
		}
		if wanted[row.InstanceID] {
			found[row.InstanceID] = row
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for id := range wanted {
		if _, ok := found[id]; !ok {
			return nil, fmt.Errorf("%s is not in %s", id, file)
		}
	}
	return found, nil
}

// python is the interpreter with SWE-bench's harness installed.
func python() string {
	if p := os.Getenv("NODWYN_BENCH_PYTHON"); p != "" {
		return p
	}
	return "python3"
}
