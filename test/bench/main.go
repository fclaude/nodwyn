// Command bench is nodwyn's benchmark (ADR 69): it runs `nodwyn run` on a
// task set, grades each attempt, and writes what it measured, so a working
// rule's claim to have been measured (ADR 32) can be measured again by
// anyone with a model endpoint.
//
//	go run ./test/bench run --tasks test/bench/tasks/commit-bench-10.txt --out DIR --label baseline
//	go run ./test/bench report DIR/baseline/results.jsonl
//	go run ./test/bench compare DIR/baseline/results.jsonl DIR/variant/results.jsonl
//
// A task is one of this repository's commits (commit-bench: the commit's
// message is the task, its tests the grade), a SWE-bench Verified instance
// (graded by SWE-bench's own harness) or an everyday task on a plain folder of
// documents (graded by code that reads the folder). The endpoint comes from the
// environment (NODWYN_BENCH_*), never from a file in the repository: what the
// harness keeps in results.jsonl and summary.md names neither its address,
// its key nor its model, and the key is deleted with each attempt's
// configuration once the attempt ends.
package main

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func main() {
	if err := cli(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "bench:", err)
		os.Exit(1)
	}
}

const usage = `usage:
  bench run --tasks FILE --out DIR [--label NAME] [--replicates N] [--scheme FILE] [--nodwyn-src DIR]
            [--commits-from DIR] [--wall 40m] [--max-turns 3] [--resumes 2] [--cost-cap USD]
  bench report RESULTS.jsonl
  bench compare BASELINE.jsonl VARIANT.jsonl

The endpoint is read from the environment (test/bench/README.md):
  NODWYN_BENCH_PROVIDER  ollama, openai or anthropic
  NODWYN_BENCH_URL       the endpoint's address, with its version path
  NODWYN_BENCH_MODEL     the model to ask
  NODWYN_BENCH_KEY       its key, unset for a keyless server
  NODWYN_BENCH_DIALECT, NODWYN_BENCH_NUM_CTX, NODWYN_BENCH_CONFIG (optional)
SWE-bench tasks also need Docker, NODWYN_BENCH_DOCKER_NETWORK and a Python with
the swebench package (NODWYN_BENCH_PYTHON).`

func cli(args []string) error {
	if len(args) == 0 {
		return errors.New(strings.TrimSpace(usage))
	}
	switch args[0] {
	case "run":
		opts, err := parseRun(args[1:])
		if err != nil {
			return err
		}
		return runBench(opts)
	case "report":
		if len(args) != 2 {
			return errors.New("report takes one results file")
		}
		results, err := readResults(args[1])
		if err != nil {
			return err
		}
		fmt.Print(summary(results))
		return nil
	case "compare":
		if len(args) != 3 {
			return errors.New("compare takes two results files: the baseline, then the variant")
		}
		a, err := readResults(args[1])
		if err != nil {
			return err
		}
		b, err := readResults(args[2])
		if err != nil {
			return err
		}
		fmt.Print(compare(a, b))
		return nil
	case "-h", "-help", "--help", "help":
		fmt.Println(usage)
		return nil
	}
	return fmt.Errorf("unknown command %q\n%s", args[0], usage)
}

// options are one benchmark run's settings: one label, one variant, every
// task in the manifest, each the given number of times.
type options struct {
	tasks      string
	out        string
	label      string
	replicates int
	// jobs is how many attempts run at once. Each has its own checkout,
	// configuration, data and daemon, so they share only the endpoint.
	jobs int
	// scheme is a variant's Scheme, appended to each staged checkout's
	// .nodwyn/init.scm and trusted for the attempt: how a working rule is
	// left out (its switch redefined) for an A/B against the baseline.
	scheme string
	// nodwynSrc is the checkout nodwyn is built from: a branch with a rule
	// removed from internal/loop is the other way to make a variant.
	nodwynSrc string
	// commitsFrom is the repository commit-bench reads its commits from.
	commitsFrom string
	wall        time.Duration
	maxTurns    int
	resumes     int
	costCap     float64
	// poll is how often the attempt asks for the run's state.
	poll     time.Duration
	endpoint endpoint
}

func parseRun(args []string) (options, error) {
	root := repoRoot()
	o := options{}
	fs := flag.NewFlagSet("bench run", flag.ContinueOnError)
	fs.StringVar(&o.tasks, "tasks", "", "the task manifest (test/bench/tasks/*.txt)")
	fs.StringVar(&o.out, "out", os.Getenv("NODWYN_BENCH_OUT"), "where attempts and results go, outside the repository (default $NODWYN_BENCH_OUT)")
	fs.StringVar(&o.label, "label", "baseline", "the name of this arm, the directory under --out its results go in")
	fs.IntVar(&o.replicates, "replicates", 1, "attempts per task")
	fs.IntVar(&o.jobs, "jobs", 1, "attempts run at once")
	fs.StringVar(&o.scheme, "scheme", "", "a Scheme file appended to each checkout's .nodwyn/init.scm (a variant)")
	fs.StringVar(&o.nodwynSrc, "nodwyn-src", root, "the checkout nodwyn is built from")
	fs.StringVar(&o.commitsFrom, "commits-from", root, "the repository commit-bench's commits are read from")
	fs.DurationVar(&o.wall, "wall", 40*time.Minute, "each attempt's whole run, nodwyn run --budget-wall")
	fs.IntVar(&o.maxTurns, "max-turns", 3, "each attempt's turns, nodwyn run --max-turns")
	fs.IntVar(&o.resumes, "resumes", 2, "how often a run stopped for marking no plan step is resumed")
	fs.Float64Var(&o.costCap, "cost-cap", 0, "each attempt's spend in USD, nodwyn run --budget-cost (0: none)")
	fs.DurationVar(&o.poll, "poll", 5*time.Second, "how often an attempt's state is read")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	switch {
	case fs.NArg() != 0:
		return o, fmt.Errorf("run takes flags only, not %q", fs.Arg(0))
	case o.tasks == "":
		return o, errors.New("run needs --tasks FILE")
	case o.out == "":
		return o, errors.New("run needs --out DIR (or NODWYN_BENCH_OUT), a directory outside the repository")
	case o.replicates < 1:
		return o, errors.New("--replicates is at least 1")
	case o.jobs < 1:
		return o, errors.New("--jobs is at least 1")
	case strings.ContainsAny(o.label, `/\`) || o.label == "" || o.label == "." || o.label == "..":
		return o, errors.New("--label is a plain name")
	case o.wall <= 0 || o.maxTurns < 1 || o.resumes < 0 || o.costCap < 0:
		return o, errors.New("--wall, --max-turns, --resumes and --cost-cap are positive")
	}
	var err error
	if o.out, err = filepath.Abs(o.out); err != nil {
		return o, err
	}
	if inside(o.out, root) {
		return o, fmt.Errorf("--out %s is inside the repository: attempts hold session logs that name the endpoint", o.out)
	}
	o.endpoint, err = endpointFromEnv()
	return o, err
}

// endpoint is the model the attempts ask, from the environment.
type endpoint struct {
	provider, rawURL, model, key, dialect, numCtx string
	// containerURL is the endpoint's address as a SWE-bench container sees
	// it, when that differs (an endpoint on the host's loopback).
	containerURL string
	// extra is a TOML file appended to each attempt's config.toml: prices,
	// [window], other [models.*]. It is the person's, outside the repository.
	extra string
}

func endpointFromEnv() (endpoint, error) {
	e := endpoint{
		provider:     os.Getenv("NODWYN_BENCH_PROVIDER"),
		rawURL:       os.Getenv("NODWYN_BENCH_URL"),
		model:        os.Getenv("NODWYN_BENCH_MODEL"),
		key:          os.Getenv("NODWYN_BENCH_KEY"),
		dialect:      os.Getenv("NODWYN_BENCH_DIALECT"),
		numCtx:       os.Getenv("NODWYN_BENCH_NUM_CTX"),
		containerURL: os.Getenv("NODWYN_BENCH_CONTAINER_URL"),
		extra:        os.Getenv("NODWYN_BENCH_CONFIG"),
	}
	switch {
	case e.provider == "" || e.rawURL == "" || e.model == "":
		return e, errors.New("set NODWYN_BENCH_PROVIDER, NODWYN_BENCH_URL and NODWYN_BENCH_MODEL (and NODWYN_BENCH_KEY for a keyed endpoint)")
	case e.provider != "ollama" && e.provider != "openai" && e.provider != "anthropic":
		return e, fmt.Errorf("NODWYN_BENCH_PROVIDER is ollama, openai or anthropic, not %q", e.provider)
	}
	for _, u := range []string{e.rawURL, e.containerURL} {
		if parsed, err := url.Parse(u); u != "" && (err != nil || parsed.Host == "") {
			return e, errors.New("NODWYN_BENCH_URL and NODWYN_BENCH_CONTAINER_URL are URLs, such as https://host/v1")
		}
	}
	if n, err := strconv.Atoi(e.numCtx); e.numCtx != "" && (err != nil || n < 1024) {
		return e, errors.New("NODWYN_BENCH_NUM_CTX is a context length in tokens, such as 163840")
	}
	if e.extra != "" {
		if _, err := os.Stat(e.extra); err != nil {
			return e, fmt.Errorf("NODWYN_BENCH_CONFIG: %v", err)
		}
	}
	if e.containerURL == "" {
		e.containerURL = e.rawURL
	}
	return e, nil
}

// scrub takes the endpoint's address, host and key out of text the harness
// keeps (a run's reason, a grading error), so results.jsonl and summary.md
// can be shared as they are.
func (e endpoint) scrub(s string) string {
	for _, secret := range []struct{ value, as string }{
		{e.key, "[bench key]"},
		{strings.TrimRight(e.rawURL, "/"), "[bench url]"},
		{strings.TrimRight(e.containerURL, "/"), "[bench url]"},
		{hostOf(e.rawURL), "[bench host]"},
		{hostOf(e.containerURL), "[bench host]"},
	} {
		if len(secret.value) >= 4 {
			s = strings.ReplaceAll(s, secret.value, secret.as)
		}
	}
	return s
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// repoRoot is the repository the harness runs from.
func repoRoot() string {
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		wd, _ := os.Getwd()
		return wd
	}
	return strings.TrimSpace(string(out))
}

// inside reports whether path is dir or below it.
func inside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
