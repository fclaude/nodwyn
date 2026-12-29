// The transcript's runs of commands, drawn from events written here rather
// than from a scripted model: the order of reads and commands, a run's
// header while a command runs, waits for an answer and fails, and a clock
// that stops when its transcript leaves the page, the context gauge
// following a conversation moved to another model, and the task side's
// tabs keeping their choice through an event's redraw. The console's own
// module is imported from the demo's console, so this is the code people
// run. The waits of 1.3 s in the page are what is tested: the run's
// one-second clock.
const { start, line, launch, watch, check } = require("../lib");

check(async () => {
  const demo = start(process.env.DEMO, ["-pace=0"]);
  const [url] = await line(demo, /URL (\S+)/);
  const base = url.split("/#")[0];
  const browser = await launch();
  const page = watch(await browser.newPage({ viewport: { width: 1280, height: 900 } }));
  // Any file of the console puts the page on its origin, where the module
  // and the ones it imports load as they do in the console.
  await page.goto(`${base}/transcript.js`);
  const results = await page.evaluate(async () => {
    const { Transcript, contextGauge } = await import("/transcript.js");
    // The console's own stylesheet, so the rows below are measured as the
    // console lays them out; this page otherwise holds no styles.
    await new Promise((ok) => {
      const css = document.createElement("link");
      css.rel = "stylesheet";
      css.href = "/style.css";
      css.onload = ok;
      document.head.append(css);
    });
    const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
    const fresh = () => {
      const root = document.createElement("div");
      document.body.replaceChildren(root);
      return { root, t: new Transcript(root) };
    };
    // details opens or closes the side panel's Details as a person does, and
    // draws the panel again when it was so already.
    const details = (task, open) => {
      const fold = task.el.side.querySelector(".aside-details");
      if (fold.open === open) task.aside();
      else fold.querySelector("summary").click();
    };
    let n = 0;
    const call = (t, name, args) => { const id = `c${++n}`; t.render({ kind: "tool.call", payload: { id, name, args } }); return id; };
    const done = (t, id, name, value, ms, ok = true) => t.render({ kind: "tool.result", payload: ok ? { id, name, ok, value, ms } : { id, name, ok, error: value, ms } });
    const read = (t, path) => done(t, call(t, "fs-read", { path }), "fs-read", "text", 3);
    const run = (t, cmd, status, ms) => done(t, call(t, "shell-exec", { cmd, args: [] }), "shell-exec", JSON.stringify({ status, stdout: "", stderr: "" }), ms);
    const header = (root) => { const g = [...root.querySelectorAll(".activity.commands")].pop(); return g ? `${g.querySelector(".label").textContent} | ${g.querySelector(".what").textContent}` : null; };
    const out = {};

    {
      const { root, t } = fresh();
      const summary = () => root.querySelector(".activity-fold > summary").textContent;
      const id = call(t, "validate", {});
      t.render({ kind: "guard.decision", payload: { origin: "model", prim: "shell-start", decision: "allow", checker: "standing", args: '("make" ("validate"))' } });
      const wrapped = summary().includes('shell-start ("make" ("validate"))') && root.querySelector(".step").textContent.includes('shell-start ("make" ("validate"))');
      t.waiting(true);
      const waiting = summary().includes("waiting for your answer") && summary().includes('("make" ("validate"))');
      t.waiting(false);
      done(t, id, "validate", "PASS", 20);
      const finished = !summary().includes('("make" ("validate"))') && !summary().includes("running");
      const command = call(t, "shell-exec", { cmd: "go", args: ["test", "./..."] });
      const direct = summary().includes("go test ./...");
      done(t, command, "shell-exec", "exit 0", 20);
      const cleared = !summary().includes("go test ./...");
      const background = call(t, "shell-start", { cmd: "make", args: ["validate"] });
      const started = summary().includes("make validate");
      done(t, background, "shell-start", "p1: running", 20);
      out.runningCommand = { wrapped, waiting, finished, direct, cleared, started };
      t.end();
    }
    {
      // An index build's reads (ADR 50): a file the guard left out without
      // asking, or refused, does not mark the search, and what the build
      // did is a line under it.
      const { root, t } = fresh();
      const id = call(t, "index-search", { query: "binding check", scope: "repo" });
      t.render({ kind: "guard.decision", payload: { origin: "model", prim: "index-search", decision: "allow" } });
      t.render({ kind: "guard.decision", payload: { origin: "model", prim: "fs-read", decision: "allow" } });
      t.render({ kind: "guard.decision", payload: { origin: "model", prim: "fs-read", decision: "confirm", answer: "no", actor: "not asked", reason: "user checker secrets" } });
      t.render({ kind: "guard.decision", payload: { origin: "model", prim: "fs-read", decision: "deny", reason: "user checker vault" } });
      t.render({ kind: "index.update", payload: { root: "/r", files: 2, read: 2, refused: ["key.txt", "vault.txt"], ms: 1200 } });
      done(t, id, "index-search", "[the 1 best]", 9);
      const row = root.querySelector(".call");
      out.indexBuild = {
        args: row.querySelector(".args").textContent,
        decision: row.querySelector(".stat").dataset.decision || "",
        line: row.querySelector(".index-update")?.textContent || "",
        what: root.querySelector(".activity .what").textContent,
      };
    }
    {
      // A batch of reads runs together (ADR 57): the log holds its calls, then
      // its results in the order of the calls. Each result belongs on its own
      // call's row, and a guard decision on the call of the tool it names.
      const { root, t } = fresh();
      const a = call(t, "fs-read", { path: "/etc/hosts" });
      const b = call(t, "fs-list", { path: "." });
      const c = call(t, "fs-read", { path: "a.go" });
      t.render({ kind: "guard.decision", payload: { origin: "model", prim: "fs-read", decision: "confirm", answer: "yes", scope: "once" } });
      t.render({ kind: "guard.decision", payload: { origin: "model", prim: "fs-read", decision: "allow" } });
      const rows = () => [...root.querySelectorAll(".call")];
      const before = rows().map((r) => r.querySelector(".stat").textContent);
      done(t, a, "fs-read", "127.0.0.1", 3);
      done(t, b, "fs-list", "a.go\nb.go", 4);
      const middle = rows().map((r) => r.querySelector(".stat").textContent);
      done(t, c, "fs-read", "no such file", 5, false);
      out.concurrentReads = {
        rows: rows().length,
        before,
        middle,
        after: rows().map((r) => r.querySelector(".stat").textContent),
        decisions: rows().map((r) => r.querySelector(".stat").dataset.decision || ""),
        results: rows().map((r) => r.querySelector(".call-body").textContent),
        alone: root.querySelectorAll(".audit").length,
        what: root.querySelector(".activity .what").textContent,
      };
      t.end();
    }
    {
      const { root, t } = fresh();
      const id = call(t, "git-log", { n: 3 });
      const decision = { origin: "model", prim: "shell-exec", decision: "allow", args: '("git" ("log" "--oneline" "-3"))' };
      try {
        t.render({ kind: "guard.decision", payload: decision });
        t.render({ kind: "guard.decision", payload: { ...decision, args: '("git" ("log" "--oneline" "-5"))' } });
      } catch (error) {
        out.readWrapperDecisionError = error.message;
      }
      out.readWrapperRepeatedDecisions = { nodes: root.querySelectorAll(".call .args").length, command: root.querySelector(".call .args")?.textContent, active: root.querySelector(".activity-fold-what")?.textContent };
      done(t, id, "git-log", "exit 0", 20);
      out.readWrapperRepeatedDecisions.finished = !root.querySelector(".activity-fold-what").textContent.includes("running");
      t.end();
    }

    // A read-style wrapper can run a shell primitive: newer logs retain its
    // redacted arguments, but its disclosure has no step node. Replay must
    // reach the replies after it, so the figures include their usage too.
    async function newerSessionReplayLoadsHistoryAndStatistics() {
      const { TaskView } = await import("/task.js");
      const { Desk } = await import("/desk.js");
      const ev = (seq, kind, payload = {}) => ({ seq, kind, payload, ts: new Date(Date.UTC(2026, 0, 1, 0, 0, seq)).toISOString() });
      const commands = ['shell-exec ("git" ("log" "--oneline" "-3"))', 'shell-start ("go" ("test" "./..."))'];
      const history = [
        ev(1, "user.msg", { text: "Load newer session" }),
        ev(2, "llm.req", { model: "fake" }),
        ev(3, "llm.resp", { usage: { prompt_tokens: 100, cached_tokens: 25, output_tokens: 20, cost: 0.02, wall_ms: 200 } }),
        ev(4, "tool.call", { id: "g1", name: "git-log", args: { n: 3 }, origin: "model" }),
        ev(5, "guard.decision", { origin: "model", prim: "shell-exec", decision: "allow", checker: "standing", args: '("git" ("log" "--oneline" "-3"))' }),
        ev(6, "tool.result", { id: "g1", name: "git-log", ok: true, value: "exit 0\nRecent commits", ms: 12 }),
        ev(7, "tool.call", { id: "r1", name: "read-check", args: {}, origin: "model" }),
        ev(8, "guard.decision", { origin: "model", prim: "shell-start", decision: "confirm", answer: "yes", scope: "once", args: '("go" ("test" "./..."))' }),
        ev(9, "tool.result", { id: "r1", name: "read-check", ok: true, value: "p1: running", ms: 20 }),
        ev(10, "llm.req", { model: "fake" }),
        ev(11, "llm.resp", { content: "History loaded.", usage: { prompt_tokens: 300, cached_tokens: 75, output_tokens: 60, cost: 0.06, wall_ms: 600 } }),
        ev(12, "turn.end", { outcome: "completed" }),
      ];
      const replay = async (open, empty = false, delivery = "history") => {
        const requests = [];
        const listeners = new Set();
        const errors = [];
        const emit = (event) => {
          for (const fn of listeners) {
            try { fn({ method: "session.event", params: { id: "newer", ...event } }); }
            catch (error) { errors.push(error.message); }
          }
        };
        const conn = {
          live: true,
          has: () => false,
          onEvent(fn) { listeners.add(fn); return () => listeners.delete(fn); },
          onResult: () => () => {},
          async call(method, params) {
            requests.push({ method, params });
            const page = (after) => ({ events: empty ? [] : after ? history.slice(5) : history.slice(0, 5), next: after ? 12 : 5, through: empty ? 0 : 12, more: !empty && !after });
            if (method === "session.subscribe") {
              if (delivery === "live") return { page: { events: [], through: 0, more: false }, busy: false };
              if (delivery === "queued") {
                // The durable prefix and queued delivery overlap at the
                // watermark; that call must not be drawn or counted twice.
                for (const event of history.slice(3)) { emit(event); emit(event); }
                return { page: { events: history.slice(0, 4), through: 4, more: false }, busy: false };
              }
              return { page: page(0), busy: false };
            }
            if (method === "log.read") return page(params.after);
            if (method === "session.info" || method === "session.unsubscribe") return {};
            throw new Error(`unexpected request: ${method}`);
          },
        };
        const desk = new Desk(conn);
        desk.sessions.set("newer", { id: "newer", repo: "/tmp/newer", open, busy: false });
        const task = new TaskView(conn, desk, () => {});
        document.body.replaceChildren(task.root);
        await task.open("newer");
        if (delivery === "live") for (const event of history) { emit(event); emit(event); }
        const figures = () => {
          details(task, true);
          const panel = task.el.side.querySelector("[data-totals]");
          const rows = Object.fromEntries([...(panel?.querySelectorAll(".kv") || [])].map((row) => [row.firstElementChild.textContent, row.lastElementChild.textContent]));
          return {
            loaded: task.root.hasAttribute("data-loaded"), failed: task.failed, errors: [...errors],
            completed: task.el.transcript.textContent.includes("History loaded."),
            commands: [...task.el.transcript.querySelectorAll(".call .args")].map((node) => node.textContent),
            decisions: [...task.el.transcript.querySelectorAll(".call .stat")].map((node) => node.textContent),
            rows, empty: task.el.side.querySelector(".aside-panel")?.textContent,
            requests: requests.filter((r) => ["session.subscribe", "log.read"].includes(r.method)),
          };
        };
        const result = figures();
        if (delivery !== "history") {
          delivery = "history";
          await task.open("newer");
          result.reopened = figures();
          task.item.open = false;
          await task.open("newer");
          result.closed = figures();
        }
        task.dispose();
        return result;
      };
      async function newerSessionLiveAndReopenedStatisticsAgree() {
        return { live: await replay(true, false, "live"), queued: await replay(true, false, "queued") };
      }
      out.newerSessionLiveAndReopenedStatisticsAgree = await newerSessionLiveAndReopenedStatisticsAgree();
      return { open: await replay(true), closed: await replay(false), empty: await replay(false, true), commands };
    }
    out.newerSessionReplayLoadsHistoryAndStatistics = await newerSessionReplayLoadsHistoryAndStatistics();

    // The screenshot's routine judge, context, harness and tool activity is
    // one closed row, not a stack of separate disclosures and token lines.
    async function activityCollapsePreservesContent() {
      const { root, t } = fresh();
      root.className = "transcript";
      t.render({ kind: "user.msg", payload: { text: "review all setting options against the documentation, what makes and what doesn't make sense anymore?" } });
      t.render({ kind: "jev.req", payload: { tool: "judge-yes-no", ok: true, model: "fake", answer: "proceed", usage: { input_tokens: 338, output_tokens: 20 } } });
      t.render({ kind: "context.narrow", payload: { system: "Focus on settings." } });
      t.render({ kind: "harness.msg", payload: { text: "Review the settings and their documentation." } });
      for (let i = 0; i < 14; i++) read(t, `docs/settings-${i}.md`);
      for (let i = 0; i < 13; i++) done(t, call(t, "fs-find", { path: "docs", glob: "*.md" }), "fs-find", "found settings", 2);
      for (let i = 0; i < 9; i++) done(t, call(t, "fs-list", { path: "docs" }), "fs-list", "settings.md", 2);
      for (let i = 0; i < 7; i++) t.render({ kind: "llm.resp", payload: { usage: { prompt_tokens: i === 6 ? 13086 : 13000, output_tokens: i === 6 ? 170 : 150, reasoning_tokens: i === 0 ? 32 : 0 } } });
      const fold = root.querySelector(".activity-fold");
      const body = fold?.querySelector(".activity-fold-body");
      const initial = {
        folds: root.querySelectorAll(".activity-fold").length,
        agents: root.querySelectorAll(".turn.agent").length,
        closed: fold ? !fold.open : false,
        hidden: body ? !body.checkVisibility() : false,
        rows: [...root.querySelectorAll(".turn.agent > :not(.who)")].map((n) => n.className),
        kept: ["Asked the judge (yes-no)", "Started a focused context", "nodwyn told the model", "read 14 files", "searched 13 times", "listed 9 folders", "91,086 → 1,070 tokens"].every((text) => body?.textContent.includes(text)),
      };
      fold?.querySelector("summary").click();
      const expanded = !!fold?.open && !!body?.checkVisibility();
      const nested = body?.querySelector(".harness-note");
      nested?.querySelector("summary").click();
      const harnessVisible = !!nested?.open && nested.querySelector("pre").checkVisibility();
      read(t, "live-setting.md");
      const live = fold === root.querySelector(".activity-fold") && !!fold?.open && body?.textContent.includes("live-setting.md") && fold.querySelector("summary").textContent.includes("read 15 files");
      fold?.querySelector("summary").click();
      read(t, "another-setting.md");
      const collapsedLive = !!fold && !fold.open && !body.checkVisibility() && body.textContent.includes("another-setting.md");
      t.render({ kind: "stream.text", payload: { Text: "The answer stays visible." } });
      const stream = root.querySelector(".streaming");
      const streamingVisible = stream?.checkVisibility() && !stream.closest(".activity-fold");
      t.render({ kind: "llm.resp", payload: { content: "The complete answer stays visible.", usage: { prompt_tokens: 20, output_tokens: 5 } } });
      const reply = root.querySelector(".prose");
      const replyVisible = reply?.textContent.trim() === "The complete answer stays visible." && reply.checkVisibility() && !reply.closest(".activity-fold") && !fold?.open;
      read(t, "after-reply.md");
      const separated = root.querySelectorAll(".activity-fold").length === 2 && root.querySelectorAll(".activity-fold")[1].previousElementSibling === reply;
      t.render({ kind: "turn.end", payload: { outcome: "completed" } });
      t.render({ kind: "user.msg", payload: { text: "Next turn" } });
      read(t, "next-turn.md");
      const boundary = root.querySelectorAll(".turn.agent").length === 2 && root.querySelectorAll(".activity-fold").length === 3;
      t.reset();
      read(t, "after-reset.md");
      const reset = root.querySelectorAll(".activity-fold").length === 1 && !root.textContent.includes("next-turn.md");
      t.end();
      return { initial, expanded, harnessVisible, live, collapsedLive, streamingVisible, replyVisible, separated, boundary, reset };
    }
    out.activityCollapsePreservesContent = await activityCollapsePreservesContent();
    // A failure is counted on the closed Activity row, where it is seen, and
    // its run or group inside opens; opening the row for it showed the whole
    // stretch whenever a grep found nothing. A question leaves the row
    // closed, before and after the answer: its card at the end of the
    // conversation asks it. A turn that stopped short, a worktree that left
    // files out and an error stay outside the row.
    {
      const row = (root) => {
        const fold = root.querySelector(".activity-fold");
        const failed = fold?.querySelector(".activity-fold-failed");
        return { open: fold?.open ?? null, failed: failed?.checkVisibility() ? failed.textContent : "", what: fold?.querySelector(".activity-fold-what").textContent };
      };
      const visible = (root, text) => [...root.querySelectorAll("summary")].some((s) => s.textContent.includes(text) && s.checkVisibility());
      const a = fresh();
      for (let i = 0; i < 3; i++) read(a.t, `a${i}.go`);
      run(a.t, "grep", 1, 20);
      const command = { ...row(a.root), run: a.root.querySelector(".activity.commands").open, call: a.root.querySelector(".activity.commands .call").open };
      const b = fresh();
      done(b.t, call(b.t, "fs-read", { path: "missing.md" }), "fs-read", "not found", 2, false);
      const readFailure = row(b.root);
      const c = fresh();
      done(c.t, call(c.t, "fs-edit", { path: "missing.md" }), "fs-edit", "old text not found", 2, false);
      const write = { ...row(c.root), group: c.root.querySelector(".activity.writes").open };
      const d = fresh();
      const asked = call(d.t, "shell-exec", { cmd: "rm", args: ["x"] });
      d.t.waiting(true);
      const asking = row(d.root);
      d.t.waiting(false);
      done(d.t, asked, "shell-exec", JSON.stringify({ status: 0, stdout: "", stderr: "" }), 30);
      const answered = row(d.root);
      const e = fresh();
      read(e.t, "ok.md");
      e.t.render({ kind: "error", payload: { Err: "provider unavailable" } });
      const audit = visible(e.root, "Stopped: provider unavailable");
      const f = fresh();
      done(f.t, call(f.t, "shell-start", { cmd: "false", args: [] }), "shell-start", "refused", 2, false);
      const other = row(f.root);
      const g = fresh();
      read(g.t, "a.go");
      g.t.render({ kind: "turn.end", payload: { outcome: "spend_limit" } });
      const stopped = visible(g.root, "Stopped at the spend limit");
      // Where the work had got to is said beside the stop, in view; a stop
      // that carries none (an older log) draws none. Each is read before the
      // next fresh(), which replaces the page's transcript.
      const where = fresh();
      read(where.t, "a.go");
      where.t.render({ kind: "turn.end", payload: { outcome: "hard_budget", error: "tool_calls budget reached", where: "plan: 1 of 4 steps marked, next is step 2 (Test: x); files written this turn: a.go; last command: go test ./... (exited 1)" } });
      const whereShown = visible(where.root, "Where it stopped: plan: 1 of 4 steps marked, next is step 2 (Test: x); files written this turn: a.go; last command: go test ./... (exited 1)");
      const wherePlain = fresh();
      read(wherePlain.t, "a.go");
      wherePlain.t.render({ kind: "turn.end", payload: { outcome: "hard_budget", error: "tool_calls budget reached" } });
      // Details › Budget: each limit once, and an older log's question about
      // one, which nothing asks now, still shown as it was recorded.
      const { renderInspector } = await import("/inspectors.js");
      const budgetPage = document.createElement("div");
      renderInspector(budgetPage, "budget", {
        info: { budgets: { tool_calls: { soft: 40, hard: 40 }, wall_ns: { soft: 0, hard: 0 }, cost: { soft: 2.5e6, hard: 2.5e6 } } },
        events: [
          { seq: 1, kind: "user.msg", payload: { text: "go" } },
          { seq: 2, kind: "turn.checkpoint", payload: { checkpoint: { dimension: "tool_calls", used: 20, limit: { soft: 20, hard: 40 } }, choice: { continue: true, soft: 40 } } },
          { seq: 3, kind: "turn.end", payload: { outcome: "completed" } },
        ],
      });
      const budgetSaid = {
        rows: [...budgetPage.querySelectorAll("tr")].map((r) => [...r.children].map((c) => c.textContent).join("|")),
        old: [...budgetPage.querySelectorAll("details summary")].map((s) => s.textContent),
        ended: budgetPage.textContent.includes("Turn end is recorded."),
      };
      const whereSaid = { shown: whereShown, absent: !wherePlain.root.textContent.includes("Where it stopped") };
      const w = fresh();
      w.t.render({ kind: "worktree.create", payload: { branch: "nodwyn/a", base: "main", base_commit: "abcdef0", uncommitted: 3 } });
      w.t.render({ kind: "worktree.create", payload: { branch: "nodwyn/b", base: "main", base_commit: "abcdef0" } });
      const worktree = { leftOut: visible(w.root, "3 uncommitted files are in the repository but not here"), clean: visible(w.root, "on nodwyn/b") };
      // A call skipped without running (an explorer out of rounds answers its
      // last calls so) is a note behind the row that says why, not a failure
      // counted or drawn outside it; a result that has no call and did fail
      // still is.
      const sk = fresh();
      read(sk.t, "ok.md");
      const skip = (id, name, why) => sk.t.render({ kind: "tool.result", payload: { id, name, ok: false, error: `Not executed: ${why}`, ms: 0 } });
      skip("s1", "fs-read", "this agent is out of rounds");
      skip("s2", "fs-find", "this agent is out of rounds");
      skip("s3", "fs-edit", "an earlier call in this batch failed");
      const skipped = {
        ...row(sk.root),
        outside: sk.root.querySelectorAll(".turn.agent > .audit").length,
        bad: sk.root.querySelectorAll(".audit.bad").length,
        notes: [...sk.root.querySelectorAll(".activity-fold-body > .audit")].map((n) => `${n.querySelector("summary").textContent} | ${n.querySelector("pre").textContent}`),
      };
      const lost = fresh();
      lost.t.render({ kind: "tool.result", payload: { id: "x", name: "fs-read", ok: false, error: "disk full", ms: 0 } });
      const stray = { outside: lost.root.querySelectorAll(".turn.agent > .audit.bad").length, summary: lost.root.querySelector(".audit.bad summary")?.textContent };
      for (const { t } of [a, b, c, d, e, f, g, w, sk, lost]) t.end();
      out.foldExceptions = { command, readFailure, write, asking, answered, audit, other, stopped, whereSaid, budgetSaid, worktree, skipped, stray };
    }

    // Reads and commands that alternate keep their order: each read ends a
    // run of commands and each command a group of reads.
    {
      const { root, t } = fresh();
      read(t, "a.go");
      run(t, "go", 0, 100);
      read(t, "b.go");
      run(t, "go", 0, 100);
      out.order = [...root.querySelectorAll(".turn.agent .activity")].map((g) => (g.classList.contains("commands") ? "commands" : "reads"));
    }
    // Commands in a row are one run, with a row each, and a finished run
    // says how many ran and for how long together.
    {
      const { root, t } = fresh();
      run(t, "gofmt", 0, 400);
      run(t, "go", 0, 1200);
      out.consecutive = { runs: root.querySelectorAll(".activity.commands").length, rows: root.querySelectorAll(".activity.commands .call").length, header: header(root) };
    }
    // A running command's run counts up, and stops when it finishes.
    {
      const { root, t } = fresh();
      const id = call(t, "shell-exec", { cmd: "sleep", args: ["2"] });
      const first = header(root);
      await sleep(1300);
      const later = header(root);
      done(t, id, "shell-exec", JSON.stringify({ status: 0, stdout: "", stderr: "" }), 1500);
      const finished = header(root);
      await sleep(1300);
      out.running = { first, later, finished, still: header(root), clock: t.clock };
    }
    // A command waiting for an answer is not running: its run and its row
    // say it waits, through the clock's ticks, until the answer comes.
    {
      const { root, t } = fresh();
      run(t, "ls", 0, 50);
      call(t, "shell-exec", { cmd: "rm", args: ["x"] });
      t.waiting(true);
      await sleep(1300);
      const waiting = header(root);
      const row = [...root.querySelectorAll(".activity.commands .call .stat")].pop().textContent;
      t.waiting(true);
      t.waiting(false);
      out.waiting = { waiting, row, answered: header(root) };
    }
    // A failed or refused command opens its row and the run around it.
    {
      const { root, t } = fresh();
      run(t, "go", 1, 300);
      const g = root.querySelector(".activity.commands");
      const failed = { header: header(root), run: g.open, row: g.querySelector(".call").open };
      const r2 = fresh();
      done(r2.t, call(r2.t, "shell-exec", { cmd: "rm", args: ["x"] }), "shell-exec", "denied: protected path", 2, false);
      const g2 = r2.root.querySelector(".activity.commands");
      out.failed = { failed, refused: { header: header(r2.root), run: g2.open, row: g2.querySelector(".call").open } };
    }
    // A long command line stays inside its run: the row truncates with an
    // ellipsis and the status beside it holds the card's right edge, instead
    // of the line running past the card and a horizontal scrollbar with it.
    {
      const { root, t } = fresh();
      // The transcript as a task page holds it at this viewport: the main
      // column, the aside open, the console's 48px padding each side.
      root.className = "transcript";
      root.style.width = "936px";
      const command = "bash -c go test ./internal/frontend/rpc/ -run TestSessionModelSet -count=1 2>&1 | tail -n 20";
      const id = call(t, "shell-exec", { cmd: "bash", args: ["-c", command] });
      t.render({ kind: "guard.decision", payload: { origin: "model", decision: "confirm", scope: "all" } });
      done(t, id, "shell-exec", JSON.stringify({ status: 1, stdout: "", stderr: "" }), 1200);
      const card = root.querySelector(".activity.commands");
      const name = card.querySelector(".call .name");
      const stat = card.querySelector(".call .stat");
      const cardBox = card.getBoundingClientRect();
      out.longCommand = {
        status: stat.textContent,
        nameClipped: name.scrollWidth > name.clientWidth,
        nameInside: name.getBoundingClientRect().right <= cardBox.right - 11,
        statInside: stat.getBoundingClientRect().right <= cardBox.right - 11,
        scroll: root.scrollWidth <= root.clientWidth + 1,
      };
    }
    // What a turn's blocks are, in order: a reply's text, a group of reads,
    // writes ("Edited"), commands, the token line and the model's marks.
    // Flatten only the new display fold; the existing groups keep their
    // original bodies and order behind it.
    const blocks = (nodes) => [...nodes].flatMap((n) => n.classList.contains("activity-fold") ? blocks(n.querySelector(".activity-fold-body").children) : [n]);
    const shape = (root) =>
      blocks(root.querySelector(".turn.agent").children).filter((n) => !n.classList.contains("who")).map((n) => {
        if (n.classList.contains("activity")) return n.classList.contains("writes") ? "writes" : n.classList.contains("commands") ? "commands" : "reads";
        if (n.classList.contains("prose")) return `prose:${n.textContent.trim().slice(0, 12).trim()}`;
        return n.classList.contains("usage") ? "usage" : n.classList.contains("audit") ? "marks" : n.className;
      });
    const edit = (t, path, ok = true) => done(t, call(t, "fs-edit", { path, edits: [{}] }), "fs-edit", ok ? "ok" : "old text not found", 14, ok);
    const say = (t, content, usage) => t.render({ kind: "llm.resp", payload: { content, usage } });
    // Writes in a row fold into one Edited group, with a row each, and the
    // header counts distinct files. The model's line of narration between two
    // writes goes into the group, in order; the usage line stays last.
    {
      const { root, t } = fresh();
      say(t, "Making the change.");
      edit(t, "task.js");
      say(t, "Now the CSS:");
      edit(t, "style.css");
      say(t, "And the comment:");
      edit(t, "task.js");
      say(t, "", { prompt_tokens: 100, output_tokens: 10 });
      const g = root.querySelector(".activity.writes");
      out.clubbed = {
        shape: shape(root),
        header: g?.querySelector(".what")?.textContent,
        body: [...(g?.querySelector(".activity-body").children || [])].map((n) => (n.classList.contains("prose") ? `prose:${n.textContent.trim()}` : n.classList.contains("step") ? "step" : "detail")),
        closed: g ? !g.open : null,
      };
    }
    // A reasoning model thinks before each write: its thoughts join the
    // Edited group in order, after a line of narration before them, and no
    // second Activity row opens inside the group.
    {
      const think = (t, text) => t.render({ kind: "llm.resp", payload: { thinking: text, tool_calls: [{ name: "fs-edit" }], usage: { prompt_tokens: 10, output_tokens: 1 } } });
      const { root, t } = fresh();
      think(t, "T1");
      edit(t, "a.go");
      think(t, "T2");
      edit(t, "b.go");
      say(t, "Now the CSS.");
      think(t, "T3");
      edit(t, "c.css");
      const g = root.querySelector(".activity.writes");
      out.thoughts = {
        shape: shape(root),
        body: [...g.querySelector(".activity-body").children]
          .filter((n) => !n.classList.contains("step-detail"))
          .map((n) => (n.classList.contains("thinking") ? `thinking:${n.querySelector("pre").textContent}` : n.classList.contains("prose") ? `prose:${n.textContent.trim()}` : n.classList.contains("step") ? `step:${n.querySelector(".mono").textContent}` : n.className)),
        folds: root.querySelectorAll(".activity-fold").length,
      };
    }
    // What is not a line of narration, or is not between writes, stays where
    // the model put it: a paragraph, the words before a command, and the
    // words after the last write.
    {
      const long = "A paragraph that tells you something.\n\nAnd another one, which is why it is not narration.";
      const a = fresh();
      say(a.t, "First.");
      edit(a.t, "a");
      say(a.t, long);
      edit(a.t, "b");
      const b = fresh();
      edit(b.t, "a");
      say(b.t, "Now the tests:");
      done(b.t, call(b.t, "shell-exec", { cmd: "go", args: ["test"] }), "shell-exec", JSON.stringify({ status: 0, stdout: "", stderr: "" }), 100);
      const c = fresh();
      say(c.t, "Run one.");
      run(c.t, "go", 0, 10);
      say(c.t, "Run two.");
      run(c.t, "go", 0, 10);
      const d = fresh();
      say(d.t, "Look at a.");
      read(d.t, "a");
      say(d.t, "Look at b.");
      read(d.t, "b");
      out.kept = { paragraph: shape(a.root), thenCommand: shape(b.root), commands: shape(c.root), reads: shape(d.root) };
    }
    // Marks in a row are one line, its notes behind the fold; a failed write
    // opens its group and the header says so.
    {
      const { root, t } = fresh();
      t.render({ kind: "plan.step", payload: { step: 1, of: 5, state: "done", note: "wrote files" } });
      t.render({ kind: "plan.step", payload: { step: 2, of: 5, state: "done" } });
      t.render({ kind: "plan.step", payload: { step: 3, of: 5, state: "skipped", note: "not needed" } });
      const m = root.querySelector(".audit");
      const f = fresh();
      edit(f.t, "a");
      edit(f.t, "b", false);
      const w = f.root.querySelector(".activity.writes");
      out.marks = { count: root.querySelectorAll(".audit").length, summary: m.querySelector("summary").textContent, notes: m.querySelector("pre")?.textContent, failed: { open: w.open, header: w.querySelector(".what").textContent } };
    }
    // The task's browser (ADR 62): a request a page made that was refused
    // is a line in the transcript; the proxy's connections, refused or not,
    // are not, since they include the browser's own traffic.
    {
      const { root, t } = fresh();
      t.render({ kind: "browser.egress", payload: { method: "CONNECT", host: "docs.example.com", port: 443, allowed: true, proxy: true } });
      t.render({ kind: "browser.egress", payload: { method: "CONNECT", host: "accounts.google.com", port: 443, allowed: false, proxy: true, reason: "not on [browser] sites in config.toml" } });
      t.render({ kind: "browser.egress", payload: { method: "GET", host: "tracker.example.net", port: 443, allowed: false, reason: "tracker.example.net:443 is not on the sites the browser may reach" } });
      t.render({ kind: "browser.egress", payload: { dropped: 7, allowed: false } });
      out.browserEgress = [...root.querySelectorAll(".audit")].map((n) => `${n.className} | ${n.querySelector("summary").textContent} | ${n.querySelector("pre")?.textContent || ""}`);
    }
    // A turn whose workspace was kept (turn.snapshot, ADR 65) offers to undo
    // it under the message that began it, in two steps; the second calls
    // the task's undo with the turn; Cancel goes back. A transcript with no
    // onUndo (search) offers nothing.
    {
      const { root, t } = fresh();
      const undone = [];
      t.onUndo = (turn, holder, idle) => { undone.push(turn); idle(); };
      t.render({ kind: "user.msg", payload: { text: "clean up the build" } });
      t.render({ kind: "turn.snapshot", payload: { turn: 5, commit: "abc" } });
      const user = root.querySelector(".turn.user");
      const first = user.querySelector(".undo-turn button")?.textContent;
      user.querySelector(".undo-turn button").click();
      const asked = user.querySelector(".undo-turn .hint")?.textContent || "";
      [...user.querySelectorAll(".undo-turn button")].find((b) => b.textContent === "Cancel").click();
      const afterCancel = user.querySelector(".undo-turn button")?.textContent;
      user.querySelector(".undo-turn button").click();
      [...user.querySelectorAll(".undo-turn button")].find((b) => b.textContent === "Undo").click();
      const plain = fresh();
      plain.t.render({ kind: "user.msg", payload: { text: "hello" } });
      plain.t.render({ kind: "turn.snapshot", payload: { turn: 2, commit: "def" } });
      out.undoTurn = { first, asked, afterCancel, undone, plain: plain.root.querySelectorAll(".undo-turn").length };
    }
    // The work box (ADR 65): a host a command was refused, and the first
    // connection to a host it reached, are lines in the transcript.
    {
      const { root, t } = fresh();
      t.render({ kind: "box.egress", payload: { method: "CONNECT", host: "proxy.golang.org", port: 443, allowed: true, proxy: true } });
      t.render({ kind: "box.egress", payload: { method: "CONNECT", host: "paste.example.net", port: 443, allowed: false, proxy: true, reason: "paste.example.net was refused by the person for this task" } });
      t.render({ kind: "box.egress", payload: { dropped: 3, allowed: false } });
      out.boxEgress = [...root.querySelectorAll(".audit")].map((n) => `${n.className} | ${n.querySelector("summary").textContent} | ${n.querySelector("pre")?.textContent || ""}`);
    }
    // A transcript taken off the page while a command runs (the person left
    // the task) stops its clock at the next tick.
    {
      const { root, t } = fresh();
      call(t, "shell-exec", { cmd: "sleep", args: ["60"] });
      root.remove();
      await sleep(1300);
      out.left = { clock: t.clock };
    }
    // A conversation moved to another model is measured against the window
    // sized for that model, from the switch on (ADR 40).
    {
      const before = [
        { kind: "session.start", payload: { context: { high_water: 61440 } } },
        { kind: "user.msg", payload: { text: "go" } },
        { kind: "llm.req", payload: { est_tokens: 4100 } },
      ];
      const moved = { kind: "session.model", payload: { model: "long", server: "or", context: { high_water: 86016 } } };
      out.gauge = { before: contextGauge(before).high, after: contextGauge([...before, moved]).high, est: contextGauge([...before, moved]).est };
    }
    // A reply's speed: tok/s from the requests' wall time, summed over the
    // stretch's requests the way the line's tokens and time are; a log
    // without wall_ms shows no speed, as before.
    {
      const { root, t } = fresh();
      t.render({ kind: "llm.resp", payload: { content: "one", usage: { prompt_tokens: 100, output_tokens: 800, wall_ms: 4000 } } });
      t.render({ kind: "llm.resp", payload: { content: "two", usage: { prompt_tokens: 100, output_tokens: 800, wall_ms: 1000 } } });
      const old = fresh();
      old.t.render({ kind: "llm.resp", payload: { content: "x", usage: { prompt_tokens: 10, output_tokens: 2, total_ms: 0 } } });
      out.speed = { line: root.querySelector(".usage")?.textContent, old: old.root.querySelector(".usage")?.textContent };
    }
    // A burst through the task's event listener changes its text once per
    // frame, without replacing unrelated panels. The real TaskView and Desk
    // use a synthetic connection so no model's timing decides this check.
    {
      const { TaskView } = await import("/task.js");
      const { Desk } = await import("/desk.js");
      const listeners = new Set();
      const conn = {
        live: true,
        methods: new Set(["session.send", "session.abort", "session.answer"]),
        has(method) { return this.methods.has(method); },
        onEvent(fn) { listeners.add(fn); return () => listeners.delete(fn); },
        onResult() { return () => {}; },
        async call(method) {
          if (method === "session.subscribe") return { page: { events: [{ seq: 1, kind: "user.msg", payload: { text: "Begin" } }], through: 1, more: false }, busy: true };
          if (method === "session.info") return {};
          if (method === "session.unsubscribe") return {};
          throw new Error(`unexpected request: ${method}`);
        },
      };
      const desk = new Desk(conn);
      desk.sessions.set("stream", { id: "stream", repo: "/tmp/stream", open: true, busy: true });
      const task = new TaskView(conn, desk, () => {});
      document.body.replaceChildren(task.root);
      await task.open("stream");
      const emit = (kind, payload, seq = 0) => {
        for (const fn of listeners) fn({ method: "session.event", params: { id: "stream", kind, payload, seq } });
      };
      const frame = () => new Promise((resolve) => requestAnimationFrame(resolve));
      const text = () => task.el.transcript.querySelector(".streaming")?.textContent || "";
      const t = task.el.transcript;
      t.style.cssText = "height:240px;max-height:240px;min-height:0;flex:none;overflow:auto";
      emit("stream.text", { Text: "Start: " });
      await frame();
      const head = task.el.head.firstChild, panel = task.el.side.firstChild;
      let mutations = [];
      const observer = new MutationObserver((records) => mutations.push(...records));
      observer.observe(task.root, { childList: true, subtree: true, characterData: true });
      for (let i = 0; i < 40; i++) emit("stream.text", { text: "x" });
      const beforeFrame = text();
      await frame();
      mutations.push(...observer.takeRecords());
      observer.disconnect();
      const updates = mutations.filter((m) => m.target === t.querySelector(".streaming")).length;
      const burst = { beforeFrame, text: text(), updates, sameHead: head === task.el.head.firstChild, samePanel: panel === task.el.side.firstChild };

      // Thinking keeps every fragment with the setting both hidden and
      // shown, and alternating stream kinds retain their own text.
      const thoughts = [];
      for (const setting of ["hidden", "shown"]) {
        document.documentElement.dataset.thinking = setting;
        emit("stream.thinking", { Text: setting + ":" });
        emit("stream.text", { Text: " reply " });
        emit("stream.thinking", { Text: "thought " });
        await frame();
        const thinking = t.querySelector(".thinking");
        thoughts.push({ text: thinking.querySelector("pre").textContent, visible: thinking.getClientRects().length > 0 });
      }
      delete document.documentElement.dataset.thinking;

      // Following the bottom stays at the bottom; reading earlier text
      // keeps its scroll position as the next batch arrives.
      emit("stream.text", { Text: "\nA line of streamed text.".repeat(100) });
      await frame();
      const followed = Math.abs(t.scrollHeight - t.clientHeight - t.scrollTop) <= 1;
      t.scrollTop = 0;
      emit("stream.text", { Text: "\nMore text.".repeat(20) });
      await frame();
      const stayed = t.scrollTop === 0 && t.scrollHeight > t.clientHeight + 120;

      // A final response supersedes queued text and thinking immediately,
      // before a frame, and the cancelled frame cannot append stale text.
      emit("stream.thinking", { Text: "provisional thought" });
      emit("stream.text", { Text: "provisional reply" });
      emit("llm.resp", { content: "Finished reply", thinking: "Finished thought" }, 2);
      const finished = () => ({ prose: [...t.querySelectorAll(".prose")].map((n) => n.textContent.trim()), thinking: t.querySelector(".thinking pre")?.textContent, streams: t.querySelectorAll(".streaming").length });
      const final = finished();
      await frame();
      const afterFinalFrame = finished();

      // Questions keep their place after the text that led to them, even
      // when both arrive before the next display frame.
      emit("stream.text", { Text: "Before the question" });
      emit("prompt.confirm", { ID: "ask", Prompt: { Prim: "shell-exec", Argv: ["ls"], Reasons: ["Confirm the command"] } });
      const promptOrder = text() === "Before the question" && t.lastElementChild.matches(".ask-card") && task.el.send.disabled;
      emit("prompt.closed", { ID: "ask" });

      // Parked tasks collect fragments without mutating their detached
      // transcript; returning catches up without another subscription.
      task.park();
      task.root.remove();
      const parked = text();
      emit("stream.text", { Text: " while away" });
      await frame();
      const unchangedAway = text() === parked;
      document.body.append(task.root);
      task.show(desk.sessions.get("stream"));
      const caughtUp = text() === "Before the question while away";

      // Reloading a view and disposing it each cancel a queued frame, so
      // old fragments cannot leak into a freshly read conversation.
      emit("stream.text", { Text: " discard on reload" });
      await task.open("stream");
      await frame();
      const reloaded = !task.el.transcript.textContent.includes("discard on reload");
      emit("stream.text", { Text: "Last fragment before closing" });
      for (const fn of listeners) fn({ method: "session.closed", params: { id: "stream" } });
      const closed = text() === "Last fragment before closing" && task.el.reply.disabled && task.el.head.querySelector(".pill")?.textContent === "Saved";
      await frame();
      const closedOnce = text() === "Last fragment before closing";
      emit("stream.text", { Text: " discard on disposal" });
      task.dispose();
      await frame();
      const disposed = !task.el.transcript.textContent.includes("discard on disposal");
      out.streaming = { burst, thoughts, followed, stayed, final, afterFinalFrame, promptOrder, unchangedAway, caughtUp, reloaded, closed, closedOnce, disposed };
    }

    // The side's tabs: Changes first (the plan is in the conversation), the
    // chosen tab kept through the redraw every event makes, an empty tab
    // saying so, and the arrow keys moving the choice.
    {
      const { TaskView } = await import("/task.js");
      const { Desk } = await import("/desk.js");
      const listeners = new Set();
      const conn = {
        live: true,
        methods: new Set(["session.send", "session.abort", "session.answer"]),
        has(method) { return this.methods.has(method); },
        onEvent(fn) { listeners.add(fn); return () => listeners.delete(fn); },
        onResult() { return () => {}; },
        async call(method) {
          if (method === "session.subscribe") return { page: { events: [{ seq: 1, kind: "user.msg", payload: { text: "Begin" } }], through: 1, more: false }, busy: false };
          if (method === "session.info") return {};
          if (method === "session.unsubscribe") return {};
          throw new Error(`unexpected request: ${method}`);
        },
      };
      const desk = new Desk(conn);
      desk.sessions.set("tabs", { id: "tabs", repo: "/tmp/tabs", open: true, busy: false });
      const task = new TaskView(conn, desk, () => {});
      document.body.replaceChildren(task.root);
      await task.open("tabs");
      const emit = (kind, payload, seq = 0) => {
        for (const fn of listeners) fn({ method: "session.event", params: { id: "tabs", kind, payload, seq } });
      };
      details(task, false);
      const fold = () => task.el.side.querySelector(".aside-details");
      const shown = () => [...fold().querySelectorAll(".panel h2")].map((h2) => h2.childNodes[0].textContent);
      const said = () => task.el.side.querySelector(".aside-panel").firstElementChild.textContent;
      const tabs = { tabs: task.el.side.querySelectorAll("[role=tab]").length, said: said(), closed: [fold().open, shown()] };
      // From the keyboard, the summary keeps the focus through the redraw,
      // and a recorded event's redraw leaves the fold open.
      fold().querySelector("summary").focus();
      document.activeElement.click();
      tabs.opened = { open: fold().open, shown: shown(), focused: document.activeElement.textContent };
      emit("llm.resp", { content: "Working" }, 2);
      tabs.afterEvent = { open: fold().open, focused: document.activeElement.textContent, said: said() };
      tabs.recordLinks = [...fold().querySelectorAll(".links button")].map((b) => b.textContent);
      task.notes = "Project knowledge";
      task.aside();
      tabs.notes = shown();
      // An event between a press and its release leaves the node pressed in
      // place, so its click arrives; the panel is drawn after it.
      const held = fold().querySelector("summary");
      held.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
      task.aside();
      const kept = held.isConnected;
      held.dispatchEvent(new PointerEvent("pointerup", { bubbles: true }));
      await sleep(120);
      tabs.pressed = [kept, !held.isConnected];
      // It stays open for the next task shown, in a view of its own.
      const other = new TaskView(conn, desk, () => {});
      await other.open("tabs");
      tabs.kept = other.el.side.querySelector(".aside-details").open;
      other.dispose();
      details(task, false);
      emit("guard.decision", { prim: "fs-write", path: "old.txt", decision: "confirm", answer: "yes" }, 3);
      const toggle = task.el.side.querySelector(".change-toggle");
      toggle.focus();
      toggle.click();
      tabs.inspector = {
        button: toggle.tagName === "BUTTON",
        missing: task.el.side.textContent.includes("No diff of this write was recorded."),
        expanded: task.el.side.querySelector(".change-toggle").getAttribute("aria-expanded") === "true",
        empty: task.changeDiff("--- x\n+++ x\n", "Comparison").textContent.includes("No content differences"),
        large: task.changeDiff("(diff too large to show)", "Comparison").textContent.includes("Diff too large"),
        // The sentinel is a whole line of its own: a file whose text says it
        // is a diff, as task.js does, is still shown as one.
        literal: !!task.changeDiff("--- x\n+++ x\n@@ -1 +1 @@\n-old\n+// diff too large to show\n", "Comparison").querySelector(".diff-line.add"),
      };
      const pending = [];
      const originalCall = conn.call;
      conn.call = (method, args) => method === "versions.diff" ? new Promise((resolve) => pending.push(resolve)) : originalCall(method, args);
      task.histories.set("old.txt", { versions: [] });
      const first = task.compareVersion("old.txt", "hash");
      const second = task.compareVersion("old.txt", "hash");
      pending[1]({ label: "Newest comparison", diff: "--- x\n+++ x\n@@ -1 +1 @@\n-old\n+new\n" });
      await second;
      pending[0]({ label: "Stale comparison", diff: "+stale" });
      await first;
      tabs.inspector.newest = task.comparisons.get(JSON.stringify(["old.txt", "hash"])).label === "Newest comparison";
      const navigated = task.compareVersion("old.txt", "hash");
      task.version++;
      pending[2]({ label: "Wrong task", diff: "+wrong" });
      await navigated;
      tabs.inspector.navigation = !task.comparisons.get(JSON.stringify(["old.txt", "hash"])).label;
      task.dispose();
      out.tabs = tabs;
    }

    // The plan is pinned under the conversation, not in the side: after the
    // latest message and before a request card, its marks ticked off, the
    // step being worked on spinning while a response runs, an opened step
    // kept open as marks arrive, and gone once a new ask has none. Files
    // attached with it pinned still go with the message after them.
    {
      const { TaskView } = await import("/task.js");
      const { Desk } = await import("/desk.js");
      const listeners = new Set();
      const conn = {
        live: true,
        methods: new Set(["session.send", "session.abort", "session.answer"]),
        has(method) { return this.methods.has(method); },
        onEvent(fn) { listeners.add(fn); return () => listeners.delete(fn); },
        onResult() { return () => {}; },
        async call(method) {
          if (method === "session.subscribe") return { page: { events: [{ seq: 1, kind: "user.msg", payload: { text: "Begin" } }, { seq: 2, kind: "gate.plan", payload: { noul: "plan", score: 0.9, plan: "1. Change: app.js — the row\n2. Test: the check\n3. Check" } }], through: 2, more: false }, busy: true };
          if (method === "session.info") return {};
          if (method === "session.unsubscribe") return {};
          throw new Error(`unexpected request: ${method}`);
        },
      };
      const desk = new Desk(conn);
      desk.sessions.set("inline", { id: "inline", repo: "/tmp/inline", open: true, busy: true });
      const task = new TaskView(conn, desk, () => {});
      document.body.replaceChildren(task.root);
      await task.open("inline");
      let seq = 2;
      const emit = (kind, payload) => {
        for (const fn of listeners) fn({ method: "session.event", params: { id: "inline", kind, payload, seq: ++seq } });
      };
      const view = task.el.transcript;
      const card = () => view.querySelector(":scope > .plan-card");
      const state = () => {
        const c = card();
        if (!c) return null;
        const next = c.querySelector("li.next");
        return {
          last: view.lastElementChild === c,
          head: c.querySelector("h2").textContent,
          items: [...c.querySelectorAll("li")].map((li) => li.className),
          spinning: next ? getComputedStyle(next, "::before").animationName : null,
          inSide: !!task.el.side.querySelector(".plan"),
        };
      };
      const plan = {};
      plan.loaded = state();
      emit("llm.resp", { content: "Starting" });
      plan.afterReply = state();
      card().querySelector("li.fold").click();
      emit("plan.step", { step: 1, state: "done", note: "Edited" });
      plan.marked = state();
      plan.keptOpen = card().querySelector("li").classList.contains("open");
      emit("prompt.confirm", { ID: "p1", Prompt: { Prim: "shell-exec", Argv: ["make", "test"], Reasons: ["Confirm the command"] } });
      plan.withCard = { before: card()?.nextElementSibling?.classList.contains("ask-card"), last: view.lastElementChild.classList.contains("ask-card") };
      emit("prompt.closed", { ID: "p1" });
      emit("status", { State: "idle" });
      plan.idle = state();
      emit("attach", { name: "notes.txt", size: 4 });
      emit("user.msg", { text: "Next" });
      const turns = [...view.querySelectorAll(":scope > .turn.user")];
      plan.attached = { merged: !!turns.at(-1).querySelector(".attach-list"), stray: !!view.querySelector(":scope > .attached") };
      plan.newAsk = state();
      emit("gate.plan", { noul: "proceed" });
      plan.proceed = state();
      task.dispose();
      out.inlinePlan = plan;
    }

    // The side's clocks: only pairs the log answers count. A request that
    // failed records no reply and a crash leaves its tool's result to the
    // resume; neither may be counted on to now. The log below is written
    // in the order a resume records: session.resume first, then the
    // recovery result, so the time between the crash and the resume stays
    // nobody's. Without this the stale request counts from its sending to
    // the log's last record, and the recovery result bridges the dead time.
    {
      const { TaskView } = await import("/task.js");
      const { Desk } = await import("/desk.js");
      const base = Date.now() - 120000;
      const at = (ms) => new Date(base + ms).toISOString();
      const events = [
        { seq: 1, kind: "user.msg", ts: at(0), payload: { text: "Fix the bug" } },
        { seq: 2, kind: "llm.req", ts: at(1000), payload: {} },
        { seq: 3, kind: "note", ts: at(2000), payload: { text: "model request failed: connection refused" } },
        { seq: 4, kind: "tool.call", ts: at(2500), payload: { id: "orphan", name: "fs-read", args: {} } },
        { seq: 5, kind: "turn.end", ts: at(3000), payload: { outcome: "error" } },
        { seq: 6, kind: "user.msg", ts: at(10000), payload: { text: "Go on" } },
        { seq: 7, kind: "llm.req", ts: at(11000), payload: {} },
        { seq: 8, kind: "llm.resp", ts: at(14000), payload: { content: "Working", usage: { prompt_tokens: 10, output_tokens: 5 } } },
        { seq: 9, kind: "turn.end", ts: at(15000), payload: { outcome: "completed" } },
        { seq: 10, kind: "session.resume", ts: at(16000), payload: {} },
        { seq: 11, kind: "tool.result", ts: at(16000), payload: { id: "orphan", name: "fs-read", ok: false, error: "Interrupted before a durable result was recorded." } },
        { seq: 12, kind: "user.msg", ts: at(20000), payload: { text: "And again" } },
        { seq: 13, kind: "llm.req", ts: at(21000), payload: {} },
        { seq: 14, kind: "llm.resp", ts: at(23000), payload: { content: "Done", usage: { prompt_tokens: 10, output_tokens: 5 } } },
        { seq: 15, kind: "turn.end", ts: at(24000), payload: { outcome: "completed" } },
      ];
      const listeners = new Set();
      const conn = {
        live: true,
        methods: new Set(["session.send", "session.abort", "session.answer"]),
        has(method) { return this.methods.has(method); },
        onEvent(fn) { listeners.add(fn); return () => listeners.delete(fn); },
        onResult() { return () => {}; },
        async call(method) {
          if (method === "session.subscribe") return { page: { events, through: events.length, more: false }, busy: false };
          if (method === "session.info") return {};
          if (method === "session.unsubscribe") return {};
          throw new Error(`unexpected request: ${method}`);
        },
      };
      const desk = new Desk(conn);
      desk.sessions.set("clocks", { id: "clocks", repo: "/tmp/clocks", open: true, busy: false });
      const task = new TaskView(conn, desk, () => {});
      document.body.replaceChildren(task.root);
      await task.open("clocks");
      details(task, true);
      const totals = task.el.side.querySelector("[data-totals]");
      out.clocks = {
        model: totals?.querySelector("[data-model]")?.textContent,
        tools: totals?.querySelector("[data-tools]")?.textContent,
        running: totals?.querySelector("[data-running]")?.textContent,
        working: totals?.querySelector("[data-working]")?.textContent,
      };
      task.dispose();
    }

    // The Totals panel's model speed: output tokens over the wall time of
    // the requests that reported tokens — wall_ms where the reply carries
    // it, the records' timestamps where it does not (an older log).
    {
      const { TaskView } = await import("/task.js");
      const { Desk } = await import("/desk.js");
      const listeners = new Set();
      // The log's first record carries the window's high water, so the
      // Context figure has a limit to count against (a seq of 0 is not a
      // record the task keeps).
      const log = [
        { seq: 1, kind: "session.start", payload: { context: { high_water: 774143 } }, ts: "2026-01-01T00:00:00Z" },
        { seq: 2, kind: "user.msg", payload: { text: "Begin" }, ts: "2026-01-01T00:00:00Z" },
        { seq: 3, kind: "llm.req", payload: { model: "m", est_tokens: 100 }, ts: "2026-01-01T00:00:01Z" },
        { seq: 4, kind: "llm.resp", payload: { content: "one", usage: { prompt_tokens: 100, output_tokens: 800, wall_ms: 4000 } }, ts: "2026-01-01T00:00:06Z" },
        { seq: 5, kind: "llm.req", payload: { model: "m", est_tokens: 100 }, ts: "2026-01-01T00:00:07Z" },
        { seq: 6, kind: "llm.resp", payload: { content: "two", usage: { prompt_tokens: 100, output_tokens: 800 } }, ts: "2026-01-01T00:00:08Z" },
        { seq: 7, kind: "tool.call", payload: { id: "t1", name: "fs-read", args: {} }, ts: "2026-01-01T00:00:09Z" },
        { seq: 8, kind: "tool.result", payload: { id: "t1", name: "fs-read", ok: true, value: "x", ms: 500 }, ts: "2026-01-01T00:00:10Z" },
      ];
      // A task that has asked nothing yet; one whose planner is asking, in a
      // context of its own, before the conversation has; and one whose
      // planner asked and folded after the conversation had.
      const fresh = [log[0], log[1]];
      const planning = [
        log[0],
        log[1],
        { seq: 3, kind: "context.narrow", payload: { agent: "planner" }, ts: "2026-01-01T00:00:01Z" },
        { seq: 4, kind: "llm.req", payload: { model: "m", est_tokens: 40 }, ts: "2026-01-01T00:00:01Z" },
      ];
      const folded = [
        ...log.slice(0, 4),
        { seq: 5, kind: "context.narrow", payload: { agent: "planner" }, ts: "2026-01-01T00:00:07Z" },
        { seq: 6, kind: "llm.req", payload: { model: "m", est_tokens: 40 }, ts: "2026-01-01T00:00:07Z" },
        { seq: 7, kind: "llm.resp", payload: { content: "1. a plan", usage: { prompt_tokens: 30, cached_tokens: 20, output_tokens: 10 } }, ts: "2026-01-01T00:00:08Z" },
        { seq: 8, kind: "context.fold", payload: {}, ts: "2026-01-01T00:00:08Z" },
      ];
      const logs = { speed: log, old: log.filter((e) => e.kind !== "session.start"), fresh, planning, folded };
      const conn = {
        live: true,
        methods: new Set(["session.send", "session.abort", "session.answer"]),
        has(method) { return this.methods.has(method); },
        onEvent(fn) { listeners.add(fn); return () => listeners.delete(fn); },
        onResult() { return () => {}; },
        async call(method, params) {
          if (method === "session.subscribe") return {
            page: { events: logs[params.id], through: logs[params.id].at(-1).seq, more: false },
            busy: false,
          };
          if (method === "session.info") return { budgets: { wall_ns: { soft: 8 * 3600e9, hard: 8 * 3600e9 }, tool_calls: { soft: 5000, hard: 5000 }, tokens: { soft: 2000000, hard: 2000000 } } };
          if (method === "session.unsubscribe") return {};
          throw new Error(`unexpected request: ${method}`);
        },
      };
      const desk = new Desk(conn);
      desk.sessions.set("speed", { id: "speed", repo: "/tmp/speed", open: true, busy: false });
      desk.sessions.set("old", { id: "old", repo: "/tmp/old", open: true, busy: false });
      for (const id of ["fresh", "planning", "folded"]) desk.sessions.set(id, { id, repo: `/tmp/${id}`, open: true, busy: false });
      const task = new TaskView(conn, desk, () => {});
      document.body.replaceChildren(task.root);
      await task.open("speed");
      details(task, true);
      const panel = [...task.el.side.querySelectorAll(".panel")].find((p) => p.querySelector("h2")?.childNodes[0].textContent === "Totals");
      const row = (name) => {
        const m = [...(panel?.querySelectorAll(".meter,.kv") || [])].find((n) => n.firstElementChild?.textContent === name || n.querySelector(".meter-head span")?.textContent === name);
        const head = m?.querySelector(".meter-head");
        if (head) return `${head.children[0].textContent} | ${head.children[1].textContent} | meter`;
        const cells = m ? [...m.children].map((c) => c.textContent.trim()) : [];
        return m ? `${cells[0]} | ${cells[1]} | row` : null;
      };
      out.totals = { speed: row("Model speed"), wait: row("Model wait"), tools: row("Tool time") };
      // Only a figure with a limit is a bar, and the bars come first: the
      // plain rows (Model wait, Tool time) follow them, not take turns with
      // them. The provider's own count moved from a reflowing hint line into
      // the Context bar's tooltip.
      const metersNode = task.el.side.querySelector("[data-meters]");
      const figure = (n) => `${n.className.split(" ")[0]}:${n.firstElementChild.firstElementChild?.textContent || n.firstElementChild.textContent}`;
      out.meters = {
        order: [...(metersNode?.children || [])].map(figure),
        context: [...(metersNode?.querySelectorAll(".meter") || [])].find((m) => m.firstElementChild.firstElementChild.textContent === "Context")?.textContent,
      };
      out.context = {
        hint: task.el.side.querySelector("[data-meters] small") ? true : null,
        title: task.el.side.querySelector("[data-meters] .meter[title]")?.title,
      };
      task.dispose();
      // A log that does not give the high water has nothing to count the
      // context against: a row with its estimate, never "/ ~0".
      const older = new TaskView(conn, desk, () => {});
      document.body.replaceChildren(older.root);
      await older.open("old");
      details(older, true);
      const unlimited = [...older.el.side.querySelectorAll("[data-meters] > *")].find((n) => n.textContent.startsWith("Context"));
      out.noHighWater = { class: unlimited?.className, text: unlimited?.textContent };
      older.dispose();
      // The window is known from the start: the bar is there, empty, before
      // any request, and Tokens used with it; while the planner asks in a
      // context of its own, the bar follows it, named; once it folds, the
      // bar is the conversation's again.
      const bars = async (id) => {
        const view = new TaskView(conn, desk, () => {});
        document.body.replaceChildren(view.root);
        await view.open(id);
        details(view, true);
        const found = {};
        for (const m of view.el.side.querySelectorAll("[data-meters] .meter")) {
          const label = m.querySelector(".meter-head span").textContent;
          if (label.startsWith("Context") || label === "Tokens used") found[label.startsWith("Context") ? "context" : "tokens"] = { text: m.textContent, width: m.querySelector(".meter-fill")?.style.width };
        }
        view.dispose();
        return found;
      };
      out.early = { fresh: await bars("fresh"), planning: await bars("planning"), folded: await bars("folded") };
    }
    // The session token cache rate is a raw prompt-token share across
    // turns and models, not a mean of their rates or the discounted budget.
    {
      const { TaskView } = await import("/task.js");
      const { Desk } = await import("/desk.js");
      const listeners = new Set();
      const ev = (seq, kind, payload = {}) => ({ seq, kind, payload, ts: new Date(Date.UTC(2026, 0, 1) + seq * 1000).toISOString() });
      const replies = (...usages) => [ev(1, "user.msg", { text: "Begin" }), ...usages.map((usage, i) => ev(i + 2, "llm.resp", { usage }))];
      const logs = {
        weighted: [
          ev(1, "user.msg", { text: "First turn" }),
          ev(2, "llm.req", { model: "first" }),
          ev(3, "llm.resp", { usage: { prompt_tokens: 100, cached_tokens: 100, output_tokens: 9000 } }),
          ev(4, "turn.end"),
          ev(5, "user.msg", { text: "Second turn" }),
          ev(6, "llm.req", { model: "second" }),
          ev(7, "llm.resp", { usage: { prompt_tokens: 900, cached_tokens: 0, output_tokens: 9000 } }),
        ],
        mixed: replies({ prompt_tokens: 100, cached_tokens: 67 }, { prompt_tokens: 9000 }, undefined, { prompt_tokens: 10000, cached_tokens: 10000, unreported: true }, { prompt_tokens: 10000, cached_tokens: null }),
        zero: replies({ prompt_tokens: 100, cached_tokens: 0, cache_write_tokens: 100 }),
        full: replies({ prompt_tokens: 100, cached_tokens: 100 }),
        unknown: replies({ prompt_tokens: 100 }, { prompt_tokens: 100, cache_write_tokens: 100 }),
        unreported: replies({ prompt_tokens: 100, cached_tokens: 100, unreported: true }),
        noPrompt: replies({ cached_tokens: 80 }, { prompt_tokens: 0, cached_tokens: 0 }),
        missing: replies(undefined),
        fresh: replies(),
        retained: [ev(101, "user.msg", { text: "After truncation" }), ev(102, "llm.resp", { usage: { prompt_tokens: 200, cached_tokens: 100 } })],
      };
      const conn = {
        live: true,
        has() { return false; },
        onEvent(fn) { listeners.add(fn); return () => listeners.delete(fn); },
        onResult() { return () => {}; },
        async call(method, params) {
          if (method === "session.subscribe") return { page: { events: logs[params.id], through: logs[params.id].at(-1).seq, more: false, truncated: params.id === "retained" }, busy: false };
          if (method === "session.info" || method === "session.unsubscribe") return {};
          throw new Error(`unexpected request: ${method}`);
        },
      };
      const desk = new Desk(conn);
      for (const id of Object.keys(logs)) desk.sessions.set(id, { id, repo: `/tmp/${id}`, open: true, busy: false });
      const task = new TaskView(conn, desk, () => {});
      document.body.replaceChildren(task.root);
      const figure = () => {
        // The summary keeps spend, time and context; the cache rate is Totals'.
        details(task, true);
        const panel = task.el.side.querySelector("[data-totals]");
        const row = [...(panel?.querySelectorAll(".kv") || [])].find((n) => n.firstElementChild.textContent === "Token cache rate");
        return { value: row?.lastElementChild.textContent ?? null, title: row?.title, scope: panel?.querySelector("h2").textContent, inSummary: !!task.el.side.querySelector('[data-monitor="cache"]') };
      };
      const rates = {};
      for (const id of Object.keys(logs)) {
        await task.open(id);
        rates[id] = figure();
      }
      await task.open("weighted");
      const response = ev(8, "llm.resp", { usage: { prompt_tokens: 1000, cached_tokens: 1000 } });
      logs.weighted.push(response);
      for (const fn of listeners) fn({ method: "session.event", params: { id: "weighted", ...response } });
      rates.incremental = figure();
      // Reopening reads the recorded usage again, rather than losing the
      // new response or carrying another task's cached aggregation across.
      await task.open("weighted");
      rates.reopened = figure();
      out.sessionCacheRate = rates;
      task.dispose();
    }
    // Long notes must not displace monitoring or navigation. Real events
    // update the summary whether Details is open or closed.
    {
      const { TaskView } = await import("/task.js");
      const { Desk } = await import("/desk.js");
      const listeners = new Set();
      const conn = {
        live: true,
        has() { return false; },
        onEvent(fn) { listeners.add(fn); return () => listeners.delete(fn); },
        onResult() { return () => {}; },
        async call(method) {
          if (method === "session.subscribe") return { page: { events: [], through: 0, more: false }, busy: false };
          if (method === "session.info") return { budgets: { tool_calls: { soft: 80, hard: 80 }, tokens: { soft: 1000, hard: 1000 }, wall_ns: { soft: 60e9, hard: 60e9 }, cost: { soft: 1e6, hard: 1e6 } } };
          if (method === "session.unsubscribe") return {};
          throw new Error(`unexpected request: ${method}`);
        },
      };
      const desk = new Desk(conn);
      desk.sessions.set("monitor", { id: "monitor", repo: "/tmp/monitor", open: true, busy: false });
      const task = new TaskView(conn, desk, () => {});
      task.root.style.height = "680px";
      task.root.style.flexShrink = "0";
      document.body.replaceChildren(task.root);
      await task.open("monitor");
      let seq = 0;
      const emit = (kind, payload) => {
        for (const fn of listeners) fn({ method: "session.event", params: { id: "monitor", seq: ++seq, ts: new Date(Date.now() - 10000 + seq * 1000).toISOString(), kind, payload } });
      };
      const values = () => [...task.el.side.querySelectorAll(".monitor-value")].map((n) => n.textContent);
      const geometry = () => {
        const summary = task.el.side.querySelector(".task-monitor");
        const body = task.el.side.querySelector(".aside-panel");
        return { summary: summary?.getBoundingClientRect().toJSON(), slots: [...summary.querySelectorAll(".monitor-stat")].map((s) => s.getBoundingClientRect().toJSON()), body: body.getBoundingClientRect().toJSON(), scroll: body.scrollTop, overflow: body.scrollHeight > body.clientHeight, sideScroll: task.el.side.scrollTop };
      };
      const initial = values();
      emit("user.msg", { text: "Work through this" });
      task.notes = Array.from({ length: 40 }, (_, i) => `Note ${i + 1}: ${"Detailed explanation. ".repeat(20)}`).join("\n\n");
      details(task, true);
      const before = geometry();
      const body = task.el.side.querySelector(".aside-panel");
      body.scrollTop = 160;
      emit("llm.resp", { content: "Reading" });
      const redrawn = geometry();
      details(task, true);
      emit("session.model", { context: { high_water: 100 } });
      emit("llm.req", { est_tokens: 50 });
      emit("llm.resp", { usage: { prompt_tokens: 900, cached_tokens: 0, output_tokens: 50, cost: 0.42 } });
      emit("tool.call", { id: "call", name: "fs-read", args: { path: "file" } });
      // The model event refreshes session info asynchronously; let that redraw
      // finish before checking that a clock tick keeps the summary nodes.
      await sleep(0);
      const updated = values();
      task.busy = true;
      const oldTime = task.el.side.querySelector('[data-monitor="time"]')?.textContent;
      const tallied = task.tallied;
      const spendNode = task.el.side.querySelector('[data-monitor="spend"]');
      await sleep(1100);
      task.meters();
      const ticked = task.el.side.querySelector('[data-monitor="time"]')?.textContent !== oldTime;
      const reused = task.tallied === tallied && task.el.side.querySelector('[data-monitor="spend"]') === spendNode && spendNode?.textContent.includes("0.42");
      task.busy = false;
      details(task, false);
      const workspace = values();
      details(task, true);
      out.monitor = { initial, before, redrawn, updated, ticked, reused, workspace, returned: geometry(), warning: task.el.side.querySelector(".monitor-warning")?.textContent };
      window.monitorFixture = task;
    }
    {
      const { TaskView } = await import("/task.js");
      const { Desk } = await import("/desk.js");
      const listeners = new Set(), sent = [];
      let snapshot = {
        through: 50, started: true, turns: 8, runs: 2,
        last_turn: { seq: 48, ts: "2026-01-01T00:00:00Z" },
        last_run: { seq: 40, ts: "2026-01-01T00:00:00Z" },
        cost: 1.25, unpriced: 1, estimated: true,
        cache: { prompt: 1000, cached: 750 },
        speed: { out: 100, ms: 2000, replies: 2 },
        judge: { calls: 3, tokens: 12, cost: 0.25, unpriced: 0 },
        clock: { total: 12000, work: 7000, model: 2000, tools: 3000, open: 0, prev: 0, open_model: 0, open_tool: 0 },
        changes: [{ path: "earlier.txt", decision: "allow", detail: "+ earlier change" }],
        attachments: [{ name: "earlier.md", type: "text" }],
      };
      const conn = {
        live: true,
        has: (m) => m === "session.totals",
        onEvent(fn) { listeners.add(fn); return () => listeners.delete(fn); },
        onResult: () => () => {},
        async call(method, params) {
          sent.push({ method, params });
          if (method === "session.totals") return structuredClone(snapshot);
          if (method === "session.subscribe") return { page: { events: [], through: 50, more: false }, pending: [], busy: false };
          if (method === "session.info") return {};
          return {};
        },
      };
      const desk = new Desk(conn);
      desk.sessions.set("indexed", { id: "indexed", repo: "/tmp/indexed", open: true, busy: false });
      const task = new TaskView(conn, desk, () => {});
      document.body.replaceChildren(task.root);
      await task.open("indexed");
      details(task, true);
      const text = () => task.root.querySelector('[data-totals]')?.textContent || "";
      const initial = text();
      details(task, false);
      const changes = task.root.querySelector('.aside-panel').textContent;
      details(task, true);
      snapshot.cost = 2; snapshot.turns = 9; snapshot.through = 51;
      for (const fn of listeners) fn({ method: "session.event", params: { id: "indexed", seq: 51, kind: "turn.end", payload: { outcome: "completed" } } });
      await sleep(100);
      const updated = text();
      // A pending response from the previous task must not change this one.
      let release;
      const call = conn.call;
      conn.call = (m, p) => m === "session.totals" && p.id === "indexed" ? new Promise((r) => release = r) : call(m, p);
      const stale = task.loadTotals?.() || Promise.resolve();
      desk.sessions.set("new-indexed", { id: "new-indexed", repo: "/tmp/new", open: true, busy: false });
      snapshot.cost = 4; snapshot.turns = 1;
      await task.open("new-indexed");
      release?.({ ...snapshot, cost: 99 });
      await stale;
      out.indexedTotals = { initial, changes, updated, stale: task.totalSnapshot?.cost, requests: sent.filter((s) => s.method === "session.totals").length };
      task.dispose();
    }
    {
      const { TaskView } = await import("/task.js");
      const { Desk } = await import("/desk.js");
      const requests = [];
      let listFailures = 1, readFailures = 1, release;
      const conn = {
        live: true, has: (m) => m === "log.runs", onEvent: () => () => {}, onResult: () => () => {},
        async call(method, params) {
          requests.push({ method, ...params });
          if (method === "session.subscribe") return { page: { events: [{ seq: 101, kind: "user.msg", payload: { text: params.id } }], through: 110, more: false, run: { seq: 100 }, earlier: true }, busy: false, pending: [] };
          if (method === "session.info") return {};
          if (method === "log.runs") {
            if (listFailures-- > 0) throw new Error("temporary preview failure");
            return { runs: [{ seq: 50, through: 99, ts: "2026-01-01T00:00:00Z", reply: "old preview" }], before: 50, more: false };
          }
          if (method === "log.read") {
            if (readFailures-- > 0) throw new Error("temporary run failure");
            return new Promise((r) => release = r);
          }
          return {};
        },
      };
      const desk = new Desk(conn);
      for (const id of ["history-first", "history-next"]) desk.sessions.set(id, { id, repo: "/tmp/history", open: true, busy: false });
      const task = new TaskView(conn, desk, () => {});
      document.body.replaceChildren(task.root);
      await task.open("history-first");
      await task.loadEarlierRuns();
      const retryPage = !task.historyControl.disabled && task.root.querySelectorAll('.earlier-run').length === 0 && !task.failed;
      await task.loadEarlierRuns();
      const detail = task.root.querySelector('.earlier-run');
      detail.open = true;
      await sleep(20);
      const retry = detail.querySelector('button');
      const retryRun = !retry.hidden && detail.textContent.includes("temporary run failure") && !task.failed;
      retry.click(); await sleep(20);
      await task.open("history-next");
      release({ events: [{ seq: 51, kind: "user.msg", payload: { text: "STALE HISTORY" } }], next: 99, through: 99, more: false });
      await sleep(20);
      out.runHistoryFailures = { retryPage, retryRun, stale: !task.root.textContent.includes("STALE HISTORY") && task.item.id === "history-next" && !task.seen.has(51), latest: requests.filter((r) => r.method === "session.subscribe").every((r) => r.latest_run), bounds: requests.filter((r) => r.method === "log.read").every((r) => r.after === 49 && r.through === 99) };
      task.dispose();
    }
    {
      // An idle report between turns does not say the daemon's queue is
      // empty. Deliver one through the real event listener while two
      // messages are held; only a later queue or close event may change them.
      const { TaskView } = await import("/task.js");
      const { Desk } = await import("/desk.js");
      const listeners = new Set();
      const conn = {
        live: true,
        methods: new Set(["session.send", "session.abort", "session.answer"]),
        has(method) { return this.methods.has(method); },
        onEvent(fn) { listeners.add(fn); return () => listeners.delete(fn); },
        onResult() { return () => {}; },
        async call(method) {
          if (method === "session.subscribe") return { page: { events: [], through: 0, more: false }, busy: true, pending: [] };
          if (method === "session.info" || method === "session.unsubscribe") return {};
          throw new Error(`unexpected request: ${method}`);
        },
      };
      const desk = new Desk(conn);
      desk.sessions.set("queued-idle", { id: "queued-idle", repo: "/tmp/queued-idle", open: true, busy: true });
      const task = new TaskView(conn, desk, () => {});
      document.body.replaceChildren(task.root);
      await task.open("queued-idle");
      const emit = (kind, payload = {}) => {
        for (const fn of listeners) fn({ method: "session.event", params: { id: "queued-idle", kind, payload } });
      };
      const state = () => ({
        held: [...task.held],
        listed: [...task.el.held.querySelectorAll(".you-text")].map((node) => node.textContent),
        visible: !task.el.held.hidden,
      });
      emit("queue", { revision: 1, messages: ["first queued", "second queued"] });
      const before = state();
      emit("status", { State: "idle" });
      const after = state();
      emit("session.closed");
      const closed = state();
      out.queuedIdle = { before, after, closed };
      task.dispose();
    }
    document.body.replaceChildren(window.monitorFixture.root);
    return out;
  });
  await page.setViewportSize({ width: 390, height: 844 });
  results.monitor.mobile = await page.evaluate(() => {
    const task = window.monitorFixture;
    const body = task.el.side.querySelector(".aside-panel");
    const summary = task.el.side.querySelector(".aside-details > summary");
    const result = { overflow: getComputedStyle(body).overflowY, detailsHeight: summary.getBoundingClientRect().height, monitor: task.el.side.querySelector(".task-monitor").getBoundingClientRect().toJSON(), body: body.getBoundingClientRect().toJSON(), width: task.el.side.getBoundingClientRect().width, sideways: document.documentElement.scrollWidth > window.innerWidth };
    task.dispose();
    delete window.monitorFixture;
    return result;
  });
  console.log(JSON.stringify(results, null, 1));
  const fail = [];
  const want = (ok, what) => ok || fail.push(what);
  const queued = results.queuedIdle;
  const two = "first queued|second queued";
  want(queued.before.held.join("|") === two && queued.before.listed.join("|") === two && queued.before.visible, `the queue event lists both held messages: ${JSON.stringify(queued.before)}`);
  want(queued.after.held.join("|") === two && queued.after.listed.join("|") === two && queued.after.visible, `status idle clears messages still queued: ${JSON.stringify(queued.after)}`);
  want(queued.closed.held.length === 0 && queued.closed.listed.length === 0 && !queued.closed.visible, `session.closed no longer clears the queue: ${JSON.stringify(queued.closed)}`);
  const replay = results.newerSessionReplayLoadsHistoryAndStatistics;
  for (const [state, r] of [["open", replay.open], ["closed", replay.closed]]) {
    want(r.loaded && !r.failed && r.completed, `newerSessionReplayLoadsHistoryAndStatistics ${state}: replay reaches completion: ${JSON.stringify(r)}`);
    want(r.commands.join(";") === replay.commands.join(";"), `newerSessionReplayLoadsHistoryAndStatistics ${state}: nested commands retained on read rows: ${JSON.stringify(r.commands)}`);
    want(r.decisions[0]?.includes("standing approval") && r.decisions[1]?.includes("you allowed once"), `newerSessionReplayLoadsHistoryAndStatistics ${state}: approval receipts retained: ${JSON.stringify(r.decisions)}`);
    want(r.rows["Total spend"] === "$0.080" && r.rows["Total running time"] === "11 s" && r.rows["Total working time"] === "10 s" && r.rows["Model wait"] === "2.0 s" && r.rows["Tool time"] === "3.0 s" && r.rows["Model speed"] === "100.0 tok/s · 2 requests" && r.rows["Token cache rate"] === "25%", `newerSessionReplayLoadsHistoryAndStatistics ${state}: independently calculated Statistics: ${JSON.stringify(r.rows)}`);
    want(r.requests.length === 2 && r.requests[0].method === (state === "open" ? "session.subscribe" : "log.read") && r.requests[1].method === "log.read" && r.requests[1].params.after === 5 && r.requests[1].params.through === 12, `newerSessionReplayLoadsHistoryAndStatistics ${state}: fixed watermark paging: ${JSON.stringify(r.requests)}`);
  }
  want(replay.empty.loaded && !replay.empty.failed && replay.empty.empty.startsWith("No files changed yet.") && Object.keys(replay.empty.rows).length === 0, `newerSessionReplayLoadsHistoryAndStatistics: genuinely empty history stays empty: ${JSON.stringify(replay.empty)}`);
  const browserLines = results.browserEgress;
  want(browserLines.length === 2 && browserLines[0] === "audit bad | The browser was refused tracker.example.net:443 | tracker.example.net:443 is not on the sites the browser may reach" && browserLines[1].startsWith("audit bad | The browser: 7 more requests and connections were not recorded"), `the browser's refused page request and the count left out are lines, its proxy's connections are not: ${JSON.stringify(browserLines)}`);
  const undo = results.undoTurn;
  want(undo.first === "Undo this turn" && undo.asked.startsWith("Put the folder back as it was before this message?") && undo.afterCancel === "Undo this turn" && JSON.stringify(undo.undone) === "[5]" && undo.plain === 0, `a kept turn offers its undo in two steps, and a transcript with no undo offers none: ${JSON.stringify(undo)}`);
  const boxLines = results.boxEgress;
  want(boxLines.length === 3 && boxLines[0].startsWith("audit  | The work box reached proxy.golang.org:443") && boxLines[1] === "audit bad | The work box was refused paste.example.net:443 | paste.example.net was refused by the person for this task" && boxLines[2].startsWith("audit bad | The work box: 3 more connections were not recorded"), `the work box's first connection to a host, a refused host and the count left out are lines: ${JSON.stringify(boxLines)}`);
  const build = results.indexBuild;
  want(build.args === "“binding check” in the repository" && build.decision === "" && build.line === "Index updated: read 2 files · left out by the guard: key.txt, vault.txt · holds 2 files · 1.2 s" && build.what === "searched once", `an index build's reads do not mark the search, and its line is under it: ${JSON.stringify(build)}`);
  const batch = results.concurrentReads;
  want(batch.rows === 3 && batch.before.every((x) => x === "…") && batch.middle[0].includes("3 ms") && batch.middle[1].includes("4 ms") && batch.middle[2] === "…" && batch.after[2].startsWith("failed") && batch.after.every((x) => x !== "…"), `a batch of reads: each result fills its own call's row, in the order of the calls: ${JSON.stringify(batch)}`);
  want(batch.alone === 0 && batch.results[0].includes("127.0.0.1") && batch.results[1].includes("b.go") && batch.results[2].includes("no such file"), `a batch of reads: no result stands alone, and each is in its call: ${JSON.stringify(batch)}`);
  want(batch.decisions[0] === "you allowed once" && batch.decisions[1] === "" && batch.decisions[2] === "", `a batch of reads: a decision goes to the call of the tool it names: ${JSON.stringify(batch.decisions)}`);
  const repeated = results.readWrapperRepeatedDecisions;
  want(!results.readWrapperDecisionError && repeated.nodes === 1 && repeated.command === 'shell-exec ("git" ("log" "--oneline" "-5"))' && repeated.active.includes(repeated.command) && repeated.finished, `read wrapper repeated decisions update one node and clear activity after result: ${JSON.stringify(repeated)}`);
  const delivered = results.newerSessionLiveAndReopenedStatisticsAgree;
  for (const [state, r] of Object.entries(delivered)) {
    for (const view of [r, r.reopened, r.closed]) {
      want(view.loaded && !view.failed && view.errors.length === 0 && view.completed && JSON.stringify(view.rows) === JSON.stringify(replay.open.rows), `newerSessionLiveAndReopenedStatisticsAgree ${state}: live/queued, reopened and saved Statistics agree: ${JSON.stringify(view)}`);
      want(view.commands.join(";") === replay.commands.join(";") && view.decisions.join(";") === replay.open.decisions.join(";"), `newerSessionLiveAndReopenedStatisticsAgree ${state}: duplicate delivery retains one call and its receipt: ${JSON.stringify(view)}`);
    }
  }
  want(Object.values(results.runningCommand).every(Boolean), `running command is visible through wrapping, waiting and completion: ${JSON.stringify(results.runningCommand)}`);
  const ac = results.activityCollapsePreservesContent;
  want(ac.initial.folds === 1 && ac.initial.agents === 1 && ac.initial.closed && ac.initial.hidden && ac.initial.rows.join() === "activity-fold" && ac.initial.kept, `activityCollapsePreservesContent: screenshot activity folds into one closed row: ${JSON.stringify(ac.initial)}`);
  want(ac.expanded && ac.harnessVisible && ac.live && ac.collapsedLive, `activityCollapsePreservesContent: expansion and live updates retain content and choice: ${JSON.stringify(ac)}`);
  want(ac.streamingVisible && ac.replyVisible && ac.separated && ac.boundary && ac.reset, `activityCollapsePreservesContent: replies, boundaries and reset: ${JSON.stringify(ac)}`);
  const fx = results.foldExceptions;
  want(fx.command.open === false && fx.command.failed === "1 failed" && !fx.command.what.includes("failed") && fx.command.run && fx.command.call, `a failed command is counted on the closed row, its run open inside: ${JSON.stringify(fx.command)}`);
  want(fx.readFailure.open === false && fx.readFailure.failed === "1 failed", `a failed read is counted on the closed row: ${JSON.stringify(fx.readFailure)}`);
  want(fx.write.open === false && fx.write.failed === "1 failed" && fx.write.group, `a failed write is counted on the closed row, its group open inside: ${JSON.stringify(fx.write)}`);
  want(fx.other.open === false && fx.other.failed === "1 failed", `a failed call is counted on the closed row: ${JSON.stringify(fx.other)}`);
  want(fx.asking.open === false && fx.asking.what.includes("Waiting for your answer") && fx.answered.open === false && fx.answered.failed === "", `a question leaves the row closed, before and after the answer: ${JSON.stringify({ asking: fx.asking, answered: fx.answered })}`);
  want(fx.audit && fx.stopped, `an error and a stop at a limit stay outside the row: ${JSON.stringify(fx)}`);
  want(fx.budgetSaid.rows.join(";") === "Dimension|Limit;tool_calls|40;wall|no limit;spend (whole task)|$2.50" && fx.budgetSaid.old.join() === "#2 · turn.checkpoint" && fx.budgetSaid.ended, `Details › Budget: each limit once, and an older log's question: ${JSON.stringify(fx.budgetSaid)}`);
  want(fx.whereSaid.shown && fx.whereSaid.absent, `a stopped turn says where it stopped, in view, and one with no where says nothing: ${JSON.stringify(fx.whereSaid)}`);
  want(fx.skipped.failed === "" && fx.skipped.outside === 0 && fx.skipped.bad === 0 && fx.skipped.notes.join("; ") === "2 calls skipped: this agent is out of rounds | fs-read\nfs-find; fs-edit skipped: an earlier call in this batch failed | fs-edit", `skipped calls are notes behind the row, said with their reason and not a failure, those in a row for one reason as one note: ${JSON.stringify(fx.skipped)}`);
  want(fx.stray.outside === 1 && fx.stray.summary === "fs-read failed", `a result without its call that failed is still said outside the row: ${JSON.stringify(fx.stray)}`);
  want(fx.worktree.leftOut && !fx.worktree.clean, `files left out of a worktree are said outside the row, a clean worktree inside it: ${JSON.stringify(fx.worktree)}`);
  want(results.order.join() === "reads,commands,reads,commands", `order: ${results.order}`);
  const cb = results.clubbed;
  want(cb.shape.join() === "prose:Making the c,writes,usage" && cb.header === "2 files" && cb.closed === true, `writes and their narration fold: ${JSON.stringify(cb)}`);
  want(cb.body.join() === "step,detail,prose:Now the CSS:,step,detail,prose:And the comment:,step,detail", `narration in order inside the group: ${JSON.stringify(cb.body)}`);
  const th = results.thoughts;
  want(th.body.join() === "thinking:T1,step:a.go,thinking:T2,step:b.go,prose:Now the CSS.,thinking:T3,step:c.css" && th.shape.join() === "writes,usage" && th.folds === 1, `thoughts between writes stay in order inside the group: ${JSON.stringify(th)}`);
  const k = results.kept;
  want(k.paragraph.join() === "prose:First.,writes,prose:A paragraph,writes", `a paragraph ends the group: ${JSON.stringify(k.paragraph)}`);
  want(k.thenCommand.join() === "writes,prose:Now the test,commands", `the words before a command stay before it: ${JSON.stringify(k.thenCommand)}`);
  want(k.commands.join() === "prose:Run one.,commands,prose:Run two.,commands", `replies and commands keep their order: ${JSON.stringify(k.commands)}`);
  want(k.reads.join() === "prose:Look at a.,reads,prose:Look at b.,reads", `replies and reads keep their order: ${JSON.stringify(k.reads)}`);
  const mk = results.marks;
  want(mk.count === 1 && mk.summary === "Steps 1, 2 of 5 marked done · Step 3 of 5 marked skipped" && mk.notes === "1. wrote files\n3. not needed", `marks join: ${JSON.stringify(mk)}`);
  want(mk.failed.open === true && mk.failed.header === "2 files · 1 failed", `a failed write opens its group: ${JSON.stringify(mk.failed)}`);
  want(results.consecutive.runs === 1 && results.consecutive.rows === 2 && results.consecutive.header === "Ran 2 commands | in 1.6 s", `consecutive: ${JSON.stringify(results.consecutive)}`);
  const r = results.running;
  want(/^Running a command \| 0\.\d s$/.test(r.first) && /^Running a command \| 1\.\d s$/.test(r.later), `running counts up: ${r.first} then ${r.later}`);
  want(r.finished === "Ran 1 command | in 1.5 s" && r.still === r.finished && r.clock === null, `running stops: ${JSON.stringify(r)}`);
  const w = results.waiting;
  want(w.waiting === "Ran 1 command, waiting for your answer | " && w.row === "waiting for your answer", `waiting: ${JSON.stringify(w)}`);
  want(/^Ran 1 command, running another \| \d\.\d s$/.test(w.answered), `answered: ${w.answered}`);
  const f = results.failed;
  want(f.failed.header === "Ran 1 command | in 0.3 s · 1 failed" && f.failed.run && f.failed.row, `failed: ${JSON.stringify(f.failed)}`);
  want(f.refused.header === "Ran 1 command | in 0.0 s · 1 failed" && f.refused.run && f.refused.row, `refused: ${JSON.stringify(f.refused)}`);
  want(results.left.clock === null, `the clock outlived its transcript: ${JSON.stringify(results.left)}`);
  const l = results.longCommand;
  want(l.status === "exit 1 · 1.2 s · allowed: don't ask", `long command status: ${JSON.stringify(l)}`);
  want(l.nameClipped && l.nameInside && l.statInside && l.scroll, `long command stays inside its card: ${JSON.stringify(l)}`);
  want(results.gauge.before === 61440 && results.gauge.after === 86016 && results.gauge.est === 4100, `gauge across a switch: ${JSON.stringify(results.gauge)}`);
  want(results.speed.line === "200 → 1,600 tokens over 2 requests · largest prompt 100 · 320.0 tok/s" && !results.speed.old.includes("tok/s"), `reply speed: ${JSON.stringify(results.speed)}`);
  const s = results.streaming;
  want(s.burst.beforeFrame === "Start: " && s.burst.text === "Start: " + "x".repeat(40) && s.burst.updates === 1 && s.burst.sameHead && s.burst.samePanel, `stream burst: ${JSON.stringify(s.burst)}`);
  want(s.thoughts[0].text === "hidden:thought " && !s.thoughts[0].visible && s.thoughts[1].text === "hidden:thought shown:thought " && s.thoughts[1].visible, `streamed thinking setting: ${JSON.stringify(s.thoughts)}`);
  want(s.followed && s.stayed, `stream scrolling: followed=${s.followed}, stayed=${s.stayed}`);
  want(s.final.prose.join() === "Finished reply" && s.final.thinking === "Finished thought" && s.final.streams === 0 && JSON.stringify(s.final) === JSON.stringify(s.afterFinalFrame), `final reply after queued fragments: ${JSON.stringify(s.final)}, later ${JSON.stringify(s.afterFinalFrame)}`);
  want(s.promptOrder, "a question overtook its queued text or enabled sending");
  want(s.unchangedAway && s.caughtUp, `parked stream: unchanged=${s.unchangedAway}, caught up=${s.caughtUp}`);
  want(s.reloaded && s.disposed, `queued streams outlived reload or disposal: ${JSON.stringify(s)}`);
  want(s.closed && s.closedOnce, "session closure lost or duplicated its queued text, or left the reply enabled");
  const cache = results.sessionCacheRate;
  for (const [id, rate] of Object.entries(cache)) {
    want(!rate.inSummary, `the cache rate is under Details, not in the summary, for ${id}`);
    want(/share of raw prompt tokens/.test(rate.title) && /not the share of requests hitting cache/.test(rate.title) && /unreported usage/.test(rate.title), `Totals' cache rate explains its denominator for ${id}: ${rate.title}`);
  }
  want(/from the log that remains/.test(cache.retained.scope), `Totals identifies truncated history: ${cache.retained.scope}`);
  want(cache.weighted.value === "10%", `session token cache rate: token-weighted across turns and models, without output or budget discounts: ${JSON.stringify(cache.weighted)}`);
  want(cache.mixed.value === "67%", `session token cache rate: unknown and unreported replies excluded, percentage rounded: ${JSON.stringify(cache.mixed)}`);
  want(cache.zero.value === "0%" && cache.full.value === "100%", `session token cache rate: reported zero (cache writes are not reads) and full cache: ${JSON.stringify({ zero: cache.zero, full: cache.full })}`);
  for (const id of ["unknown", "unreported", "noPrompt", "missing", "fresh"]) want(cache[id].value === "unknown", `session token cache rate: ${id} has no usable denominator: ${JSON.stringify(cache[id])}`);
  want(cache.incremental.value === "55%" && cache.reopened.value === "55%", `session token cache rate: live recorded reply and reopening update the totals: ${JSON.stringify({ incremental: cache.incremental, reopened: cache.reopened })}`);
  want(cache.retained.value === "50%" && cache.retained.scope === "Totalsfrom the log that remains", `session token cache rate: retained history scope: ${JSON.stringify(cache.retained)}`);
  want(/raw prompt tokens/.test(cache.weighted.title) && /not the share of requests/.test(cache.weighted.title) && /unreported usage/.test(cache.weighted.title), `session token cache rate: tooltip explains the denominator and unknown usage: ${JSON.stringify(cache.weighted)}`);
  want(results.totals.speed === "Model speed | 320.0 tok/s · 2 requests | row" && results.totals.wait?.endsWith("| row") && results.totals.tools?.endsWith("| row"), `totals speed: ${JSON.stringify(results.totals)}`);
  want(results.meters.order.join() === "meter:Time,meter:Tool calls,meter:Tokens used,meter:Context,kv:Model wait,kv:Tool time", `this turn: bars first, then rows: ${JSON.stringify(results.meters.order)}`);
  want(results.meters.context === "Context~100 / ~774,143", `the context against the high water: ${results.meters.context}`);
  want(results.context.hint === null && /the provider counted 100 tokens/.test(results.context.title || ""), `context hint: ${JSON.stringify(results.context)}`);
  want(results.noHighWater.class === "kv" && results.noHighWater.text === "Context~100", `context without a high water: ${JSON.stringify(results.noHighWater)}`);
  const early = results.early;
  want(early.fresh.context?.text === "Context— / ~774,143" && early.fresh.context?.width === "0%", `context before any request: ${JSON.stringify(early.fresh)}`);
  want(early.fresh.tokens?.text === "Tokens used0 / 2,000,000", `tokens used before any reply: ${JSON.stringify(early.fresh)}`);
  want(early.planning.context?.text === "Context · planner~40 / ~774,143", `context while the planner asks: ${JSON.stringify(early.planning)}`);
  want(early.folded.context?.text === "Context~100 / ~774,143", `context once the planner folded: ${JSON.stringify(early.folded)}`);
  // Tokens used is every request's prompt and reply, a cached prompt token
  // a tenth: 100 + 800, then 30 - 20 + 20 / 10 + 10.
  want(early.folded.tokens?.text === "Tokens used922 / 2,000,000", `tokens used counts prompts, replies and cached tokens at a tenth: ${JSON.stringify(early.folded)}`);
  const m = results.monitor;
  want(m.initial.join() === "—,—,—", `monitor reserves three slots: spend, time and context: ${JSON.stringify(m.initial)}`);
  want(m.before.overflow && m.before.summary?.bottom <= m.before.body.top, `the monitor sits over the scrollable details: ${JSON.stringify(m.before)}`);
  want(m.redrawn.scroll === 160 && m.redrawn.sideScroll === 0 && m.redrawn.summary.top === m.before.summary.top, `redraw keeps content scroll and the monitor in place: ${JSON.stringify(m.redrawn)}`);
  want(m.before.slots.length === 3 && m.before.slots.every((s) => s.top >= m.before.summary.top && s.bottom <= m.before.summary.bottom && s.left >= m.before.summary.left && s.right <= m.before.summary.right), "all three monitoring slots stay inside the summary");
  want(m.updated[0]?.includes("0.42") && m.updated[2] === "50%" && m.ticked && m.reused, `summary updates on events and clock ticks: ${JSON.stringify(m)}`);
  want(m.workspace.join() === m.updated.join() || (m.workspace[0] === m.updated[0] && m.workspace[2] === m.updated[2]), "summary stays with Details closed");
  want(m.warning?.includes("Tokens"), `warns about near token limit: ${JSON.stringify(m.returned)} ${m.warning}`);
  want(m.mobile.overflow === "visible" && m.mobile.monitor.bottom <= m.mobile.body.top && m.mobile.detailsHeight >= 44 && m.mobile.width <= 390 && !m.mobile.sideways, `phone stacks content without nested scrolling: ${JSON.stringify(m.mobile)}`);
  const ip = results.inlinePlan;
  want(ip.loaded?.last && !ip.loaded.inSide && ip.loaded.head === "Planscored 0.90 by the judge" && ip.loaded.items.join() === "next fold alt,,", `the plan pinned under a loaded conversation: ${JSON.stringify(ip.loaded)}`);
  want(ip.afterReply?.last && ip.afterReply.spinning === "plan-spin", `the plan stays last as the reply grows, its step spinning: ${JSON.stringify(ip.afterReply)}`);
  want(ip.marked?.head.startsWith("Plan1 of 3 done") && ip.marked.items.join() === "done fold alt open,next,", `a mark ticks its step and moves the spinner: ${JSON.stringify(ip.marked)}`);
  want(ip.keptOpen, "an opened step stays open when a mark redraws the plan");
  want(ip.withCard.before && ip.withCard.last, `a request card goes under the plan: ${JSON.stringify(ip.withCard)}`);
  want(ip.idle?.last && ip.idle.spinning === "none" && ip.idle.items[1] === "next", `between responses the next step is still: ${JSON.stringify(ip.idle)}`);
  want(ip.attached.merged && !ip.attached.stray, `files attached under the plan go with the message: ${JSON.stringify(ip.attached)}`);
  want(ip.newAsk === null && ip.proceed === null, `a new ask with no plan shows none: ${JSON.stringify([ip.newAsk, ip.proceed])}`);
  const tb = results.tabs;
  want(tb.tabs === 0 && tb.said === "No files changed yet." && !tb.closed[0] && tb.closed[1].length === 0, `the side panel says what changed, over Details closed: ${JSON.stringify(tb)}`);
  want(tb.opened.open && tb.opened.shown.join() === "This turn,Totals,Workspace,Records" && tb.opened.focused === "Details", `Details opened from the keyboard: ${JSON.stringify(tb.opened)}`);
  want(tb.afterEvent.open && tb.afterEvent.focused === "Details" && tb.afterEvent.said === "No files changed yet.", `Details kept through an event's redraw: ${JSON.stringify(tb.afterEvent)}`);
  want(tb.recordLinks.join() === "Log,Plan record,Budget,Policy,Tools", `Records' entries: ${JSON.stringify(tb.recordLinks)}`);
  want(tb.notes.includes("What nodwyn knows here") && tb.notes.at(-1) === "Records", `the notes are under Details: ${JSON.stringify(tb.notes)}`);
  want(tb.pressed.every(Boolean), `an event redraws the panel after a press, not during it: ${JSON.stringify(tb.pressed)}`);
  want(tb.kept, "Details closes when another task is shown");
  want(Object.values(tb.inspector).every(Boolean), `change inspector states and stale replies: ${JSON.stringify(tb.inspector)}`);
  want(Object.values(results.runHistoryFailures).every(Boolean), `history retry and task-switch states: ${JSON.stringify(results.runHistoryFailures)}`);
  const indexed = results.indexedTotals;
  want(indexed.initial.includes("Turns8") && indexed.initial.includes("Runs2") && indexed.initial.includes("12 s") && indexed.initial.includes("50.0 tok/s") && indexed.initial.includes("Token cache rate75%"), `indexed totals without their conversation: ${JSON.stringify(indexed)}`);
  want(indexed.changes.includes("earlier.txt") && indexed.changes.includes("earlier.md"), `indexed Changes without old events: ${JSON.stringify(indexed)}`);
  want(indexed.updated.includes("Turns9") && indexed.updated.includes("2.00") && indexed.requests >= 3 && indexed.stale === 4, `live indexed totals and stale replies: ${JSON.stringify(indexed)}`);
  const c = results.clocks;
  want(c.model === "5.0 s" && c.tools === "0.0 s", `the clocks count only answered pairs: ${JSON.stringify(c)}`);
  want(c.running === "12 s" && c.working === "12 s", `running and working stay at the turns' own spans: ${JSON.stringify(c)}`);
  // A reply of thousands of ">" (a model stuck repeating, or a reply written
  // to do this) overflowed the markdown reader's stack, and the task could
  // not be drawn again. It draws, nested no deeper than the reader's cap,
  // and what follows it draws too.
  const hostile = await page.evaluate(async () => {
    const { Transcript } = await import("/transcript.js");
    const root = document.createElement("div");
    document.body.replaceChildren(root);
    const t = new Transcript(root);
    let error = "";
    try {
      t.render({ kind: "user.msg", payload: { text: "Go" } });
      t.render({ kind: "llm.resp", payload: { content: ">".repeat(6000) + " hi", usage: { prompt_tokens: 1, output_tokens: 1 } } });
      t.render({ kind: "llm.resp", payload: { content: "After it.", usage: { prompt_tokens: 1, output_tokens: 1 } } });
    } catch (err) {
      error = String(err);
    }
    let depth = 0;
    for (let q = root.querySelector("blockquote"); q; q = q.querySelector(":scope > blockquote")) depth++;
    // 45 KB of backtick runs of growing length, none closed: it took the
    // markdown reader half a minute.
    let runs = "";
    for (let k = 1; runs.length < 45000; k++) runs += "`".repeat(k) + "a";
    const started = performance.now();
    t.render({ kind: "llm.resp", payload: { content: runs, usage: { prompt_tokens: 1, output_tokens: 1 } } });
    const backticksMs = performance.now() - started;
    return { error, depth, after: root.textContent.includes("After it."), backticksMs };
  });
  want(!hostile.error && hostile.depth > 0 && hostile.depth <= 9 && hostile.after, `a reply of 6000 ">" draws: ${JSON.stringify(hostile)}`);
  want(hostile.backticksMs < 1000, `a reply of 45 KB of backtick runs draws in under a second: ${Math.round(hostile.backticksMs)} ms`);
  // Render real reply events through the console's transcript, including
  // accumulation, a reported zero overriding estimates, and a new turn.
  const cacheUsage = await page.evaluate(async () => {
    const { Transcript } = await import("/transcript.js");
    const root = document.createElement("div");
    document.body.replaceChildren(root);
    const t = new Transcript(root);
    const reply = (usage) => t.render({ kind: "llm.resp", payload: { content: "ok", usage } });
    const usage = () => [...root.querySelectorAll(".usage")].at(-1)?.textContent || "";
    t.render({ kind: "user.msg", payload: { text: "Go" } });
    reply({ prompt_tokens: 1000, output_tokens: 2, estimated_cached_tokens: 600 });
    const estimated = usage();
    reply({ prompt_tokens: 3000, output_tokens: 2, estimated_cached_tokens: 1200 });
    const weighted = usage();
    reply({ prompt_tokens: 1000, output_tokens: 2, cached_tokens: 0, estimated_cached_tokens: 800 });
    const zero = usage();
    reply({ prompt_tokens: 1000, output_tokens: 2, cached_tokens: 800 });
    const reported = usage();
    t.render({ kind: "user.msg", payload: { text: "Again" } });
    reply({ prompt_tokens: 1000, output_tokens: 2 });
    const unknown = usage();
    t.end();
    return { estimated, weighted, zero, reported, unknown };
  });
  want(cacheUsage.estimated.includes("≈60% cached"), `estimated usage renders: ${cacheUsage.estimated}`);
  want(cacheUsage.weighted.includes("≈45% cached"), `estimated usage is token-weighted: ${cacheUsage.weighted}`);
  want(cacheUsage.zero.includes("0% cached") && !cacheUsage.zero.includes("≈"), `reported zero wins: ${cacheUsage.zero}`);
  want(cacheUsage.reported.includes("40% cached") && !cacheUsage.reported.includes("≈"), `reported usage wins: ${cacheUsage.reported}`);
  want(!cacheUsage.unknown.includes("cached"), `a new turn leaves unknown cache usage out: ${cacheUsage.unknown}`);
  // The planner's reply, its plan in Scheme forms, is folded under Activity
  // as it streams and once recorded, and nothing of it is prose in the
  // turn; a reply after its context folds is the model's to the person again.
  const planner = await page.evaluate(async () => {
    const { Transcript } = await import("/transcript.js");
    const root = document.createElement("div");
    document.body.replaceChildren(root);
    const t = new Transcript(root);
    const plan = '(change "src/flags.py" "parse_flags" "accept --verbose")\n(test "tests/test_flags.py" "test_verbose" "--verbose sets verbose")\n(check "pytest")';
    const prose = () => [...root.querySelectorAll(".turn.agent > .prose")].map((el) => el.textContent).join("|");
    const notes = () => [...root.querySelectorAll(".activity-fold-body > .audit > summary")].map((el) => el.textContent);
    t.render({ kind: "user.msg", payload: { text: "Add --verbose" } });
    t.render({ kind: "context.narrow", payload: { agent: "planner", system: "Plan." } });
    t.render({ kind: "stream.text", payload: { text: plan.slice(0, 20) } });
    const streaming = { prose: prose(), notes: notes(), open: root.querySelector(".activity-fold").open };
    t.render({ kind: "llm.resp", payload: { content: plan, usage: { prompt_tokens: 10, output_tokens: 5 } } });
    const aside = root.querySelector(".audit.aside");
    const folded = { prose: prose(), notes: notes(), source: aside?.querySelector("pre")?.textContent, open: aside?.open, replying: root.querySelectorAll(".audit").length };
    t.render({ kind: "context.fold", payload: {} });
    t.render({ kind: "gate.plan", payload: { noul: "plan", plan: "1. Change: src/flags.py parse_flags — accept --verbose." } });
    t.render({ kind: "llm.resp", payload: { content: "Done: --verbose is accepted." } });
    const after = { prose: prose(), asides: root.querySelectorAll(".audit.aside").length };
    t.end();
    return { streaming, folded, after };
  });
  want(planner.streaming.prose === "" && planner.streaming.notes.includes("Planner is replying…") && !planner.streaming.open, `the planner's reply streams behind Activity: ${JSON.stringify(planner.streaming)}`);
  want(planner.folded.prose === "" && planner.folded.notes.includes("Planner replied in Scheme · 3 lines") && !planner.folded.notes.includes("Planner is replying…") && planner.folded.source?.startsWith('(change "src/flags.py"') && !planner.folded.open, `the planner's plan in Scheme is one folded row: ${JSON.stringify(planner.folded)}`);
  want(planner.after.prose === "Done: --verbose is accepted." && planner.after.asides === 1, `a reply after the planner's context folds is prose: ${JSON.stringify(planner.after)}`);
  // A run's time and turn limits are independent and optional. Draw the
  // same state on Home, in the sidebar and in the task heading: absent
  // limits must not look exhausted, and real expired deadlines still do.
  const runLimits = await page.evaluate(async () => {
    const { Desk } = await import("/desk.js");
    const { renderHome } = await import("/home.js");
    const { renderSidebar } = await import("/sidebar.js");
    const { TaskView } = await import("/task.js");
    const conn = { live: true, has: () => false, onEvent: () => {}, onResult: () => {} };
    const future = new Date(Date.now() + 3600000).toISOString();
    const past = new Date(Date.now() - 3600000).toISOString();
    const cases = {
      unlimited: { max_turns: 0, deadline: "0001-01-01T00:00:00Z" },
      omitted: {},
      turns: { max_turns: 5, deadline: "0001-01-01T00:00:00Z" },
      time: { max_turns: 0, deadline: future },
      bounded: { max_turns: 5, deadline: future },
      expired: { max_turns: 5, deadline: past },
    };
    const result = {};
    for (const [name, limits] of Object.entries(cases)) {
      const desk = new Desk(conn);
      const item = { id: "run-limits", repo: "/tmp/run-limits", title: "Run limits", open: true, busy: true, last_event: new Date().toISOString(), run: { status: "running", turns: 1, ...limits } };
      desk.sessions.set(item.id, item);
      const root = document.createElement("div"), nav = document.createElement("nav");
      document.body.replaceChildren(root, nav);
      renderHome(root, { conn, desk, navigate: () => {} });
      renderSidebar(nav, { conn, desk, route: { name: "home" }, rerender: () => {} });
      result[name] = {
        home: root.querySelector(".home-grid .card").textContent,
        sidebar: nav.querySelector(".nav-task .sub").textContent,
        heading: TaskView.prototype.status.call({ item, activePrompt: () => null }).label,
        fills: [...root.querySelectorAll(".meter-fill")].map((el) => el.style.width),
      };
    }
    return result;
  });
  for (const name of ["unlimited", "omitted", "turns"]) {
    const r = runLimits[name];
    want(r.home.includes("Time leftno limit") && !/expired|time up/.test(r.home + r.sidebar), `a run without a deadline is unlimited: ${name} ${JSON.stringify(r)}`);
  }
  for (const name of ["unlimited", "omitted", "time"]) {
    const r = runLimits[name];
    want(r.home.includes("Turns1 · no limit") && !/of 0|of undefined|1 \/ 0|NaN/.test(r.home + r.sidebar + r.heading), `a run without a turn cap has no denominator: ${name} ${JSON.stringify(r)}`);
  }
  for (const name of ["turns", "bounded", "expired"]) {
    const r = runLimits[name];
    want(r.home.includes("Turns1 / 5") && r.sidebar.includes("Turn 1 of 5") && r.heading.includes("turn 1 of 5") && r.fills[0] === "20%", `a bounded run keeps its turn cap: ${name} ${JSON.stringify(r)}`);
  }
  want(runLimits.time.sidebar.includes("left") && runLimits.bounded.sidebar.includes("left"), "future run deadlines show time left");
  want(runLimits.expired.home.includes("expired") && runLimits.expired.sidebar.includes("time up"), "an expired run deadline still shows expired");
  await page.setContent("");
  if (fail.length) throw new Error(fail.join("\n"));
});
