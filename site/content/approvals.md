# Approvals

When a tool call needs permission, the task stops and asks. This page explains what the question means and what each answer allows.

## What asks, and what doesn't

Every command the model runs, a server it leaves running and a terminal it types into run in the task's **work box**: a sandbox of the operating system's that reads your folder and the system, writes your folder, and can't see the rest of your home directory, your keychains or nodwyn's own files. Nothing in the box asks you. On Linux nodwyn makes the box itself; where the system refuses that (Ubuntu 24.04 does, to programs without a profile), it uses bubblewrap, the `bubblewrap` package. Where no box can run, commands refuse and the task says why.

What the box asks about is a host. A command reaches the package registries (Go's, npm, PyPI, crates and the like), and the hosts you list for every project in Settings › General › **Reach**, without asking; the first time it connects anywhere else, the connection waits while you're asked. Choose **Allow for this project**, and the host is on the project's list for its later tasks too (the folder's line on **Workspaces** lists them, each with **Remove**; so does `nodwyn hosts --repo PATH`). A task nobody watches is refused a new host.

Before each turn nodwyn keeps the folder as it is, in git, so a command can delete without asking: **Undo this turn**, under your message, puts the folder back as it was before it, leaving what git ignores alone.

The rest of this page is about what still asks: writes, and, if you turn the box off (`[box] mode = "off"`), commands.

By default a write inside the task's folder goes ahead. The diff is logged and shown in the conversation, and the file's old contents are kept first, so Restore or `nodwyn undo` puts it back. A command runs in the task's work box and asks nothing; a host the project hasn't been allowed asks you.

Some things always ask you, whatever the settings say: a write to a protected path (git's hooks and configuration, and nodwyn's own state under `.nodwyn/`; with the work box off also the rest of `.nodwyn/`, CI configuration, the Makefile and `scripts/`), content that looks like a credential, a request that carries a credential, and an upload. Nothing outside the task's folder gets written at all.

That promise covers the model's file tools, where nodwyn sees the path. In the work box, a command can't write git's hooks or configuration at all; the rest of the task's folder is the task's, its Makefile, `scripts/` and CI configuration included, so `git pull` and merges work there. A changed `.nodwyn/init.scm` isn't loaded until you've reviewed it. With the box off, a shell command is judged as a command: if you approve it, or **Don't ask** does, it can change a protected file without a separate question. `git config core.hooksPath …` and `sed -i … Makefile` are examples. Read a command before approving it.

![Settings, General: what a task may do without asking](shot:settings-general)

Settings › General › Approvals sets **Writing files**: *Without asking* or *Ask me*. Commands have no setting: in the work box they ask nothing, and with the box off each one asks you.

## The approval card

An approval shows up in the conversation, on Home under **Needs you**, and on your phone as a notice if you've allowed notices. The first time something waits, the card offers them: **Tell me when a task needs me**. It says which tool wants to run, why it's asking, and the exact call. For a write it shows the diff.

![An approval waiting on a phone](shot:phone-task)

The buttons are the answers you can give.

**Allow once** lets this one call through. **Deny** refuses it, and the model is told that you didn't confirm, so it can try something else.

A new host is asked as **Connect to api.example.com?**, and its yes lasts longer: **Allow for this project** puts the host on the project's list, so its later tasks reach it without asking. **Deny** refuses it for the rest of the task.

Read the reasons under the heading, and check the call itself before allowing it.

Every answer is logged with who gave it: the terminal, this browser, or a named device.

## Approving ahead of time

There is nothing to approve ahead of time any more. Commands run in the box and aren't asked about, a write in the folder goes ahead (or, with writes set to ask, is answered once), and a keyed request to a new place can save its binding when you allow it. A project's old `.nodwyn/allow.toml` isn't read.

## Don't ask

Settings › General › Approvals › **Don't ask in tasks** can offer a switch under each task's reply box. With it on, that task's ordinary writes and commands go through without a question until you turn it off or the task closes. Protected paths and credential-shaped content still ask when the model writes them directly, and nothing the guard refuses becomes allowed. Commands, though, are what this switch approves, so a command that edits the Makefile or git's configuration goes through too. It's never saved, so a resumed task asks again. The setting is off until you choose to offer it, and it shows a red warning while it's on. Use it only in a task you're watching.

## The judge

A judge is a second model that answers typed questions, yes or no, a score, or a choice among options, and never writes text of its own. It isn't part of the loop and answers none of your questions: it's a tool a project's Scheme or the model asks, for instance to screen an email for instructions before the model reads it. The judge sees redacted content, not the keys in your keychain.

![Settings, Judge](shot:settings-judge)

Settings › Judge sets one up. It's optional.

[Your keys](keys.html) explains the other half of the safety story, the part about credentials.
