# ADR 0023: Untrusted MCP servers — isolation, pinning, fail-closed

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-22
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0023-untrusted-mcp-servers.md`

nodwyn must be safe with an MCP server its owner can neither write nor review,
updated by someone else and possibly hostile. Such a server can do harm in four
places, and two of them come before any tool is called: its process, its tool list,
the arguments it is sent, and the results it returns.

## Rule

1. **No third-party server runs with the person's privileges.** `transport =
   "host-process"` is refused, and no setting lifts that. A server is one of three:

   | | Remote | Contained (W3b) | Boxed |
   |---|---|---|---|
   | Runs | Elsewhere, over https (http only on this computer) | A podman or docker image named by digest | A program of this computer, in a sandbox of its own |
   | Reads | What it is sent | The workspace folders listed | Those, the system and the toolchains |
   | Reaches | | The hosts listed, through nodwyn's proxy | The same |
   | Its key | On each request | One environment variable, at start | The same |

   - A local server gets nothing of nodwyn's environment but what it needs to run.
     With no host listed it has no network. The workspace root and `.nodwyn/` are
     never mounted. A task records its attempts to connect, by host and port.
   - It talks to nodwyn over standard input and output, so that conversation opens no
     port another program could reach.
   - A session never downloads an image. The person pulls it.
   - **A server's box is not the task's box.** They share the listed folders and no
     other directory, cache, host list or loopback port. A server's box hides the whole
     workspace first and then shows those folders, wherever the workspace is.
   - Where no box or container can run, the server is unavailable. Turning off the
     task's box does not unbox a server.

2. **The tool list is pinned.** Approving a server records a hash of every tool's name,
   title, description, input schema and annotations. If it differs later, none of the
   server's tools is offered and the task says why. Approval reads the list again and
   refuses if it changed since the review. A new address, image, program or argument
   drops the approval.

3. **What is not declared is assumed to be the worst.** A tool runs without asking only
   if the person declared that it reads. One that changes things, or says nothing, asks
   at every call, and "Don't ask" does not answer it. A run nobody answers is offered
   the tools declared as reads and none that asks, since nobody is there to answer
   ([ADR 32](0032-working-habits.md)).

4. **Arguments go out, and results come in as data.** Every string in the arguments is
   scanned. A key is refused unless its class is bound for the server's host, or, for a
   local server, for *every* host on its list. With no network, every key is refused.
   Content from outside may go to a server, since approving it named its destination.
   Results are redacted and marked `external:mcp`, and can grant nothing.

5. **The question is whether this third party should see this.** It names the server,
   where it is or what it can reach, and what is sent.

**A server's own key** is checked against the bindings on each request to a remote
server. For a local one it must be bound for every listed host before the server
starts and again before each call. A session and the review in Connections use the same
check, so a server that passes review is not refused by the next task for its key.

**In a folder labelled `local`**, a remote server, or a local one with hosts, is not
even contacted, since connecting tells it that a task began
([ADR 71](0071-a-folder-and-its-models-carry-a-label.md)).

`mcp.toml` is in the config directory, out of reach of a model and of a repository.

## Why

- `npx -y @someone/server` runs a stranger's code at the start of a session. Declaring
  what nodwyn will *ask* of a server does not constrain what it does by itself.
- A server can describe a tool anew after it was approved. The hash makes approval mean
  these tools with these words, not a name.
- A container cannot un-send an argument, and a local server can pass one on to any host
  on its list. So a key must be allowed at all of them.
- Containers need podman or docker, and on macOS a virtual machine. The box needs
  nothing installed on macOS, so people without a runtime can have local servers.
- The box once treated a workspace outside the usual places (`/data/project`) as part of
  the system, and a server could read all of it and send it to its own hosts. A list of
  names to hide cannot know where people keep files, so every top-level directory that
  is not the system's is hidden.
- What a killed nodwyn left, a work box that is a container included, is removed before
  the next contained server or container box starts. Docker has about thirty networks to
  give, and after a few crashes no networked server could start. Only what belongs to a
  dead process is removed.

## Tried and dropped

- Stopping the whole session when a tool list changed: the rest of the task still works.
- Talking to a container over a loopback port: another program could reach it, and it
  does not work without a network.
- A setting that allows a host process: planned as `policy.allow_host_mcp`, never built.

## Known limits

- A container is not a virtual machine: a kernel escape is out of scope.
- Descriptions still reach the model. Pinning makes them stable, not true.
- Content of one approved server may go to another as arguments.
- `--yolo` answers a tool's question yes, since it is an ordinary one.
- **On macOS a command in the task's box can read a boxed server's key**, since any
  program can read the environment another of the same account started with, and the
  sandbox does not stop it. On Linux it cannot.
- A project kept inside a system directory (`/opt/other`) is readable to a boxed server.
- The proxy trusts the DNS of listed names, but refuses one that leads to this computer.
- An OAuth token in a variable cannot be refreshed while the server runs.
- A server that dies during a task is not restarted.
- After nodwyn is killed on macOS, a boxed server that ignores the end of its input keeps
  running.
- Contained servers were run on Linux with podman and docker, and not on macOS.

## When it changed

- 2026-09-30: W3a, remote servers.
- 2026-10-01: W3b, contained servers and the egress proxy.
- 2026-12-19: boxed servers.
- 2026-12-20: a boxed server reads only its listed folders wherever the workspace is.
- 2026-12-28: a run nobody answers is offered the tools declared as reads. It had been
  offered no MCP tool, so a server approved for a folder could not be used there.
