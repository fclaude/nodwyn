# Working in a task

A task is a conversation with the model, pinned to a folder. Everything it does is recorded in a log, and the page you're looking at is drawn from that log. That's why you can close the tab, open the same task on your phone, and find it where it was.

## The conversation

Your messages, the model's replies and its tool calls are in the middle column. Routine work is folded into **Activity** rows, one per stretch between replies, which say in a line what happened: "read 2 files, searched once, listed 1 folder". Click one to see each call. When a reply is only thinking and reading, the thinking sits inside that row, and so does what sub-agents and other helpers reply to nodwyn. Thinking is hidden until you choose to show it in Settings › This browser.

![A task with its activity opened](shot:task-activity)

When the model makes a plan, it is pinned at the end of the conversation, under the latest message. Each step is ticked as the model marks it done or skipped, and while it works the step it is on spins. A step folds to its title, and clicking it shows the whole of it.

When the model needs something from you, an approval card appears in the conversation and the task shows **Waiting for you** in its heading. [Approvals](approvals.html) has the details. The reply box under it says to answer first, because a turn that's waiting can't take another message.

While a turn runs, you can write a message and choose **Queue** to send it after the current response and any messages already queued. **Send** or Enter delivers a correction after the current tools finish, before the next model request. If the response ends first, the correction runs next. **Interrupt** stops this response and sends your message immediately. **Stop** stops the response and discards messages still waiting in the queue.

![Send a correction while a response runs, or choose Queue to wait](shot:reply-working)

The heading shows the action that fits the state: **Stop** while the model works, **Resume** once the task is saved. The **⋯** menu holds the rarer ones: **Search** within the task, **Schedule…**, **Close**, **Archive** and **Delete**.

## Leaving it to work by itself

A chat stops at the end of each turn and waits for you. For work that needs no answers, tick **Run unattended** before you send: it's in New task's **Options**, and in the reply box of an idle task. The task then goes on turn after turn until the model says the work is done, or until a turn changes nothing. Nobody is asked anything. A question, such as a command reaching a new host, is answered no, and the conversation says so.

It works from your phone too, once that is signed in with [your passkey](server.html). A phone you only invited doesn't have it.

The task has no time limit of its own, so give it **Limits** first if you want one, and **Stop** ends it whenever you like. When it ends, the task is an ordinary conversation again, and your next message to it asks you as usual.

## The panel on the right

At the top, three numbers stay put: what the task has spent so far (it says *unpriced* when the provider gives no prices), how long the current turn has run, and how full the context window is. A warning line appears when any of them reaches 90% of its limit.

Under them is what the task changed: every file the task changed, whether the model wrote it or a command did. Click a file to see its diff with line numbers. **Undo the last turn** puts the folder back as it was before your last message, and a task in a worktree has **Land** beside it. With the work box off and no worktree, nodwyn has nothing to compare the folder with, so the list shows the writes it allowed and says so. **History** keeps the previous versions of a file, so you can compare an old version with the file as it is now and **Restore** the one you want. nodwyn keeps a version before it writes, unless git already has the file committed and unchanged.

Under it, **Documents** lists the PDFs, Word files, spreadsheets and presentations the task read, wrote or was given. **Open** shows one beside the task: a PDF a page at a time, a spreadsheet as a table, the rest as text. nodwyn draws and reads them itself on the computer the task runs on, with nothing else to install, and your phone gets the picture and not the file.

The rest is folded under **Details**: this turn's budget (tool calls, time, tokens, actions, and spend if you set a limit) and the task's totals, including how much of the prompt the provider served from its cache; where the task works, the tools it was offered and the project notes it kept; and its records, such as the log and the policy, which open in the middle. Once you open it, it stays open as you go from task to task.

## Worktrees and review

A task in a git worktree has a **Review** button next to its conversation. It replaces the conversation with every file the task changed since it branched, committed or not. Unified is the default, and Side-by-side lines the old and new files up. Hover a line and press **+** to comment on it, or comment on a whole file. **Send review** sends all the comments at once, ordered by file and line, and the task answers them in one turn. Only your comment and the line's number are sent, never the line itself. **Close review** brings the conversation back, and doesn't close the task. **Land on main** (or whatever the task branched from) asks the task to commit its work, rebase it onto the newest main and push it there, and it asks you before it pushes, unless Don't ask is on. It waits until your comments are sent.

The work stays on its branch until you land it. Ask the task to "commit and push to main", and once its checks have passed it does that in one step: it commits with the message the model writes, rebases onto the newest base, refuses a change that adds credential-shaped text, and pushes by fast-forward only. It asks you first, like anything that can't be undone. Commits are signed the way your git configuration says, and if signing fails it stops instead of committing unsigned.

Closing a task removes its worktree and branch when nothing would be lost. If there's work on the branch, both stay and resuming picks them up again.

## Limits

A task has no limits until you set some for it. **Limits** in its side panel says **None** until you press **Add a limit**: tool calls, writes and commands, tokens or time for each turn, and spend for the whole task. Reaching one stops the turn, without asking first. The next turn starts afresh, except after a spend limit, which you raise or remove to go on. A change applies from the next turn. Turns also stop on their own when the model repeats the same call four times in a row or keeps hitting errors, and the reason is shown.
