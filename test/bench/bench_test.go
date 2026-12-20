package main

import (
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/test/fakes/chat"
	"github.com/fclaude/nodwyn/test/fakes/home"
	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// The tests make git repositories and commits, so they run in a home of
// their own (test/fakes/home), keeping the Go caches they have so building
// nodwyn and running the fixture's tests need no network.
func TestMain(m *testing.M) {
	for _, k := range []string{"GOCACHE", "GOMODCACHE", "GOPATH"} {
		if out, err := exec.Command("go", "env", k).Output(); err == nil {
			os.Setenv(k, strings.TrimSpace(string(out)))
		}
	}
	done := home.Isolate()
	code := m.Run()
	done()
	os.Exit(code)
}

// fixture is a repository of two commits: the parent, where Add subtracts,
// and the fix, which makes it add and tests it. It is a commit-bench task
// with one fail-to-pass test (TestAdd) and one pass-to-pass (TestSub).
func fixture(t *testing.T) (repo, fix string) {
	t.Helper()
	repo = t.TempDir()
	write := func(name, content string) {
		must.MkdirAll(t, filepath.Dir(filepath.Join(repo, name)), 0o755)
		must.WriteFile(t, filepath.Join(repo, name), []byte(content), 0o644)
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write("go.mod", "module example.com/calc\n\ngo 1.21\n")
	write("calc/calc.go", "package calc\n\nfunc Add(a, b int) int { return a - b }\n\nfunc Sub(a, b int) int { return a - b }\n")
	write("calc/calc_test.go", "package calc\n\nimport \"testing\"\n\nfunc TestSub(t *testing.T) {\n\tif Sub(3, 2) != 1 {\n\t\tt.Fatal(\"Sub\")\n\t}\n}\n")
	run("init", "-q", "-b", "main")
	run("add", "-A")
	run("commit", "-qm", "Add and Sub")
	write("calc/calc.go", "package calc\n\nfunc Add(a, b int) int { return a + b }\n\nfunc Sub(a, b int) int { return a - b }\n")
	write("calc/calc_test.go", "package calc\n\nimport \"testing\"\n\nfunc TestSub(t *testing.T) {\n\tif Sub(3, 2) != 1 {\n\t\tt.Fatal(\"Sub\")\n\t}\n}\n\nfunc TestAdd(t *testing.T) {\n\tif Add(3, 2) != 5 {\n\t\tt.Fatal(\"Add\")\n\t}\n}\n")
	run("add", "-A")
	run("commit", "-qm", "Add adds its arguments\n\nIt subtracted them.")
	return repo, run("rev-parse", "HEAD")
}

// arm runs one arm of the benchmark on the fixture against the model the
// environment names, and returns its results.
func arm(t *testing.T, out, label, repo, manifest, scheme string) []result {
	t.Helper()
	endpoint, err := endpointFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	src, _ := filepath.Abs(filepath.Join("..", ".."))
	o := options{tasks: manifest, out: out, label: label, replicates: 1, scheme: scheme, nodwynSrc: src, commitsFrom: repo,
		wall: 2 * time.Minute, maxTurns: 1, resumes: 0, poll: 100 * time.Millisecond, endpoint: endpoint}
	if err := runBench(o); err != nil {
		t.Fatal(err)
	}
	results, err := readResults(filepath.Join(out, label, "results.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("%s: %d results, want 1", label, len(results))
	}
	return results
}

// A commit-bench task goes through the whole harness without a model or
// the network: derived from its commit, staged without history, run with
// `nodwyn run` against the scripted model, graded by the commit's tests,
// written as a results line and a summary, and compared with a second arm
// whose variant Scheme is loaded, against a keyed endpoint. The key reaches
// the endpoint but never stays on disk, and what the harness keeps to share
// names neither the endpoint nor the key.
func TestACommitBenchTaskIsRunGradedAndCompared(t *testing.T) {
	source, fix := fixture(t)
	out := t.TempDir()
	manifest := filepath.Join(t.TempDir(), "fixture.txt")
	must.WriteFile(t, manifest, []byte("# the fixture's fix\ncommit:"+fix[:12]+"\n"), 0o644)

	// The baseline: the model, Ollama's scripted fake, fixes Add with
	// fs-edit and says it is done.
	fixer := fake.NewT(t,
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "1", Name: "fs-edit", Args: map[string]any{"path": "calc/calc.go", "old": "a - b }\n\nfunc Sub", "new": "a + b }\n\nfunc Sub"}}}},
		fake.Turn{Content: "Add now adds.\n" + completeLine})
	t.Setenv("NODWYN_BENCH_PROVIDER", "ollama")
	t.Setenv("NODWYN_BENCH_URL", fixer.URL)
	t.Setenv("NODWYN_BENCH_MODEL", "fake")
	base := arm(t, out, "baseline", source, manifest, "")[0]
	if base.Resolved == nil || !*base.Resolved || base.How != "tests" || base.FailToPass != "1/1" || len(base.Regressions) != 0 {
		t.Fatalf("baseline graded %+v, want resolved by its tests with TestAdd passing", base.grade)
	}
	if base.Status != "completed" || base.Requests != 2 || base.ToolCalls != 1 || base.PatchBytes == 0 || base.Error != "" {
		t.Fatalf("baseline ran %+v (error %q), want a completed run of two requests and one tool call with a patch", base.runInfo, base.Error)
	}
	// The task was the commit's message, and the staged checkout had the
	// parent's tree and no history of the fix.
	first := string(fixer.Requests[0].Raw)
	if !strings.Contains(first, "Add adds its arguments") || !strings.Contains(first, "It subtracted them.") {
		t.Fatalf("the first request does not carry the commit's message: %.400s", first)
	}
	derived, err := os.ReadFile(filepath.Join(out, "tasks", "commit-"+fix[:12]+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var ct commitTask
	if err := json.Unmarshal(derived, &ct); err != nil {
		t.Fatal(err)
	}
	if strings.Join(ct.FailToPass, ",") != "example.com/calc/calc/TestAdd" || strings.Join(ct.PassToPass, ",") != "example.com/calc/calc/TestSub" || strings.Join(ct.Hidden, ",") != "calc/calc_test.go" {
		t.Fatalf("derived task %+v", ct)
	}
	// A run started again with the same label goes on where it stopped: the
	// attempt it has is not made again (the script has no reply left).
	arm(t, out, "baseline", source, manifest, "")
	patch, err := os.ReadFile(filepath.Join(out, "baseline", "attempts", "commit-"+fix[:12]+"-r1", "patch.diff"))
	if err != nil || !strings.Contains(string(patch), "+func Add(a, b int) int { return a + b }") {
		t.Fatalf("patch %q %v", patch, err)
	}

	// The variant, against a keyed chat-completions fake whose replies
	// change nothing: its Scheme turns off the reminder a turn that changed
	// nothing gets (lean-empty-reminders), so the model is asked once, not
	// twice, and the empty patch is unresolved.
	const key = "bench-key-that-must-not-stay-0123456789"
	echo := chat.New(key, chat.Model{ID: "echo", Context: 65536})
	t.Cleanup(echo.Close)
	t.Setenv("NODWYN_BENCH_PROVIDER", "openai")
	t.Setenv("NODWYN_BENCH_URL", echo.V1())
	t.Setenv("NODWYN_BENCH_MODEL", "echo")
	t.Setenv("NODWYN_BENCH_KEY", key)
	scheme := filepath.Join(t.TempDir(), "no-empty-reminder.scm")
	must.WriteFile(t, scheme, []byte("(define lean-empty-reminders 0)\n"), 0o644)
	variant := arm(t, out, "variant", source, manifest, scheme)[0]
	asked := echo.Requests()
	if len(asked) != 1 || !asked[0].Authenticated {
		t.Fatalf("the variant's endpoint was asked %+v, want one request carrying the key", asked)
	}
	if variant.Resolved == nil || *variant.Resolved || variant.How != "empty patch" || variant.Requests != 1 || variant.Scheme == "" {
		t.Fatalf("variant %+v %+v scheme %q, want one request and an unresolved empty patch", variant.grade, variant.runInfo, variant.Scheme)
	}

	summaryText, err := os.ReadFile(filepath.Join(out, "baseline", "summary.md"))
	if err != nil || !strings.Contains(string(summaryText), "Resolved 1 of 1 graded (100%)") || !strings.Contains(string(summaryText), "| commit:"+fix[:12]+" | 1/1 |") {
		t.Fatalf("summary.md:\n%s %v", summaryText, err)
	}
	report := compare([]result{base}, []result{variant})
	for _, want := range []string{"| commit:" + fix[:12] + " ◀ | 1/1 | 0/1 |", "baseline 1, variant 0", "p = 1"} {
		if !strings.Contains(report, want) {
			t.Fatalf("the comparison lacks %q:\n%s", want, report)
		}
	}

	// Nothing the harness left names the key, and what it keeps to share
	// names neither the endpoint nor the key.
	err = filepath.Walk(out, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), key) {
			t.Errorf("%s holds the key", path)
		}
		if name := info.Name(); (name == "results.jsonl" || name == "summary.md" || name == "settings.json") && (strings.Contains(string(data), strings.TrimPrefix(fixer.URL, "http://")) || strings.Contains(string(data), strings.TrimPrefix(echo.URL, "http://"))) {
			t.Errorf("%s names the endpoint", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// With --jobs, attempts run at once: two replicates of one task, with
// --jobs 2, each hold a request at the endpoint at the same time (one at a
// time, the second would not start while the first is held), and both are
// graded and written as whole lines of results.jsonl.
func TestAttemptsRunAtOnceWithJobs(t *testing.T) {
	source, fix := fixture(t)
	out := t.TempDir()
	manifest := filepath.Join(t.TempDir(), "fixture.txt")
	must.WriteFile(t, manifest, []byte("commit:"+fix[:12]+"\n"), 0o644)
	const key = "bench-key-jobs-0123456789"
	echo := chat.New(key, chat.Model{ID: "echo", Context: 65536})
	t.Cleanup(echo.Close)
	t.Setenv("NODWYN_BENCH_PROVIDER", "openai")
	t.Setenv("NODWYN_BENCH_URL", echo.V1())
	t.Setenv("NODWYN_BENCH_MODEL", "echo")
	t.Setenv("NODWYN_BENCH_KEY", key)
	scheme := filepath.Join(t.TempDir(), "no-empty-reminder.scm")
	must.WriteFile(t, scheme, []byte("(define lean-empty-reminders 0)\n"), 0o644)
	endpoint, err := endpointFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	src, _ := filepath.Abs(filepath.Join("..", ".."))
	o := options{tasks: manifest, out: out, label: "jobs", replicates: 2, jobs: 2, scheme: scheme, nodwynSrc: src, commitsFrom: source,
		wall: 2 * time.Minute, maxTurns: 1, resumes: 0, poll: 100 * time.Millisecond, endpoint: endpoint}
	echo.Hold()
	ran := make(chan error, 1)
	go func() { ran <- runBench(o) }()
	together := false
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if echo.Waiting() >= 2 {
			together = true
			break
		}
	}
	echo.Release()
	if err := <-ran; err != nil {
		t.Fatal(err)
	}
	if !together {
		t.Fatal("the two attempts never held a request at the endpoint at the same time")
	}
	results, err := readResults(filepath.Join(out, "jobs", "results.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	reps := map[int]bool{}
	for _, r := range results {
		if r.Resolved == nil || r.Error != "" {
			t.Errorf("replicate %d was not graded: %+v (error %q)", r.Replicate, r.grade, r.Error)
		}
		reps[r.Replicate] = true
	}
	if len(results) != 2 || !reps[1] || !reps[2] {
		t.Fatalf("results %+v, want replicates 1 and 2", results)
	}
}

// A staged checkout is the parent's tree in a repository of one commit:
// the fix is not among its objects, so no git command finds the answer.
func TestAStagedCheckoutHasNoHistory(t *testing.T) {
	source, fix := fixture(t)
	parent, err := git(t.Context(), source, "rev-parse", fix+"^")
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "repo")
	if err := stageCommit(t.Context(), source, strings.TrimSpace(parent), repo); err != nil {
		t.Fatal(err)
	}
	count, err := git(t.Context(), repo, "rev-list", "--all", "--count")
	if err != nil || strings.TrimSpace(count) != "1" {
		t.Fatalf("the staged repository has %q commits (%v), want 1", count, err)
	}
	if _, err := git(t.Context(), repo, "cat-file", "-e", fix); err == nil {
		t.Fatal("the staged repository holds the fix's commit")
	}
	code, err := os.ReadFile(filepath.Join(repo, "calc", "calc.go"))
	if err != nil || !strings.Contains(string(code), "return a - b }\n\nfunc Sub") {
		t.Fatalf("calc.go is not the parent's: %q %v", code, err)
	}
}

func TestManifestsAreReadAndChecked(t *testing.T) {
	file := filepath.Join(t.TempDir(), "tasks.txt")
	must.WriteFile(t, file, []byte("# a comment\ncommit:24f5f7f56711  # a subject\n\nswebench:django__django-15916\n"), 0o644)
	tasks, err := readManifest(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 || tasks[0] != (task{"commit", "24f5f7f56711"}) || tasks[1] != (task{"swebench", "django__django-15916"}) {
		t.Fatalf("%+v", tasks)
	}
	for _, bad := range []string{"24f5f7f56711\n", "commit:main\n", "swebench:django-15916\n", "pr:12\n", "commit:24f5f7f56711\ncommit:24f5f7f56711\n", "# nothing\n"} {
		must.WriteFile(t, file, []byte(bad), 0o644)
		if _, err := readManifest(file); err == nil {
			t.Errorf("%q was read as a manifest", bad)
		}
	}
	// The manifests in the repository are well formed.
	shipped, err := filepath.Glob(filepath.Join("tasks", "*.txt"))
	if err != nil || len(shipped) == 0 {
		t.Fatalf("no manifests in tasks/: %v", err)
	}
	for _, m := range shipped {
		if _, err := readManifest(m); err != nil {
			t.Error(err)
		}
	}
}

// The model's file at a path the instance's test patch writes is left out
// of the prediction, and the rest of the patch is kept as it was.
func TestATestPatchsFilesAreDroppedFromAPrediction(t *testing.T) {
	model := "diff --git a/src/app.py b/src/app.py\n--- a/src/app.py\n+++ b/src/app.py\n@@ -1 +1 @@\n-a\n+b\n" +
		"diff --git a/tests/test_app.py b/tests/test_app.py\nnew file mode 100644\n--- /dev/null\n+++ b/tests/test_app.py\n@@ -0,0 +1 @@\n+x\n"
	tests := "diff --git a/tests/test_app.py b/tests/test_app.py\n--- a/tests/test_app.py\n+++ b/tests/test_app.py\n@@ -1 +1 @@\n-y\n+z\n"
	if got := patchFiles(tests); len(got) != 1 || got[0] != "tests/test_app.py" {
		t.Fatalf("patchFiles = %q", got)
	}
	got := dropFiles(model, patchFiles(tests))
	if want := model[:strings.Index(model, "diff --git a/tests")]; got != want {
		t.Fatalf("dropFiles kept\n%s\nwant\n%s", got, want)
	}
	if dropFiles(model, nil) != model {
		t.Fatal("dropFiles changed a patch it had nothing to drop from")
	}
}

// SWE-bench's report is read for the instance graded: resolved, a patch
// that did not apply, and no report at all, which is not graded.
func TestSWEBenchReportsAreRead(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "report.json")
	must.WriteFile(t, file, []byte(`{"astropy__astropy-13977": {"patch_successfully_applied": true, "resolved": false,
		"tests_status": {"FAIL_TO_PASS": {"success": ["test_a"], "failure": ["test_b"]}, "PASS_TO_PASS": {"success": [], "failure": ["test_c"]}}}}`), 0o644)
	g := readSWEReport(file, "astropy__astropy-13977", nil)
	if g.Resolved == nil || *g.Resolved || g.How != "tests" || g.FailToPass != "1/2" || len(g.Failed) != 1 || len(g.Regressions) != 1 {
		t.Fatalf("%+v", g)
	}
	must.WriteFile(t, file, []byte(`{"astropy__astropy-13977": {"patch_successfully_applied": false, "resolved": false}}`), 0o644)
	if g := readSWEReport(file, "astropy__astropy-13977", nil); g.Resolved == nil || *g.Resolved || g.How != "patch does not apply" {
		t.Fatalf("%+v", g)
	}
	if g := readSWEReport(filepath.Join(dir, "none.json"), "astropy__astropy-13977", nil); g.Resolved != nil || !strings.HasPrefix(g.How, "error:") {
		t.Fatalf("a missing report was graded: %+v", g)
	}
	if got := sweImage("django__django-15916"); got != "swebench/sweb.eval.x86_64.django_1776_django-15916:latest" {
		t.Fatalf("image %s", got)
	}
}

// The comparison pairs tasks by name, takes each task's rate over its
// replicates, counts the tasks each arm resolved more often, and leaves
// out a task one arm has not graded.
func TestTheComparisonPairsTasksOverReplicates(t *testing.T) {
	yes, no := true, false
	cost := 0.5
	attempt := func(label, task string, resolved *bool) result {
		r := result{Label: label, Task: task, grade: grade{Resolved: resolved, How: "tests"}}
		r.Requests, r.Cost = 10, &cost
		return r
	}
	a := []result{attempt("base", "t1", &yes), attempt("base", "t1", &yes), attempt("base", "t2", &no), attempt("base", "t2", &yes), attempt("base", "t3", &yes), attempt("base", "t4", &yes)}
	b := []result{attempt("rule", "t1", &no), attempt("rule", "t1", &yes), attempt("rule", "t2", &yes), attempt("rule", "t2", &yes), attempt("rule", "t3", &yes), attempt("rule", "t4", nil)}
	report := compare(a, b)
	for _, want := range []string{"| t1 ◀ | 2/2 | 1/2 |", "| t2 ▶ | 1/2 | 2/2 |", "| t3 | 1/1 | 1/1 |", "3 tasks graded in both", "base 4/5", "rule 4/5", "base 1, rule 1", "p = 1"} {
		if !strings.Contains(report, want) {
			t.Errorf("the comparison lacks %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "| t4") {
		t.Errorf("t4, not graded in one arm, was compared:\n%s", report)
	}
	text := summary(a)
	for _, want := range []string{"6 attempts at 4 tasks. Resolved 5 of 6 graded (83%).", "| t2 | 1/2 | $0.5000 |"} {
		if !strings.Contains(text, want) {
			t.Errorf("the summary lacks %q:\n%s", want, text)
		}
	}
}

func TestTheSignTestIsExact(t *testing.T) {
	for _, c := range []struct {
		a, b int
		p    float64
	}{{0, 0, 1}, {1, 0, 1}, {5, 0, 0.0625}, {0, 6, 0.03125}, {8, 2, 0.109375}, {10, 10, 1}} {
		if got := signTest(c.a, c.b); math.Abs(got-c.p) > 1e-12 {
			t.Errorf("signTest(%d, %d) = %v, want %v", c.a, c.b, got, c.p)
		}
	}
}

// What the harness keeps has the endpoint's address, its host and its key
// replaced, and what an attempt and its grading run is given no
// NODWYN_BENCH_* variable to read.
func TestTheEndpointIsScrubbed(t *testing.T) {
	t.Setenv("NODWYN_BENCH_KEY", "not-a-real-key-123")
	for _, kv := range attemptEnviron() {
		if strings.HasPrefix(kv, "NODWYN_BENCH_") {
			t.Fatalf("an attempt's environment has %s", kv)
		}
	}
	e := endpoint{rawURL: "https://models.example.invalid/v1", containerURL: "http://gateway.example.invalid:8080/v1", key: "not-a-real-key-123"}
	got := e.scrub("dial https://models.example.invalid/v1/chat: refused by models.example.invalid with not-a-real-key-123; gateway.example.invalid:8080")
	if strings.Contains(got, "example.invalid") || strings.Contains(got, "not-a-real-key") {
		t.Fatalf("scrubbed: %s", got)
	}
}
