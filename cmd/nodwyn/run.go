package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fclaude/nodwyn/internal/budget"
	"github.com/fclaude/nodwyn/internal/frontend/rpc"
)

// runMessage is what a new run is asked to do: the one argument, or the file
// --task names.
func runMessage(args []string, task string) (string, error) {
	const most = 64 << 10
	switch {
	case len(args) > 0 && task != "":
		return "", errors.New("run takes a message or --task FILE, not both")
	case len(args) > 1 && strings.HasPrefix(args[1], "-"):
		return "", fmt.Errorf("run: put %s before the message", args[1])
	case len(args) > 1:
		return "", errors.New("run takes one message: put it in quotes")
	case len(args) == 1:
		if strings.TrimSpace(args[0]) == "" {
			return "", errors.New("run: the message is empty")
		}
		if len(args[0]) > most {
			return "", errors.New("run message exceeds 64 KiB")
		}
		return args[0], nil
	case task == "":
		return "", errors.New(`run requires a message (nodwyn run "MESSAGE") or --task FILE`)
	}
	file, err := os.Open(task)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, most+1))
	if err != nil {
		return "", err
	}
	if len(data) > most {
		return "", errors.New("run task exceeds 64 KiB")
	}
	return string(data), nil
}

// hintArg keeps a path or session ID one literal argument when pasted into a shell.
func hintArg(arg string) string {
	if arg != "" && strings.IndexFunc(arg, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-:", r))
	}) < 0 {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
}

func runTask(args []string) error {
	// "nodwyn run --task ..." and "nodwyn run start --task ..." both start a run.
	command := "start"
	if len(args) > 0 && (args[0] == "start" || args[0] == "status" || args[0] == "stop" || args[0] == "resume") {
		command = args[0]
		args = args[1:]
	}
	flags := flag.NewFlagSet("nodwyn run "+command, flag.ContinueOnError)
	socket := flags.String("socket", "", "daemon socket")
	repo := flags.String("repo", ".", "repository directory")
	task := flags.String("task", "", "UTF-8 task file (at most 64 KiB), in place of a message")
	wall := flags.String("budget-wall", "", "the whole run's deadline, e.g. 2h (none unless given)")
	turns := flags.Int("max-turns", 0, "the most turns the run may take (none unless given)")
	limits := addLimitFlags(flags, "turn-wall")
	yolo := flags.Bool("yolo", false, "answer this run's ordinary confirms with yes; denials and security confirms are unaffected")
	unattended := flags.Bool("unattended", false, "nobody answers this run: confirms are declined (or, with --yolo, ordinary ones answered yes), and the run goes on from a turn only when it changed the files")
	sandbox := flags.String("sandbox", "", `"container" declares this machine the run's disposable sandbox (ADR 55): its tools may read and write any path but nodwyn's own directories and credential files, what its commands start in the background keeps running, and it implies --yolo and --unattended. Only for a machine that is thrown away after the run`)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *sandbox != "" {
		if *sandbox != "container" {
			return errors.New(`--sandbox takes "container": the machine nodwyn runs on is a disposable container`)
		}
		*yolo, *unattended = true, true
	}
	var params any
	if command == "start" {
		message, err := runMessage(flags.Args(), *task)
		if err != nil {
			return err
		}
		// A run's own limits are optional, as a task's are (ADR 49, amended
		// 2026-10-27).
		if *turns < 0 {
			return errors.New("--max-turns is a number of turns, or 0 for none")
		}
		if *wall != "" {
			if duration, err := time.ParseDuration(*wall); err != nil || duration <= 0 {
				return errors.New("--budget-wall is a positive duration, such as 2h")
			}
		}
		taskLimits, err := limits.over(budget.Task{})
		if err != nil {
			return err
		}
		root, err := filepath.Abs(*repo)
		if err != nil {
			return err
		}
		params = map[string]any{"repo": root, "task": message, "auto_approve": *yolo, "unattended": *unattended}
		if *wall != "" {
			params.(map[string]any)["wall"] = *wall
		}
		if *turns > 0 {
			params.(map[string]any)["max_turns"] = *turns
		}
		if taskLimits != (budget.Task{}) {
			params.(map[string]any)["limits"] = taskLimits
		}
		if *sandbox != "" {
			params.(map[string]any)["sandbox"] = *sandbox
			fmt.Fprintln(os.Stderr, "sandbox: this machine is the run's disposable sandbox; its tools may change any file but nodwyn's own and credential files, and what it starts in the background keeps running")
		}
		if *yolo {
			fmt.Fprintf(os.Stderr, "yolo: this run's ordinary confirms are answered yes in %s; denials and security confirms still stop it\n", root)
		}
		if *unattended {
			fmt.Fprintln(os.Stderr, "unattended: nobody answers this run; it stops after a turn that changes nothing")
		}
	} else {
		// The flag set stops at the ID, so a flag after it is an argument:
		// say where it goes rather than that the ID is missing.
		if flags.NArg() > 1 && strings.HasPrefix(flags.Arg(1), "-") {
			return fmt.Errorf("run %s: put %s before the session ID", command, flags.Arg(1))
		}
		if flags.NArg() != 1 {
			return errors.New("run " + command + " requires a session ID")
		}
		var invalid bool
		flags.Visit(func(f *flag.Flag) {
			resumeFlag := command == "resume" && (f.Name == "yolo" || f.Name == "unattended" || f.Name == "sandbox")
			if f.Name != "socket" && !resumeFlag {
				invalid = true
			}
		})
		if invalid {
			return errors.New("run status/stop accepts only --socket and a session ID, and resume also --yolo, --unattended and --sandbox; limits never reset")
		}
		if command == "resume" {
			// How the run goes on is said again at every resume.
			params = map[string]any{"id": flags.Arg(0), "auto_approve": *yolo, "unattended": *unattended}
			if *sandbox != "" {
				params.(map[string]any)["sandbox"] = *sandbox
			}
		} else {
			params = map[string]string{"id": flags.Arg(0)}
		}
	}
	if *socket == "" {
		path, err := rpc.DefaultSocket()
		if err != nil {
			return err
		}
		*socket = path
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := rpc.Dial(ctx, *socket)
	if err != nil {
		return fmt.Errorf("run requires a running nodwyn daemon (nodwyn daemon serves one here, nodwyn startup on keeps one running): %w", err)
	}
	defer client.Close()
	method := command
	if method == "status" {
		method = "info"
	}
	var result json.RawMessage
	if err := client.Call(ctx, "run."+method, params, &result); err != nil {
		return err
	}
	var submitted struct {
		ID string `json:"id"`
	}
	if (command == "start" || command == "resume") && *unattended {
		if err := json.Unmarshal(result, &submitted); err != nil {
			return fmt.Errorf("run %s returned an invalid result: %w", command, err)
		}
		if submitted.ID == "" {
			return errors.New("run " + command + " returned no session ID")
		}
	}
	fmt.Println(string(result))
	if (command == "start" || command == "resume") && *unattended {
		fmt.Fprintf(os.Stderr, "Run submitted. Follow it with nodwyn run status --socket %s %s or nodwyn ui --socket %s to watch it. Disconnecting does not stop the run.\n", hintArg(*socket), hintArg(submitted.ID), hintArg(*socket))
	} else if command == "start" || command == "resume" {
		fmt.Fprintln(os.Stderr, "Run submitted. Attach with nodwyn ui --socket", hintArg(*socket), "to answer checkpoints. Disconnecting does not stop the run.")
	}
	return nil
}
