# ADR 0071: A folder and its models carry a label, and a request between two that do not match is not sent

- Status: accepted; implemented 2026-12-21
- Date: 2026-12-21
- Amends: ADR 27 (which models a task's model may hand work to), ADR 47 (a
  task in a labelled folder has no judge), ADR 65 (the box cannot be turned off
  in a folder labelled `local`)

## Context

nodwyn is used to delegate work a person will not send to a provider: letters,
contracts, a client's code. A task could already be kept at home, by choosing a
model at home, ticking no helper, choosing no judge, and answering no to each
question about a host. Each of those is a choice made again for every task, and
one forgotten sends the folder's contents out.

A switch, "this folder is local only", was proposed first. The person wanted
helpers on other models as well, so that a task's model hands work to a stronger
or a faster one, and in a switch's world that is a second list to keep. Models
already carry labels (ADR 27, amended 2026-10-09), the person's own words for
what a model is for. The same word on a folder says which of them may see it.

## Decision

### 1. The rule

A folder has at most one `label`, in `workspaces.toml`. **Every model asked by a
task that can read the folder must carry it; a request to any other is refused
by the host just before it is sent.** The check is in Go, at the one place every
model request goes through (`loop.allowed`), with the address already resolved,
so it holds for the task's model, a helper, a wrap-up, and any strategy in
Scheme. The rule runs from the folder to the model only: a labelled model may be
asked anywhere.

A model's labels are those `config.toml` gives the same model at the same
address (`Config.LabelsAt`). A name alone is not enough: Settings may give an
entry's name to another model while an open task still sends to the old address.

### 2. Labels follow the files, and only grow

A task's labels are its folder's, its mounts', and those of labelled folders
inside or around any of them, since it can read them all. A model must carry
every one. They are recorded (`session.labels`), kept across a resume, and never
taken off a task: what it read under a label is in its conversation. A label
given to a folder reaches the tasks open in it before the save is answered; one
written by hand, at the next turn.

### 3. Nothing to choose for each task

- The default model gives way to the first configured model that carries the
  labels and can be asked. The default is nobody's word on this folder. A model
  the person named is not replaced: it is refused.
- A resumed task whose model does not match opens to be read, and asks nothing
  until a model is chosen. A conversation is never handed to another model
  unasked.
- `delegate` is offered with every other model that carries the labels. Ticking
  a helper was the consent that a task's content may reach that provider; the
  label is that consent, given once. In a folder without a label the ticks stay.
  `delegate` is in the lean tool list too, so an unattended run can hand work on.
- There is no judge: a judge is a server, and carries no label.

### 4. `local` also closes the network

One word has a meaning of its own. In a folder labelled `local`, whatever is not
a request to a model with the label stays on this computer: commands run in the
work box though the box is off, with no network; the browser reaches only the
task's own pages; a keyed request, an upload and a remote MCP server are refused;
`git-land` neither fetches nor pushes; `--sandbox` is refused, as nothing of
nodwyn's then stands between a command and the network. Nobody is asked, since a
question answered in a hurry is how such a rule fails.

Package registries are closed too. A package name is a message, and a boxed
command that may reach a registry can put a file into one.

Where the box cannot run, a command in such a folder is refused rather than run
outside it.

### 5. Who writes a label

Only the person: `workspaces.toml` and `config.toml` are in the config directory,
which the guard keeps from the model, and no file in a folder is read for a
label. A device paired by invitation, which only answers tasks, cannot change
either.

## What it does not do

- It believes the label. Nothing in an address says whose machine answers: a
  gateway at home may pass a request on. The console therefore ticks no model
  for the person.
- It covers nodwyn's own requests, not a folder synced by another program.
- A copy in an unlabelled folder, or in the system's temporary directory, does
  not carry the label, nor does a worktree the person made elsewhere.
- Forgetting a folder drops its label; the console says so as it asks.

## Considered

- **A switch.** Simpler to say, but it cannot tell "my own machines" from "the
  provider my client allows", and helpers would need a list of their own.
- **Working out what is local from the address.** Wrong for a gateway, and wrong
  silently.
- **Several labels on a folder.** Nothing asks for it yet, and mounts already
  add labels together.
- **Checking in the loop's Scheme.** The loop is the user's to replace; a rule
  that must hold is the host's.
