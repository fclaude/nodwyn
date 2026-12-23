package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/fclaude/nodwyn/internal/frontend/rpc"
	"github.com/fclaude/nodwyn/internal/frontend/schedules"
)

// schedules lists the tasks that start by themselves, and pauses, resumes
// or runs one now:
//
//	nodwyn schedules [list]
//	nodwyn schedules pause|resume|run REF
//
// REF is the reference in brackets in the list, or the end of it. It lists
// what the console's Schedules page lists. A schedule is made in the console
// (ADR 53).
func (c *cli) schedules() error {
	if err := c.rejectGlobals("schedules: put --%s after schedules"); err != nil {
		return err
	}
	return schedulesCommand(c.rest(), func(ctx context.Context, client *rpc.Client, args []string) error {
		listing, err := schedules.Read(ctx, client)
		if err != nil {
			return err
		}
		switch {
		case len(args) == 0 || (len(args) == 1 && args[0] == "list"):
			fmt.Print(listing)
			return nil
		case len(args) == 2 && (args[0] == "pause" || args[0] == "resume" || args[0] == "run"):
			msg, err := listing.Act(ctx, client, args[1], args[0])
			if err != nil {
				return err
			}
			fmt.Println(msg)
			return nil
		}
		return fmt.Errorf("schedules: use nodwyn schedules, or nodwyn schedules pause|resume|run REF")
	})
}

// schedulesCommand connects to the running daemon (--socket PATH, else the
// default) and runs do with the arguments left after the flag.
func schedulesCommand(args []string, do func(context.Context, *rpc.Client, []string) error) error {
	flags := flag.NewFlagSet("schedules", flag.ContinueOnError)
	socket := flags.String("socket", "", "the daemon's Unix socket")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *socket == "" {
		path, err := rpc.DefaultSocket()
		if err != nil {
			return err
		}
		*socket = path
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client, err := rpc.Dial(ctx, *socket)
	if err != nil {
		fmt.Fprintln(os.Stderr, "schedules needs a running nodwyn daemon: nodwyn app, nodwyn chat or nodwyn daemon starts one")
		return err
	}
	defer client.Close()
	return do(ctx, client, flags.Args())
}
