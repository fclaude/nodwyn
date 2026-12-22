# Terminals and other computers

The console isn't the only way in. Two terminal clients speak to the same daemon, and a task doesn't care which of them, or how many, are looking at it.

| Client | Command | What it's for |
|---|---|---|
| Line mode | `nodwyn` or `nodwyn chat` | Plain text in and out, for ssh sessions, scripts and small terminals. |
| Runs | `nodwyn run` | A task carried to its end with no conversation. |

Both attach to the daemon on the default socket. If none answers, line mode starts one inside its own process and says so, and quitting then ends its tasks, as closing `nodwyn app` does. On a server with the daemon running as a service, they just attach.

## From your laptop to the server

The clients talk to the daemon over a Unix socket, so a terminal that's on the server's own account is a terminal on the daemon. From your laptop, that means an ssh session:

```sh
ssh -t server 'nodwyn --repo ~/src/project'
```

The quotes let the server expand `~` to your home directory there. This assumes its daemon is already running, as in [the server setup](server.html#start-both-at-boot). The better way from a laptop is usually the console: link the laptop to the server with [Hosts](server.html#one-window-for-several-computers), and the server's tasks show in the laptop's window.

A task can be open in several clients at once, because the daemon holds it: line mode in one terminal and the console on your phone, say. A message or an answer from either shows up in both, and a turn that one client starts is live in the other. Quitting line mode closes a task it opened and leaves open one that another client had open.

## Line mode and scripts

`nodwyn` with no command is a plain chat in the current repository, and `nodwyn --repo ~/src/x` pins it somewhere else. Everything comes out as text, so it works in a pipe. `--no-confirm` makes every approval a no, which is what you want in a script that nobody watches.

```sh
nodwyn sessions                  # id, last activity, state, repo, first ask
nodwyn replay SESSION_ID         # a task's log as a transcript
nodwyn --resume SESSION_ID       # carry on in its folder
```

`nodwyn run` carries a task through without a conversation, for scripts and benchmarks:

```sh
nodwyn run --task task.txt --repo . --budget-wall 2h --max-turns 20
nodwyn run status SESSION
nodwyn run stop SESSION
nodwyn run resume SESSION
```

The example sets a two-hour deadline and a maximum of 20 turns. Those limits are optional; without them, a run has neither. You can attach the console to answer its prompts. For a run nobody watches, `--unattended` declines confirms unless `--yolo` approves ordinary ones. The window and your phone can start one too, with [Run unattended](tasks.html). [Runs](../reference/runs.html) covers completion and recovery.

## Terminals that aren't on the server

The terminal clients talk to a Unix socket, so they reach the daemon on the computer they run on. For a task on the server from a window on your laptop, link the two with [Hosts](server.html#one-window-for-several-computers). The laptop's console then shows and answers the server's tasks. Line mode on the laptop shows the laptop's tasks only.
