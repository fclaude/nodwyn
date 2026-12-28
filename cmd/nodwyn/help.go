package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// page is one command's help: brief is its line in the overview, and more
// what nodwyn help COMMAND says of its forms. ownFlags marks a command that
// parses flags of its own, which its handler prints for --help.
type page struct {
	name, brief, more string
	ownFlags          bool
}

// pages are the commands in the order the overview lists them, "" starting a
// group. TestEveryCommandHasItsHelp holds them to the commands map: the one
// long usage text went on naming a command that had been removed.
var pages = []page{
	{"", "Work", "", false},
	{"chat", "start a task in this folder, in the terminal; nodwyn alone does the same", `nodwyn [flags]
nodwyn [flags] chat
nodwyn --resume SESSION     go on with a task

It uses the daemon that runs, and starts one if none does. The first time it
asks which model to talk to. The flags go before the command:
`, false},
	{"app", "nodwyn as one program: a window, and a daemon if none runs", `nodwyn app [--browser]

Run in a git repository, the next task starts there.
`, true},
	{"run", "carry a task to its end with no conversation, for scripts", `nodwyn run [flags] "MESSAGE"
nodwyn run [flags] --task FILE
nodwyn run status|stop [--socket PATH] SESSION
nodwyn run resume [--socket PATH] [--yolo] [--unattended] [--sandbox container] SESSION

It needs a running daemon, and has no limits unless given: --budget-wall and
--max-turns are the run's, the others its task's. See docs/runs.md.
`, true},
	{"sessions", "list the stored tasks", `nodwyn sessions [--ids]

--ids prints their session ids alone.
`, false},
	{"replay", "print a task as a transcript", `nodwyn [--show-thinking] replay SESSION
nodwyn replay SESSION --window SEQ   rebuild and check a recorded model request

SESSION is an id or a log's path.
`, false},
	{"memory", "search what this repository's tasks did", `nodwyn [--repo PATH] memory search [--task SESSION] [-n N] WORDS
nodwyn [--repo PATH] memory recall SESSION SEQ [START [COUNT]]

search lists turns; recall prints one event, a turn's first message with what
the turn did.
`, false},
	{"versions", "list a file's kept previous versions", `nodwyn [--repo PATH] versions FILE
`, false},
	{"undo", "put back a file's newest kept version", `nodwyn [--repo PATH] undo FILE
`, false},
	{"schedules", "list the tasks that start by themselves, or pause, resume or run one", `nodwyn schedules
nodwyn schedules pause|resume|run REF
`, true},
	{"", "Models, keys and tools", "", false},
	{"credential", "the keys and accounts in the keychain, never shown", `nodwyn credential [list]
nodwyn credential add --oauth2 PROVIDER --client-id ID [--scopes A,B] [--class CLASS]
nodwyn credential login ID|CLASS
nodwyn credential revoke [--local] ID|CLASS

add authorises an account in the browser: google, microsoft, github, notion, or
custom with --auth-url and --token-url. login authorises it again; revoke ends it
at the provider and deletes it here. nodwyn credential add --help lists the rest.
`, false},
	{"keychain", "create the encrypted keychain, or change its passphrase", `nodwyn keychain init [--no-passphrase]
nodwyn keychain passphrase [--remove]

A keychain without a passphrase is not recommended: anyone who can read the
file can use every key in it.
`, false},
	{"mcp", "list the MCP servers, or download a contained one's image", `nodwyn mcp [list]
nodwyn mcp pull NAME
`, false},
	{"trust", "review, grant or revoke a repository's startup trust", "", true},
	{"hosts", "list or remove the hosts a project's commands may reach", "", true},
	{"", "The daemon and other devices", "", false},
	{"daemon", "serve this computer's tasks until stopped", "", true},
	{"startup", "whether the daemon starts at login", `nodwyn startup [on|off]

On, scheduled tasks run with no window open (a systemd user unit, or a launchd
agent).
`, false},
	{"ui", "the console in a browser, for a running daemon", `nodwyn ui [--read-only]
nodwyn ui --listen ADDR                      also serve other machines, which pair
nodwyn ui --acme NAME --acme-accept-terms    with an https certificate for NAME
`, true},
	{"devices", "invite, list or revoke paired browsers and phones", `nodwyn devices
nodwyn devices invite [--tasks-only]   print an owner invitation, or one for tasks only
nodwyn devices revoke NAME
nodwyn devices authorise NAME          give an existing computer link owner access
`, false},
	{"", "Other", "", false},
	{"eval", "evaluate Scheme files, or -e EXPR", `nodwyn eval FILE...
nodwyn eval -e EXPR
`, false},
	{"repl", "interactive Scheme", "", false},
	{"paths", "where the configuration and data are", "", false},
	{"version", "print the version", "", false},
	{"licenses", "the licences of what the binary carries", "", false},
}

// overview prints the commands, one line each.
func overview(w io.Writer) {
	fmt.Fprint(w, "usage: nodwyn [flags] [command]\n")
	for _, p := range pages {
		if p.name == "" {
			fmt.Fprintf(w, "\n%s\n", p.brief)
			continue
		}
		fmt.Fprintf(w, "  %-11s %s\n", p.name, p.brief)
	}
	fmt.Fprint(w, "\nnodwyn help COMMAND says more, and lists its flags; nodwyn help chat has those\nthat go before a command.\n")
}

// isHelp reports whether an argument asks for help.
func isHelp(arg string) bool { return arg == "-h" || arg == "-help" || arg == "--help" }

// help prints the overview, or one command's page and flags.
func (c *cli) help(args []string) error {
	if len(args) == 0 {
		overview(os.Stdout)
		return nil
	}
	if len(args) > 1 {
		return fmt.Errorf("help takes one command, got %q", strings.Join(args, " "))
	}
	word := commandName(args[0])
	for _, p := range pages {
		if p.name != word || p.name == "" {
			continue
		}
		fmt.Printf("nodwyn %s: %s\n", p.name, p.brief)
		if p.more != "" {
			fmt.Print("\n", p.more)
		}
		if p.name == "chat" {
			c.fs.SetOutput(os.Stdout)
			c.fs.PrintDefaults()
		}
		if !p.ownFlags {
			return nil
		}
		fmt.Println()
		// The handler prints its own flags, on what is standard error at that
		// moment: here they belong to the page, which may be piped to a pager.
		stderr := os.Stderr
		os.Stderr = os.Stdout
		defer func() { os.Stderr = stderr }()
		asked := newCLI([]string{p.name, "--help"})
		asked.paths, _ = defaultPaths()
		if err := commands[p.name](asked); err != nil && !errors.Is(err, flag.ErrHelp) {
			return err
		}
		return nil
	}
	return unknown(args[0])
}

// unknown is the error for a word that is no command: a message given where
// a command goes is told where it does go.
func unknown(name string) error {
	if strings.ContainsAny(name, " \n") {
		return fmt.Errorf("%q is no command: nodwyn run %q starts a task with a message, and nodwyn alone starts one to talk to", name, name)
	}
	return fmt.Errorf("unknown command %q: nodwyn help lists them", name)
}
