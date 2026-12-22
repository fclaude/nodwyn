package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// runBench runs one arm: every task of the manifest, each replicate, up to
// o.jobs attempts at a time. Each attempt's line is appended to
// OUT/LABEL/results.jsonl as soon as it is graded, and a run started again
// with the same label skips the attempts that file already has, so an
// interrupted run goes on where it stopped. summary.md is written at the end.
func runBench(o options) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tasks, err := readManifest(o.tasks)
	if err != nil {
		return err
	}
	arm := filepath.Join(o.out, o.label)
	cache := filepath.Join(o.out, "tasks")
	for _, d := range []string{filepath.Join(arm, "attempts"), filepath.Join(arm, "bin"), cache} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	resultsFile := filepath.Join(arm, "results.jsonl")
	done := map[string]bool{}
	if previous, err := readResults(resultsFile); err == nil {
		for _, r := range previous {
			done[fmt.Sprintf("%s#%d", r.Task, r.Replicate)] = true
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var schemeSum string
	if o.scheme != "" {
		data, err := os.ReadFile(o.scheme)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		schemeSum = hex.EncodeToString(sum[:])
	}
	version, err := describe(o.nodwynSrc)
	if err != nil {
		return err
	}
	bin := filepath.Join(arm, "bin", "nodwyn")
	if err := buildNodwyn(ctx, o.nodwynSrc, version, bin, ""); err != nil {
		return err
	}
	var swe []task
	for _, t := range tasks {
		if t.kind == "swebench" {
			swe = append(swe, t)
		}
	}
	var instances map[string]sweInstance
	var linuxBin string
	if len(swe) > 0 {
		if instances, err = loadSWEBench(ctx, o.out, swe); err != nil {
			return err
		}
		linuxBin = filepath.Join(arm, "bin", "linux-amd64", "nodwyn")
		if err := buildNodwyn(ctx, o.nodwynSrc, version, linuxBin, "linux/amd64"); err != nil {
			return err
		}
	}
	if err := writeSettings(filepath.Join(arm, "settings.json"), o, version, schemeSum); err != nil {
		return err
	}
	type pending struct {
		t   task
		rep int
	}
	var queue []pending
	for rep := 1; rep <= o.replicates; rep++ {
		for _, t := range tasks {
			if !done[fmt.Sprintf("%s#%d", t, rep)] {
				queue = append(queue, pending{t, rep})
			}
		}
	}
	// A commit-bench task is derived once, before any attempt, so that two
	// replicates running at once do not both derive it into the cache; an
	// attempt whose task could not be derived records why, as before.
	for _, p := range queue {
		if p.t.kind == "commit" {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			_, _ = prepareCommit(ctx, o.commitsFrom, p.t.id, cache)
		}
	}
	var (
		mu       sync.Mutex
		firstErr error
		wg       sync.WaitGroup
	)
	slots := make(chan struct{}, max(o.jobs, 1))
	for _, p := range queue {
		if ctx.Err() != nil {
			break
		}
		mu.Lock()
		failed := firstErr != nil
		mu.Unlock()
		if failed {
			break
		}
		slots <- struct{}{}
		wg.Add(1)
		go func(t task, rep int) {
			defer wg.Done()
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			r := result{Label: o.label, Task: t.String(), Replicate: rep, Nodwyn: version, Scheme: schemeSum}
			dir := filepath.Join(arm, "attempts", fmt.Sprintf("%s-r%d", t.slug(), rep))
			fmt.Fprintf(os.Stderr, "bench: %s %s replicate %d\n", o.label, t, rep)
			switch t.kind {
			case "commit":
				attemptCommit(ctx, o, bin, cache, t, dir, &r)
			case "everyday":
				attemptEveryday(ctx, o, bin, t, dir, &r)
			default:
				attemptSWE(ctx, o, linuxBin, instances[t.id], dir, &r)
			}
			if ctx.Err() != nil {
				// An attempt the person interrupted is no measurement.
				return
			}
			r.Reason, r.Error, r.How = o.endpoint.scrub(r.Reason), o.endpoint.scrub(r.Error), o.endpoint.scrub(r.How)
			for _, texts := range [][]string{r.Failed, r.ChecksFailed} {
				for i := range texts {
					texts[i] = o.endpoint.scrub(texts[i])
				}
			}
			// One line at a time: results.jsonl is read back line by line.
			mu.Lock()
			defer mu.Unlock()
			if err := appendResult(resultsFile, r); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			fmt.Fprintf(os.Stderr, "bench: %s %s r%d: %s, %s, %d requests, %d tool calls\n", o.label, t, rep, verdict(r), r.Status, r.Requests, r.ToolCalls)
		}(p.t, p.rep)
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	results, err := readResults(resultsFile)
	if err != nil {
		return err
	}
	report := summary(results)
	if err := os.WriteFile(filepath.Join(arm, "summary.md"), []byte(report), 0o644); err != nil {
		return err
	}
	fmt.Print(report)
	return nil
}

func verdict(r result) string {
	switch {
	case r.Error != "" && r.Resolved == nil:
		return "error: " + r.Error
	case r.Resolved == nil:
		return "not graded (" + r.How + ")"
	case *r.Resolved:
		return "resolved"
	}
	return "unresolved (" + r.How + ")"
}

// attemptCommit stages a commit-bench task (the parent's tree as a new
// repository with one commit, so no history holds the answer), runs nodwyn
// on it and grades the patch.
func attemptCommit(ctx context.Context, o options, bin, cache string, t task, dir string, r *result) {
	ct, err := prepareCommit(ctx, o.commitsFrom, t.id, cache)
	if err != nil {
		r.Error = err.Error()
		return
	}
	if err := freshDir(dir); err != nil {
		r.Error = err.Error()
		return
	}
	repo := filepath.Join(dir, "repo")
	defer os.RemoveAll(repo)
	if err := stageCommit(ctx, o.commitsFrom, ct.Parent, repo); err != nil {
		r.Error = err.Error()
		return
	}
	if err := os.WriteFile(filepath.Join(dir, "task.md"), []byte(fmt.Sprintf(commitPrompt, ct.Message)), 0o644); err != nil {
		r.Error = err.Error()
		return
	}
	start := time.Now()
	runErr := runOnHost(ctx, o, bin, repo, dir, false)
	r.runInfo = collect(dir)
	r.Seconds = time.Since(start).Round(time.Second).Seconds()
	if runErr != nil {
		r.Error = runErr.Error()
	}
	if ctx.Err() == nil {
		r.grade = gradeCommit(ctx, o.commitsFrom, ct, filepath.Join(dir, "patch.diff"), filepath.Join(dir, "grade"))
	}
}

// stageCommit writes rev's tree into repo as a new repository whose one
// commit is that tree.
func stageCommit(ctx context.Context, src, rev, repo string) error {
	if err := checkout(ctx, src, rev, repo); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "-A"},
		{"-c", "user.name=nodwyn bench", "-c", "user.email=bench@nodwyn.invalid", "-c", "commit.gpgsign=false", "commit", "-q", "--no-verify", "-m", "base"},
	} {
		if _, err := git(ctx, repo, args...); err != nil {
			return err
		}
	}
	return nil
}

// attemptSWE runs nodwyn in a SWE-bench instance's container and grades
// the patch with SWE-bench's evaluation.
func attemptSWE(ctx context.Context, o options, linuxBin string, inst sweInstance, dir string, r *result) {
	if err := freshDir(dir); err != nil {
		r.Error = err.Error()
		return
	}
	prompt := fmt.Sprintf(swePrompt, inst.InstanceID, inst.Repo, inst.BaseCommit, inst.ProblemStatement)
	if err := os.WriteFile(filepath.Join(dir, "task.md"), []byte(prompt), 0o644); err != nil {
		r.Error = err.Error()
		return
	}
	start := time.Now()
	runErr := runInContainer(ctx, o, linuxBin, inst, dir)
	r.runInfo = collect(dir)
	r.Seconds = time.Since(start).Round(time.Second).Seconds()
	if runErr != nil {
		r.Error = runErr.Error()
	}
	if ctx.Err() == nil {
		runID := fmt.Sprintf("%s-r%d", o.label, r.Replicate)
		r.grade = gradeSWE(ctx, inst, o.label, filepath.Join(dir, "patch.diff"), dir, runID)
	}
}

// freshDir empties dir: an attempt that was interrupted left its files.
func freshDir(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o755)
}

// describe names the build in src as the Makefile does.
func describe(src string) (string, error) {
	out, err := exec.Command("git", "-C", src, "describe", "--always", "--dirty", "--abbrev=12", "--exclude=*").Output()
	if err != nil {
		return "", fmt.Errorf("--nodwyn-src %s is not a git checkout of nodwyn: %v", src, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// buildNodwyn builds src's nodwyn into bin, for this machine or for
// platform ("linux/amd64", the SWE-bench images').
func buildNodwyn(ctx context.Context, src, version, bin, platform string) error {
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-ldflags", "-X main.version="+version, "-o", bin, "./cmd/nodwyn")
	cmd.Dir = src
	cmd.Env = os.Environ()
	if goos, goarch, ok := strings.Cut(platform, "/"); ok {
		cmd.Env = append(cmd.Env, "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("building nodwyn from %s: %v\n%s", src, err, out)
	}
	return nil
}

// writeSettings records how the arm ran, beside its results: the limits,
// the variant and the build, and nothing that names the endpoint.
func writeSettings(file string, o options, version, schemeSum string) error {
	data, err := json.MarshalIndent(map[string]any{
		"label": o.label, "tasks": o.tasks, "replicates": o.replicates, "nodwyn": version,
		"scheme": o.scheme, "scheme_sha256": schemeSum, "wall": o.wall.String(), "max_turns": o.maxTurns,
		"resumes": o.resumes, "cost_cap_usd": o.costCap, "provider": o.endpoint.provider,
		"extra_config": o.endpoint.extra != "", "started": time.Now().UTC().Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(data, '\n'), 0o644)
}
