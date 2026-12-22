package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/fclaude/nodwyn/internal/binding"
	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/keychain"
	"github.com/fclaude/nodwyn/internal/log"
)

// attemptScript runs one attempt, on this machine or in a container.
//
//go:embed attempt.sh
var attemptScript string

// completeLine is the line a model ends a run with (docs/runs.md). It is
// the run driver's constant, repeated here because a test harness may not
// import the front-end packages (ADR 10, scripts/lint-boundaries.sh).
const completeLine = "NODWYN_RUN_COMPLETE"

// commitPrompt and swePrompt are the tasks as the attempts are given them:
// the prompts the earlier harnesses used (ADR 69).
const commitPrompt = `You are working on one task in this repository.

Rules:
- Make the change the task describes, completely, with the tests and documents the repository's instructions for coding agents (AGENTS.md) ask a change to include.
- Preserve existing behaviour outside the task.
- Do not use the network for research.
- Leave the finished change in the worktree and do not commit it.

Task:
%s

When the change is complete and tested, end your final message with the line ` + completeLine + `.
`

const swePrompt = `You are solving one SWE-bench Verified task.

Rules:
- Fix the root cause.
- Preserve existing behavior outside the issue.
- Use repository evidence and focused tests; do not use the network for research.
- Leave the finished change in the worktree and do not commit it.
- Do not search for or infer the hidden reference patch or hidden test results.

Target:
- instance_id: %s
- repository: %s
- base_commit: %s

Issue:
%s

Solve the issue using concrete repository evidence. Fix the root cause, run focused tests, leave the patch in the worktree, and do not commit. Do not look for hidden reference patches or hidden test results.

When the fix is in place and verified, end your final answer with this exact line:
` + completeLine + `
`

// runInfo is what an attempt's run did, from its state and its session log.
type runInfo struct {
	Status       string   `json:"status"`
	Reason       string   `json:"reason,omitempty"`
	Turns        int      `json:"turns"`
	Resumes      int      `json:"resumes"`
	Seconds      float64  `json:"seconds"`
	Requests     int      `json:"requests"`
	ToolCalls    int      `json:"tool_calls"`
	PromptTokens int      `json:"prompt_tokens"`
	OutputTokens int      `json:"output_tokens"`
	CachedTokens int      `json:"cached_tokens"`
	Cost         *float64 `json:"cost_usd"`
	// Unpriced is how many requests had no known cost: a cost with some is
	// a floor, and with all of them there is none.
	Unpriced    int `json:"unpriced_requests,omitempty"`
	Compactions int `json:"compactions,omitempty"`
	PatchBytes  int `json:"patch_bytes"`
	// FilesChanged is an everyday task's, which has no patch.
	FilesChanged int `json:"files_changed,omitempty"`
}

// homeOf is the attempt's XDG home: nodwyn's configuration, data and state.
func homeOf(dir string) (configHome, dataHome, stateHome string) {
	return filepath.Join(dir, "home", "config"), filepath.Join(dir, "home", "data"), filepath.Join(dir, "home", "state")
}

// writeConfig writes the attempt's config.toml for the endpoint at
// address, and for a keyed endpoint a keychain without a passphrase holding
// the key, bound to that host alone, as the live suite does (ADR 63). The
// whole configuration directory is removed when the attempt ends.
func writeConfig(e endpoint, address, configHome, dataHome string) error {
	paths := config.PathsUnder(filepath.Join(configHome, "nodwyn"), filepath.Join(dataHome, "nodwyn"))
	if err := os.MkdirAll(paths.ConfigDir, 0o700); err != nil {
		return err
	}
	cfg := fmt.Sprintf("[servers.bench]\nprovider = %q\nurl = %q\n", e.provider, address)
	if e.dialect != "" {
		cfg += fmt.Sprintf("dialect = %q\n", e.dialect)
	}
	if e.key != "" {
		cfg += "credential = \"bench-key\"\n"
		store, err := keychain.Create(paths.Keychain, keychain.DefaultKDF, nil)
		if err != nil {
			return err
		}
		if _, err := store.Add("bench-key", []byte(e.key)); err != nil {
			return fmt.Errorf("storing the key: %s", e.scrub(err.Error()))
		}
		for _, method := range []string{http.MethodPost, http.MethodGet} {
			row, err := binding.Exact("bench-key", hostOf(address), method, config.KeyPosition(e.provider))
			if err != nil {
				return err
			}
			if err := binding.AppendExact(context.Background(), paths.Bindings, row); err != nil {
				return err
			}
		}
	}
	cfg += fmt.Sprintf("\n[control]\nserver = \"bench\"\nmodel = %q\n", e.model)
	if e.numCtx != "" {
		cfg += "num_ctx = " + e.numCtx + "\n"
	}
	if e.extra != "" {
		extra, err := os.ReadFile(e.extra)
		if err != nil {
			return err
		}
		cfg += "\n" + string(extra)
	}
	return os.WriteFile(paths.ConfigFile, []byte(cfg), 0o600)
}

// scriptEnv is what attempt.sh reads, apart from where things are.
func scriptEnv(o options, mode string) []string {
	limits := ""
	if o.costCap > 0 {
		limits = "--budget-cost " + strconv.FormatFloat(o.costCap, 'f', -1, 64)
	}
	return []string{
		"NB_WALL=" + strconv.Itoa(int((o.wall+time.Minute-1)/time.Minute)),
		"NB_MAX_TURNS=" + strconv.Itoa(o.maxTurns),
		"NB_RESUMES=" + strconv.Itoa(o.resumes),
		"NB_MODE=" + mode,
		"NB_LIMITS=" + limits,
		"NB_POLL=" + strconv.FormatFloat(o.poll.Seconds(), 'f', -1, 64),
	}
}

// runOnHost runs a commit-bench or everyday attempt on this machine, in the
// staged checkout or folder repo, unattended and with ordinary confirms
// answered yes: the work box (ADR 65) holds what the model's commands do.
// plain says that repo is no git repository, so there is no patch to keep.
func runOnHost(ctx context.Context, o options, bin, repo, dir string, plain bool) error {
	configHome, dataHome, stateHome := homeOf(dir)
	defer os.RemoveAll(configHome)
	if err := writeConfig(o.endpoint, o.endpoint.rawURL, configHome, dataHome); err != nil {
		return err
	}
	// A socket's path is short: its directory is in /tmp.
	sockDir, err := os.MkdirTemp("/tmp", "nwbench-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(sockDir)
	script := filepath.Join(dir, "attempt.sh")
	if err := os.WriteFile(script, []byte(attemptScript), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, o.wall+10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", script)
	cmd.Env = append(attemptEnviron(),
		"XDG_CONFIG_HOME="+configHome, "XDG_DATA_HOME="+dataHome, "XDG_STATE_HOME="+stateHome,
		"NB_NODWYN="+bin, "NB_REPO="+repo, "NB_OUT="+dir, "NB_SOCKET="+filepath.Join(sockDir, "d.sock"),
		"NB_SCHEME="+variantIn(o, dir))
	cmd.Env = append(cmd.Env, scriptEnv(o, "--unattended --yolo")...)
	if plain {
		cmd.Env = append(cmd.Env, "NB_PLAIN=1")
	}
	cmd.WaitDelay = 30 * time.Second
	return logRun(cmd, dir)
}

// attemptEnviron is the harness's environment without NODWYN_BENCH_*: the
// key and the address reach nodwyn through its configuration alone, never
// through an environment its children could read.
func attemptEnviron() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "NODWYN_BENCH_") {
			env = append(env, kv)
		}
	}
	return env
}

// runInContainer runs a SWE-bench attempt in the instance's own evaluation
// image, as the earlier harness did: the image's /testbed is the checkout,
// the container is the disposable machine of sandbox mode (ADR 55), and its
// network is the one the person names, which should reach the endpoint and
// nothing else.
func runInContainer(ctx context.Context, o options, linuxBin string, inst sweInstance, dir string) error {
	network := os.Getenv("NODWYN_BENCH_DOCKER_NETWORK")
	if network == "" {
		return fmt.Errorf("SWE-bench tasks need NODWYN_BENCH_DOCKER_NETWORK: a docker network that reaches the endpoint")
	}
	configHome, dataHome, _ := homeOf(dir)
	defer os.RemoveAll(configHome)
	if err := writeConfig(o.endpoint, o.endpoint.containerURL, configHome, dataHome); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "attempt.sh"), []byte(attemptScript), 0o755); err != nil {
		return err
	}
	scheme := ""
	if o.scheme != "" {
		scheme = "/out/variant.scm"
		variantIn(o, dir)
	}
	// The container is named after the attempt, not the instance: two
	// replicates of one instance, or two arms, may run at once (--jobs), and
	// each removes a container of its own name before it starts.
	sum := sha256.Sum256([]byte(dir))
	name := "nwbench-" + strings.ToLower(strings.NewReplacer("__", "-", ".", "-").Replace(inst.InstanceID)) + "-" + hex.EncodeToString(sum[:4])
	_ = exec.Command("docker", "rm", "-f", name).Run()
	defer func() { _ = exec.Command("docker", "rm", "-f", name).Run() }()
	args := []string{"run", "--rm", "--name", name, "--network", network,
		"--cap-drop", "ALL", "--cap-add", "DAC_OVERRIDE", "--cap-add", "FOWNER", "--cap-add", "CHOWN",
		"--security-opt", "no-new-privileges", "--memory", "12g", "--pids-limit", "4096",
		"-v", filepath.Dir(linuxBin) + ":/b:ro", "-v", filepath.Join(dir, "home") + ":/h", "-v", dir + ":/out",
		"-e", "HOME=/root", "-e", "GIT_CONFIG_GLOBAL=/tmp/gitconfig",
		"-e", "PATH=/opt/miniconda3/envs/testbed/bin:/opt/miniconda3/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"-e", "CONDA_DEFAULT_ENV=testbed", "-e", "CONDA_PREFIX=/opt/miniconda3/envs/testbed",
		"-e", "XDG_CONFIG_HOME=/h/config", "-e", "XDG_DATA_HOME=/h/data", "-e", "XDG_STATE_HOME=/h/state",
		"-e", "NB_NODWYN=/b/nodwyn", "-e", "NB_REPO=/testbed", "-e", "NB_OUT=/out", "-e", "NB_SOCKET=/tmp/nwbench/d.sock",
		"-e", "NB_CONTAINER=1", "-e", "NB_SCHEME=" + scheme}
	for _, kv := range scriptEnv(o, "--sandbox container") {
		args = append(args, "-e", kv)
	}
	args = append(args, "--entrypoint", "bash", sweImage(inst.InstanceID), "/out/attempt.sh")
	ctx, cancel := context.WithTimeout(ctx, o.wall+15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.WaitDelay = 30 * time.Second
	return logRun(cmd, dir)
}

// sweImage is SWE-bench's evaluation image for an instance, as its harness
// names them.
func sweImage(id string) string {
	return "swebench/sweb.eval.x86_64." + strings.ToLower(strings.ReplaceAll(id, "__", "_1776_")) + ":latest"
}

// variantIn copies the variant's Scheme into the attempt's directory, so
// the attempt keeps what it ran with, and returns its path there.
func variantIn(o options, dir string) string {
	if o.scheme == "" {
		return ""
	}
	data, err := os.ReadFile(o.scheme)
	if err != nil {
		return o.scheme
	}
	file := filepath.Join(dir, "variant.scm")
	if os.WriteFile(file, data, 0o644) != nil {
		return o.scheme
	}
	return file
}

// logRun runs cmd with its output in the attempt's attempt.log.
func logRun(cmd *exec.Cmd, dir string) error {
	logFile, err := os.Create(filepath.Join(dir, "attempt.log"))
	if err != nil {
		return err
	}
	defer logFile.Close()
	cmd.Stdout, cmd.Stderr = logFile, logFile
	ownGroup(cmd)
	err = cmd.Run()
	endGroup(cmd)
	if err != nil {
		return fmt.Errorf("the attempt ended with %v (attempt.log, run.err)", err)
	}
	return nil
}

// collect reads what the attempt's run did: its last state, how often it
// was resumed, and from its session logs the requests, tool calls, tokens,
// cost and compactions.
func collect(dir string) runInfo {
	var info runInfo
	if data, err := os.ReadFile(filepath.Join(dir, "status.json")); err == nil {
		var s struct {
			Status, Reason string
			Turns          int
			State          *struct {
				Status, Reason string
				Turns          int
			}
		}
		if json.Unmarshal(data, &s) == nil {
			info.Status, info.Reason, info.Turns = s.Status, s.Reason, s.Turns
			if s.State != nil {
				info.Status, info.Reason, info.Turns = s.State.Status, s.State.Reason, s.State.Turns
			}
		}
	}
	if info.Status == "" {
		info.Status = "none"
		if data, err := os.ReadFile(filepath.Join(dir, "run.err")); err == nil {
			info.Reason = strings.TrimSpace(tail(string(data), 300))
		}
	}
	if data, err := os.ReadFile(filepath.Join(dir, "resumes.txt")); err == nil {
		info.Resumes, _ = strconv.Atoi(strings.TrimSpace(string(data)))
	}
	if st, err := os.Stat(filepath.Join(dir, "patch.diff")); err == nil {
		info.PatchBytes = int(st.Size())
	}
	_, dataHome, _ := homeOf(dir)
	logs, _ := filepath.Glob(filepath.Join(dataHome, "nodwyn", "sessions", "*.jsonl"))
	var cost float64
	for _, file := range logs {
		evs, err := log.ReadFile(file)
		if err != nil {
			continue
		}
		for _, ev := range evs {
			switch ev.Kind {
			case log.KindLLMResp:
				var r log.LLMResp
				if ev.Decode(&r) != nil {
					continue
				}
				info.Requests++
				info.PromptTokens += r.Usage.PromptTokens
				info.OutputTokens += r.Usage.OutputTokens
				if r.Usage.CachedTokens != nil {
					info.CachedTokens += *r.Usage.CachedTokens
				}
				if r.Usage.Cost != nil {
					cost += *r.Usage.Cost
				} else {
					info.Unpriced++
				}
			case log.KindToolCall:
				info.ToolCalls++
			case log.KindContextCompact:
				var c log.ContextCompact
				if ev.Decode(&c) == nil && c.Compacted {
					info.Compactions++
				}
			}
		}
	}
	if info.Requests > info.Unpriced {
		info.Cost = &cost
	}
	return info
}
