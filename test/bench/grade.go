package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// grade is how an attempt was graded.
type grade struct {
	// Resolved is nil when the attempt could not be graded (an evaluation
	// that failed), which is not the same as unresolved.
	Resolved *bool `json:"resolved"`
	// How says what decided it: "tests", "empty patch", "patch does not
	// apply", "build failed", an everyday task's "checks" or "nothing
	// changed", or "error: ...".
	How string `json:"grade"`
	// FailToPass is "passed/all" of the tests the change must make pass.
	FailToPass  string   `json:"f2p,omitempty"`
	Failed      []string `json:"f2p_failed,omitempty"`
	Regressions []string `json:"regressions,omitempty"`
	// Checks is "passed/all" of an everyday task's checks, and ChecksFailed
	// what the others found wrong.
	Checks       string   `json:"checks,omitempty"`
	ChecksFailed []string `json:"checks_failed,omitempty"`
}

func graded(resolved bool, how string) grade { return grade{Resolved: &resolved, How: how} }

// gradeCommit grades a commit-bench patch: the parent checked out afresh,
// the patch applied, the hidden files written over it as the commit has
// them, and the packages' tests run. It is resolved when every fail-to-pass
// test passes and no pass-to-pass test fails; a test that fails is run once
// more alone before it counts, as the earlier grader did, since some of
// this repository's tests are timing-dependent.
//
// The tests run on this machine, outside any box: they are the model's
// code, as a person's review of the patch would run them.
func gradeCommit(ctx context.Context, src string, ct commitTask, patch, work string) grade {
	data, err := os.ReadFile(patch)
	if err != nil {
		return grade{How: "error: " + err.Error()}
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return graded(false, "empty patch")
	}
	defer os.RemoveAll(work)
	if err := checkout(ctx, src, ct.Parent, work); err != nil {
		return grade{How: "error: " + err.Error()}
	}
	if _, err := git(ctx, work, "init", "-q"); err != nil {
		return grade{How: "error: " + err.Error()}
	}
	apply := exec.CommandContext(ctx, "git", "-C", work, "apply", "--binary", "--whitespace=nowarn", patch)
	if out, err := apply.CombinedOutput(); err != nil {
		g := graded(false, "patch does not apply")
		g.Failed = []string{strings.TrimSpace(tail(string(out), 300))}
		return g
	}
	if err := writeHidden(ctx, src, ct.Commit, ct.Hidden, work); err != nil {
		return grade{How: "error: " + err.Error()}
	}
	results, out, err := goTest(ctx, work, ct.Packages, "")
	if len(results) == 0 && err != nil {
		g := graded(false, "build failed")
		g.Failed = []string{strings.TrimSpace(tail(out, 600))}
		return g
	}
	var failed, regressed []string
	for _, name := range ct.FailToPass {
		if results[name] != "pass" {
			failed = append(failed, name)
		}
	}
	for _, name := range ct.PassToPass {
		if results[name] == "fail" {
			regressed = append(regressed, name)
		}
	}
	again := func(names []string, keep func(string) bool) []string {
		var still []string
		for _, name := range names {
			pkg, test := name[:strings.LastIndex(name, "/")], name[strings.LastIndex(name, "/")+1:]
			alone, _, _ := goTest(ctx, work, []string{packageDir(pkg, ct.Packages)}, "^"+regexp.QuoteMeta(test)+"$")
			if keep(alone[name]) {
				still = append(still, name)
			}
		}
		return still
	}
	failed = again(failed, func(action string) bool { return action != "pass" })
	regressed = again(regressed, func(action string) bool { return action == "fail" })
	g := graded(len(failed) == 0 && len(regressed) == 0, "tests")
	g.FailToPass = fmt.Sprintf("%d/%d", len(ct.FailToPass)-len(failed), len(ct.FailToPass))
	g.Failed, g.Regressions = shortNames(failed), shortNames(regressed)
	return g
}

// packageDir is the ./dir of packages that an import path ends in.
func packageDir(importPath string, packages []string) string {
	for _, p := range packages {
		if strings.HasSuffix(importPath, strings.TrimPrefix(p, ".")) {
			return p
		}
	}
	return packages[0]
}

func shortNames(names []string) []string {
	var out []string
	for _, n := range names {
		out = append(out, n[strings.LastIndex(n, "/")+1:])
	}
	return out
}

// gradeSWE grades a SWE-bench patch with SWE-bench's own evaluation, in
// the attempt's directory, which keeps its logs and report. The evaluation
// reads the dataset from its public source itself.
func gradeSWE(ctx context.Context, inst sweInstance, label string, patch, dir, runID string) grade {
	data, err := os.ReadFile(patch)
	if err != nil {
		return grade{How: "error: " + err.Error()}
	}
	model := dropFiles(string(data), patchFiles(inst.TestPatch))
	if strings.TrimSpace(model) == "" {
		return graded(false, "empty patch")
	}
	pred, err := json.Marshal(map[string]string{"instance_id": inst.InstanceID, "model_name_or_path": label, "model_patch": model})
	if err != nil {
		return grade{How: "error: " + err.Error()}
	}
	preds := filepath.Join(dir, "predictions.jsonl")
	if err := os.WriteFile(preds, append(pred, '\n'), 0o644); err != nil {
		return grade{How: "error: " + err.Error()}
	}
	cmd := exec.CommandContext(ctx, python(), "-m", "swebench.harness.run_evaluation",
		"--dataset_name", sweDataset, "--split", "test", "--predictions_path", preds,
		"--instance_ids", inst.InstanceID, "--max_workers", "1", "--run_id", runID,
		"--cache_level", "instance", "--namespace", "swebench")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if werr := os.WriteFile(filepath.Join(dir, "evaluation.log"), out, 0o644); werr != nil && err == nil {
		err = werr
	}
	report := filepath.Join(dir, "logs", "run_evaluation", runID, label, inst.InstanceID, "report.json")
	return readSWEReport(report, inst.InstanceID, err)
}

// readSWEReport reads SWE-bench's report.json for one instance. No report
// after an evaluation that ran is an attempt that could not be graded.
func readSWEReport(file, id string, runErr error) grade {
	data, err := os.ReadFile(file)
	if err != nil {
		how := "error: no report from the evaluation"
		if runErr != nil {
			how += " (" + runErr.Error() + ", evaluation.log)"
		}
		return grade{How: how}
	}
	var report map[string]struct {
		Resolved      bool `json:"resolved"`
		PatchApplied  bool `json:"patch_successfully_applied"`
		TestsStatuses struct {
			FailToPass struct {
				Success, Failure []string
			} `json:"FAIL_TO_PASS"`
			PassToPass struct {
				Failure []string
			} `json:"PASS_TO_PASS"`
		} `json:"tests_status"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return grade{How: "error: " + err.Error()}
	}
	r, ok := report[id]
	if !ok {
		return grade{How: "error: the report does not name " + id}
	}
	if !r.PatchApplied {
		return graded(false, "patch does not apply")
	}
	g := graded(r.Resolved, "tests")
	f2p := r.TestsStatuses.FailToPass
	g.FailToPass = fmt.Sprintf("%d/%d", len(f2p.Success), len(f2p.Success)+len(f2p.Failure))
	g.Failed, g.Regressions = f2p.Failure, r.TestsStatuses.PassToPass.Failure
	return g
}

// patchFiles are the paths a unified diff changes, as its "diff --git"
// lines name them.
func patchFiles(patch string) []string {
	var files []string
	for _, section := range diffSections(patch) {
		if f := sectionFile(section); f != "" {
			files = append(files, f)
		}
	}
	return files
}

// dropFiles takes the sections of a diff that change any of files out of
// it. The evaluation applies the instance's test patch after the model's,
// and a model's file at a path the test patch writes makes that apply fail
// (django-16877 in ADR 32's amendment of 2026-10-16): the hidden tests stand
// in for whatever the model left there, as commit-bench's overlay does.
func dropFiles(patch string, files []string) string {
	var kept strings.Builder
	for _, section := range diffSections(patch) {
		if f := sectionFile(section); f != "" && slices.Contains(files, f) {
			continue
		}
		kept.WriteString(section)
	}
	return kept.String()
}

// diffSections splits a diff before each "diff --git" line; anything
// before the first is a section of its own.
func diffSections(patch string) []string {
	var sections []string
	start := 0
	for i := 0; i < len(patch); {
		end := strings.IndexByte(patch[i:], '\n')
		next := len(patch)
		if end >= 0 {
			next = i + end + 1
		}
		if i > start && strings.HasPrefix(patch[i:], "diff --git ") {
			sections = append(sections, patch[start:i])
			start = i
		}
		i = next
	}
	if start < len(patch) {
		sections = append(sections, patch[start:])
	}
	return sections
}

// sectionFile is the path a "diff --git a/X b/X" section changes (its b
// side, or its a side when the file is deleted).
func sectionFile(section string) string {
	line, _, _ := strings.Cut(section, "\n")
	if !strings.HasPrefix(line, "diff --git a/") {
		return ""
	}
	rest := strings.TrimPrefix(line, "diff --git a/")
	if i := strings.LastIndex(rest, " b/"); i >= 0 {
		return rest[i+3:]
	}
	return ""
}
