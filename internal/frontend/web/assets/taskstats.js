// The task view's figures: the monitor's three slots, This turn's meters and
// the whole-life Totals, from the daemon's session.totals or, for an older
// daemon, from the log itself. The panel methods are TaskView's (task.js
// mixes them in); the functions below them add a log up and keep nothing.
import { h, clock, minutes } from "./dom.js";
import { usd, contextGauge, judgeTally, spanWords } from "./transcript.js";

export const statsMethods = {
  // Three fixed slots keep monitoring independent of the plan's length: what
  // a task costs, how long the turn has run and how full the context is. The
  // tool calls and the cache rate are under Details. Unknown values stay
  // unknown, and context is fullness, not token usage.
  monitorPanel() {
    const panel = h("section", { class: "task-monitor", "aria-label": "Task monitoring" });
    for (const [key, label] of [["spend", "Total spend"], ["time", "Turn time"], ["context", "Context"]])
      panel.append(h("div", { class: "monitor-stat" }, h("span", { class: "monitor-label" }, label), h("strong", { class: "monitor-value", dataset: { monitor: key } }, "—")));
    panel.append(h("div", { class: "monitor-warning" }));
    this.fillMonitor(panel);
    return panel;
  },
  fillMonitor(panel) {
    const totals = this.totals();
    const turn = this.lastTurn();
    const budgets = this.info?.budgets;
    const context = contextGauge(this.events());
    const values = {
      spend: totals ? spendWords(totals) : "—",
      time: "—",
      context: context.est ? (context.high ? `${Math.round(100 * context.est / context.high)}%` : `~${context.est.toLocaleString()}`) : "—",
    };
    const warnings = [];
    const near = (label, used, limit) => {
      if (limit && used >= limit * 0.9) warnings.push(`${label} ${used >= limit ? "at limit" : "near limit"}`);
    };
    if (turn) {
      const ended = turn.tail.find((e) => e.kind === "turn.end");
      const start = tsOf(turn.start);
      const until = ended ? tsOf(ended) : this.busy ? Date.now() : tsOf(turn.tail.at(-1) || turn.start);
      const elapsed = start ? Math.max(0, until - start) : 0;
      values.time = minutes(elapsed);
      const calls = turn.tail.filter((e) => e.kind === "tool.call").length;
      let tokens = 0;
      for (const e of turn.tail) {
        if (e.kind !== "llm.resp") continue;
        const u = e.payload.usage || {};
        const prompt = u.prompt_tokens || 0;
        const cached = Math.min(Math.max(u.cached_tokens || 0, 0), prompt);
        tokens += prompt - cached + Math.floor(cached / 10) + (u.output_tokens || 0);
      }
      near("Tokens", tokens, budgets?.tokens?.soft);
      near("Time", elapsed, budgets?.wall_ns?.soft / 1e6);
      near("Tool calls", calls, budgets?.tool_calls?.soft);
    }
    const runSpend = this.runSpend(totals);
    near("Spend", runSpend ?? totals?.cost ?? 0, budgets?.cost?.soft / 1e6);
    if (runSpend !== undefined) near("Task spend", totals?.cost ?? 0, this.info?.limits?.cost);
    near("Context", context.est, context.high);
    for (const [key, value] of Object.entries(values)) panel.querySelector(`[data-monitor="${key}"]`).textContent = value;
    panel.querySelector('[data-monitor="spend"]').title = `${totals?.unpriced ? "Lower bound: some requests are unpriced. " : ""}${this.truncated ? "From the log that remains. " : ""}${budgets?.cost?.soft ? `Spend limit: ${usd(budgets.cost.soft / 1e6, false)}.` : "Task-wide model and judge spend."}`;
    panel.querySelector('[data-monitor="time"]').title = "Current turn's elapsed time, including waits for your answer.";
    panel.querySelector('[data-monitor="context"]').title = `${context.agent ? `${context.agent}'s context. ` : ""}${context.high ? `Estimated fullness against ${context.high.toLocaleString()} tokens; older context is trimmed beyond this high water.` : "Context estimate; no high water recorded."}`;
    const warning = panel.querySelector(".monitor-warning");
    warning.textContent = warnings.join(" · ");
    warning.title = warning.textContent;
  },
  turnPanel() {
    const turn = this.lastTurn();
    const budgets = this.info?.budgets;
    if (!turn) return null;
    // A task's limits are none unless set, and stop a turn without asking
    // first (ADR 49, amended 2026-10-27).
    const anyLimit = budgets && ["tool_calls", "tokens", "actions", "wall_ns", "cost"].some((d) => budgets[d]?.hard > 0);
    const note = !budgets ? "counted from the log" : anyLimit ? "stops at a limit" : "no limits";
    const panel = h("section", { class: "panel" }, h("h2", {}, "This turn", h("span", { class: "note" }, note)));
    const meters = h("div", { class: "stack-md", dataset: { meters: "1" } });
    panel.append(meters);
    this.fillMeters(meters, turn);
    return panel;
  },
  meters() {
    const monitor = this.el?.side.querySelector(".task-monitor");
    if (monitor) this.fillMonitor(monitor);
    const node = this.el?.side.querySelector("[data-meters]");
    const turn = this.lastTurn();
    if (node && turn) this.fillMeters(node, turn);
  },
  fillMeters(node, turn) {
    const budgets = this.info?.budgets;
    const ended = turn.tail.find((e) => e.kind === "turn.end");
    const startTS = new Date(turn.start.ts || turn.start.TS || 0).getTime();
    const endTS = ended ? new Date(ended.ts || ended.TS).getTime() : this.busy ? Date.now() : new Date(turn.tail.at(-1)?.ts || startTS).getTime();
    const elapsed = startTS ? Math.max(0, endTS - startTS) : 0;
    const calls = turn.tail.filter((e) => e.kind === "tool.call").length;
    const split = this.turnSplit(turn);
    // As the token budget counts them (budget.CountedPrompt): a prompt
    // token read from the provider's cache counts a tenth.
    let tokens = 0;
    for (const e of turn.tail) {
      if (e.kind !== "llm.resp") continue;
      const u = e.payload.usage || {};
      const prompt = u.prompt_tokens || 0;
      const cached = Math.min(Math.max(u.cached_tokens || 0, 0), prompt);
      tokens += prompt - cached + Math.floor(cached / 10) + (u.output_tokens || 0);
    }
    const items = [
      limited("Time", elapsed, budgets ? budgets.wall_ns.soft / 1e6 : 0, (ms) => minutes(ms)),
      split.model ? statRow("Model wait", minutes(split.model)) : null,
      split.tools ? statRow("Tool time", minutes(split.tools)) : null,
      limited("Tool calls", calls, budgets?.tool_calls.soft || 0),
      // The budget counts every request's whole prompt, cached tokens at a
      // tenth, and its reply, so this adds the context up once per request;
      // Context below is how big it is. It is "used", not "sent": replies
      // come back, and a cached token is not counted whole. Shown from the
      // turn's start, as Time is: it waited for the first reply, which the
      // explorer's long first requests delay.
      limited("Tokens used", tokens, budgets?.tokens.soft || 0, (n) => n.toLocaleString()),
      this.contextMeter(),
      this.judgeLine(),
    ].filter(Boolean);
    // The bars come first and the plain rows under them, so the panel reads
    // as two groups, not as bars and counters taking turns.
    const bars = (n) => n.classList.contains("meter");
    node.replaceChildren(...items.filter(bars), ...items.filter((n) => !bars(n)));
  },
  // turnSplit is splitTime over one turn's own records: how much of the
  // turn went waiting for a model and how much running tools, its open
  // pairs counting to now while the turn runs and no prompt holds it.
  turnSplit(turn) {
    const ended = turn.tail.find((e) => e.kind === "turn.end");
    const records = [turn.start, ...turn.tail];
    const until = ended ? tsOf(ended) : this.clockUntil(records);
    const { model, tools, openModel, openTool } = splitTime(records);
    return {
      model: model + (openModel !== null ? Math.max(0, until - openModel) : 0),
      tools: Math.max(0, tools + (openTool !== null ? Math.max(0, until - openTool) : 0)),
    };
  },
  // judgeLine is what the judge has used in this task, when it was asked at
  // all: its calls, tokens and, with its prices, what they cost.
  judgeLine() {
    const j = this.conn.has("session.totals") ? this.totalSnapshot?.judge : judgeTally(this.events());
    if (!j) return null;
    if (!j.calls) return null;
    const cost = j.tokens && j.unpriced === 0 ? ` · ${usd(j.cost, true)}` : j.cost > 0 ? ` · at least ${usd(j.cost, true)}` : j.unpriced ? " · not priced" : "";
    return statRow(
      "Judge, this task",
      `${j.calls} call${j.calls === 1 ? "" : "s"} · ${j.tokens.toLocaleString()} tokens${cost}`,
      {},
      "The judge reports what it used, not what it cost; its prices ([judge] price_input and price_output, else its provider's) estimate it. Its tokens are not in the token budget; its cost counts against a spend limit.",
    );
  },
  // contextMeter is how full the conversation's context is, against the
  // window's high water, past which older context is trimmed (compaction
  // comes just before). Estimates, the unit the window and compaction use.
  // The provider's own count stays a tooltip: it differs from the estimate
  // and its line reflowed the panel on every reply. A log that does not say
  // the high water has no limit to count against, so the figure is a row.
  // The window is known from the start: the bar shows from then, empty until
  // the first request. While the explorer, the planner or a sub-agent asks
  // in a context of its own, the bar follows that context, named in its
  // label, and returns to the conversation's when it folds.
  contextMeter() {
    const g = contextGauge(this.events());
    if (!g.est && !g.high) return null;
    if (!g.est) return meterBar("Context", `— / ~${g.high.toLocaleString()}`, 0, g.high, "No model request yet; older context is trimmed past the window's high water, and compaction comes just before it");
    const node = limited(g.agent ? `Context · ${g.agent}` : "Context", g.est, g.high, (n) => `~${n.toLocaleString()}`);
    const said = [g.reported ? `the provider counted ${g.reported.toLocaleString()} tokens` : "", g.compactions ? `compacted ${g.compactions === 1 ? "once" : `${g.compactions} times`}` : ""].filter(Boolean);
    const whose = g.agent ? `the ${g.agent}'s latest request, in a context of its own that folds back into the conversation` : "the latest request in the conversation";
    node.title = [`nodwyn's estimate of ${whose}; older context is trimmed past the window's high water, and compaction comes just before it`, ...said].join("; ");
    return node;
  },
  // totalsPanel is the task's whole-life figures, first in the aside: what
  // its requests cost and how long it ran, added up over the whole log. A
  // spend limit shows itself as the bar behind the total.
  runSpend(totals = this.totals()) {
    const run = this.events().findLast((e) => e.kind === "schedule.run");
    if (run && totals) return Math.max(0, totals.cost - (run.payload.spend_before || 0));
    return this.info?.run_spend;
  },
  totalsPanel() {
    const t = this.totals();
    if (!t) return null;
    const limit = this.info?.budgets?.cost?.hard ? this.info.budgets.cost.soft / 1e6 : 0;
    const runSpend = this.runSpend(t);
    // A scheduled run's limit is its own; the task's holds beside it.
    const taskLimit = runSpend === undefined ? limit : this.info?.limits?.cost || 0;
    const spend = spendWords(t);
    const spendHint = "What the task's model and judge requests cost, as far as the log prices them and as a spend limit counts them; a request without a known cost makes this a lower bound";
    // A share the provider reported wins over any estimate; only then does
    // the estimate from each reply's prompt-eval time show, marked ≈. The
    // daemon's totals name the estimate's fields est_prompt/est_cached, the
    // complete log's estPrompt/estCached.
    const cache = t.cache;
    const estPrompt = cache.estPrompt ?? cache.est_prompt ?? 0;
    const estCached = cache.estCached ?? cache.est_cached ?? 0;
    const cacheRate = cache.prompt > 0 ? `${Math.round((100 * cache.cached) / cache.prompt)}%` : estPrompt > 0 ? `≈${Math.round((100 * estCached) / estPrompt)}%` : "unknown";
    const cacheHint = "The share of raw prompt tokens read from the provider's cache, added up across the session's model replies that reported cache reads and prompt tokens; missing or unreported usage stays out, and without a positive prompt total the rate is unknown; where the provider reports no cache reads (older Ollama servers), the estimate from each reply's prompt-eval time against the session's most-cold request shows instead, marked ≈; this is not the share of requests hitting cache or the discounted token budget";
    return h(
      "section",
      { class: "panel", dataset: { totals: "1" } },
      h("h2", {}, "Totals", h("span", { class: "note" }, this.truncated ? "from the log that remains" : "")),
      taskLimit ? meterBar("Total spend", `${spend} / ${usd(taskLimit, false)}`, t.cost, taskLimit, spendHint) : statRow("Total spend", spend, {}, spendHint),
      runSpend !== undefined ? (limit ? meterBar("This run", `${usd(runSpend, false)} / ${usd(limit, false)}`, runSpend, limit, "Resets at each scheduled run; human follow-ups count in this run.") : statRow("This run", usd(runSpend, false))) : null,
      this.totalSnapshot ? statRow("Turns", String(this.totalSnapshot.turns), {}, this.totalSnapshot.last_turn ? `Latest turn: ${clock(this.totalSnapshot.last_turn.ts)}` : "") : null,
      this.totalSnapshot?.runs ? statRow("Runs", String(this.totalSnapshot.runs), {}, `Latest run: ${clock(this.totalSnapshot.last_run.ts)}`) : null,
      statRow("Total running time", spanWords(t.ms), { dataset: { running: "1" } }, "How long the task's turns took, wall clock, the time it spent waiting for answers included; a turn still running counts up to now"),
      statRow("Total working time", spanWords(t.work), { dataset: { working: "1" } }, "How long the task's turns took, with the time it spent waiting for a person's answer left out; a turn still running counts up to now unless it waits for one"),
      statRow("Model wait", spanWords(t.model), { dataset: { model: "1" } }, "How long the task waited for answers from models, each request from its sending to its reply; streaming counts as waiting, and a request still being answered counts up to now"),
      t.speed
        ? statRow(
            "Model speed",
            `${t.speed.tps.toFixed(1)} tok/s · ${t.speed.replies} request${t.speed.replies === 1 ? "" : "s"}`,
            {},
            "How fast the models answered: output tokens per second of wall time, from each request to its reply, added up over the requests that reported tokens; whichever model answered, this is the speed the session experienced",
          )
        : null,
      statRow("Token cache rate", cacheRate, {}, cacheHint),
      statRow("Tool time", spanWords(t.tools), { dataset: { tools: "1" } }, "How long the task's tool calls took to run, from a call to its result, with the wait for a person's approval left out; the time waiting for you to answer is in no figure here"),
    );
  },
  // totals adds the task up over its whole log: what its requests cost, as
  // far as the log prices them, how long it ran and worked, how much of
  // that went waiting for a model and running tools, and how fast the
  // models answered and the share of their prompts read from cache. Null
  // before the first turn: nothing has run to add up.
  totals(evs = this.events()) {
    if (this.conn.has("session.totals")) {
      const t = this.totalSnapshot;
      if (!t?.started) return null;
      const c = t.clock;
      const live = c.open && this.busy ? Math.max(0, Date.now() - Math.max(c.prev, c.open)) : 0;
      const until = this.busy && !this.prompts.size ? Date.now() : c.prev;
      return {
        ...t,
        ms: c.total + live,
        work: c.work + (this.prompts.size ? 0 : live),
        model: c.model + (c.open_model ? Math.max(0, until - c.open_model) : 0),
        tools: c.tools + (c.open_tool ? Math.max(0, until - c.open_tool) : 0),
        speed: t.speed.ms ? { ...t.speed, tps: t.speed.out / (t.speed.ms / 1000) } : null,
      };
    }
    // Older daemons without session.totals still supply the complete log.
    const { spend, split, speed, cache } = this.tally(evs);
    if (!spend) return null;
    // A request or tool still open counts on to now, or stops at the log's
    // last record when a prompt holds the session: nobody's time then.
    const until = this.clockUntil(evs);
    const model = split.model + (split.openModel !== null ? Math.max(0, until - split.openModel) : 0);
    const tools = Math.max(0, split.tools + (split.openTool !== null ? Math.max(0, until - split.openTool) : 0));
    return { ...spend, ...this.turnClocks(evs), model, tools, speed, cache };
  },
  // turnClocks is how long the task ran and worked (walkTurns), and a turn
  // still here in a busy session counts up to now — running time always,
  // working time only while no prompt holds it, a person's wait being
  // neither. A turn the log leaves open in a task nothing runs in was cut
  // off by a crash: it ends where its log does, and does not count up to
  // now.
  turnClocks(evs) {
    const { total, work, open, prev } = this.tally(evs).run;
    if (open === null || !this.busy) return { ms: total, work };
    const live = Math.max(0, Date.now() - Math.max(prev ?? open, open));
    return { ms: total + live, work: this.prompts.size ? work : work + live };
  },
  // tally is the log added up. Totals redraws on every event and ticks
  // once a second, so the log is walked once per new event (events() hands
  // out one list until one arrives), not on every redraw and tick.
  tally(evs) {
    if (this.tallied?.evs !== evs) this.tallied = { evs, spend: spendOf(evs), run: walkTurns(evs), split: splitTime(evs), speed: speedOf(evs), cache: cacheOf(evs) };
    return this.tallied;
  },

  // clockUntil is when a pair still open may count to: now while the
  // session works and no prompt holds it, the log's last record otherwise —
  // the rule turnClocks applies to a running turn's working time.
  clockUntil(evs) {
    if (this.busy && !this.prompts.size) return Date.now();
    return evs.length ? tsOf(evs.at(-1)) : 0;
  },
  // tickTotals redraws the running and working time while the task works;
  // the second tick that moves the turn's meters moves these with it.
  tickTotals() {
    const t = this.totals();
    const panel = t && this.el?.side.querySelector("[data-totals]");
    if (!panel) return;
    const run = panel.querySelector("[data-running]");
    const worked = panel.querySelector("[data-working]");
    const waited = panel.querySelector("[data-model]");
    const tooled = panel.querySelector("[data-tools]");
    if (run) run.textContent = spanWords(t.ms);
    if (worked) worked.textContent = spanWords(t.work);
    if (waited) waited.textContent = spanWords(t.model);
    if (tooled) tooled.textContent = spanWords(t.tools);
  },
};

// spendWords is what a task spent, said alike in the monitor and in Totals. A
// model nothing prices has spent nothing the log can show, which "at least
// $0.0000" is a poor way to say.
const spendWords = (t) => (t.unpriced && !t.cost ? "unpriced" : `${t.unpriced ? "at least " : ""}${usd(t.cost, t.estimated)}`);

// Two shapes of figure fill the side panels. A meterBar is counted against a
// limit: its label, how far it has got, and a track filling towards the
// limit. A statRow has no limit behind it, so it is a label and a value and
// never a bar without a track.
function meterBar(label, text, used, soft, title = "") {
  return h(
    "div",
    { class: "meter", title: title || undefined },
    h("div", { class: "meter-head" }, h("span", {}, label), h("span", {}, text)),
    h("div", { class: "meter-track" }, h("div", { class: `meter-fill${used > soft ? " over" : ""}`, style: `width:${Math.min(100, (used / soft) * 100)}%` })),
  );
}
function statRow(label, value, attrs = {}, title = "") {
  return h("div", { class: "kv", title: title || undefined }, h("span", {}, label), h("span", { class: "stat-value", ...attrs }, value));
}
// limited is a figure as a bar where a limit is known and as a row where not.
function limited(label, used, soft, fmt = String) {
  return soft ? meterBar(label, `${fmt(used)} / ${fmt(soft)}`, used, soft) : statRow(label, fmt(used));
}

// spendOf is what the task's requests cost, as far as the log prices them:
// null before the first turn, when nothing has run to add up.
function spendOf(evs) {
  let cost = 0,
    unpriced = 0,
    estimated = false,
    started = false;
  for (const e of evs) {
    if (e.kind === "user.msg" || e.kind === "eval.req" || e.kind === "run.turn") started = true;
    if (e.kind !== "llm.resp") continue;
    const u = e.payload?.usage || {};
    // Absent is unknown, never free, as the spend limit counts it.
    if (u.cost !== undefined) {
      cost += u.cost;
      estimated ||= !!u.cost_estimated;
    } else unpriced++;
  }
  if (!started) return null;
  const j = judgeTally(evs);
  cost += j.cost;
  unpriced += j.unpriced;
  // A judge cost is an estimate from the judge's prices, never a report.
  estimated ||= j.cost > 0;
  return { cost, unpriced, estimated };
}

// cacheOf adds raw prompt tokens and cache reads over the replies that
// report both, so the rate is token-weighted across turns and models, not
// a mean of request rates or the budget's discounted token count. Replies
// that report no cache count but carry the estimate from their prompt-eval
// time (estimated_cached_tokens) tally under est_prompt/est_cached: a
// reported share always wins over them. Unknown usage and replies without
// a positive prompt count cannot give a share.
function cacheOf(evs) {
  let prompt = 0,
    cached = 0,
    estPrompt = 0,
    estCached = 0;
  for (const e of evs) {
    if (e.kind !== "llm.resp") continue;
    const u = e.payload?.usage;
    if (!u || u.unreported || !(u.prompt_tokens > 0)) continue;
    if (u.cached_tokens != null) {
      prompt += u.prompt_tokens;
      cached += u.cached_tokens;
    } else if (u.estimated_cached_tokens != null) {
      estPrompt += u.prompt_tokens;
      estCached += u.estimated_cached_tokens;
    }
  }
  return { prompt, cached, estPrompt, estCached };
}

// speedOf is how fast the task's models answered: output tokens per second
// of wall time, added up over the replies that reported tokens — Σ tokens
// over Σ seconds, the speed the session experienced, not a mean of
// per-request speeds. A request's wall time is its own record (wall_ms,
// newer logs) or the log's timestamps from the request to the reply
// (older logs); a reply with neither, or with no tokens reported, stays
// out, so an open request counts no speed yet.
function speedOf(evs) {
  let out = 0,
    ms = 0,
    replies = 0;
  let open = null;
  for (const e of evs) {
    const ts = tsOf(e);
    if (e.kind === "llm.req") {
      if (ts > 0) open = ts;
    } else if (e.kind === "llm.resp") {
      const u = e.payload?.usage || {};
      let wall = u.wall_ms || 0;
      if (!wall && open !== null && ts > open) wall = ts - open;
      open = null;
      if (wall > 0 && !u.unreported && u.output_tokens > 0) {
        out += u.output_tokens;
        ms += wall;
        replies++;
      }
    }
  }
  if (!ms) return null;
  return { out, ms, replies, tps: out / (ms / 1000) };
}

// tsOf is a record's time in milliseconds; a record without one is time 0.
const tsOf = (e) => new Date(e.ts || e.TS || 0).getTime();

// waitedOn says whether a record ends a wait for a person's answer: the
// judge and an unattended run answer their confirms themselves, so their
// span is the session working, not a person being asked.
function waitedOn(e) {
  const p = e.payload || {};
  if (p.actor === "judge" || p.actor === "unattended") return false;
  if (e.kind === "guard.decision") return p.decision === "confirm";
  if (e.kind === "turn.checkpoint") return true;
  // run.checkpoint, cred.register and setting.change end a prompt's
  // wait only when a prompt was asked (prompt_id); without one they
  // record a decision made without asking.
  return !!p.prompt_id;
}

// walkTurns walks the log as the session lived it: how long its turns ran
// all in (total) and how long they ran without a person's wait (work), plus
// the start of a turn still open at its end (open, else null) with the time
// of its last event (prev). A turn runs from its start to its turn.end; a
// run's next turn bridges the gap between, when the run went on by itself.
// Prompts are never logged (they are ephemeral events): a wait is known
// only from the record that ended it — a guard decision, a checkpoint — so
// it runs from the event before that record to the record itself, which is
// the ask plus the answer; work leaves that interval out, total counts it.
// A turn a crash cut off has no turn.end: the session's next start
// (session.resume, or a session.end) ends it, and the time before that,
// when nothing ran, is nobody's.
function walkTurns(evs) {
  let total = 0,
    work = 0,
    prev = null,
    open = null; // open: the running turn's start
  let gap = null,
    gapWaited = false,
    gapResumed = false; // between turns
  for (const e of evs) {
    const ts = tsOf(e);
    const cut = open !== null && (e.kind === "session.resume" || e.kind === "session.end");
    if (prev !== null && ts > prev && open !== null && !cut) {
      const span = ts - prev;
      total += span;
      if (!waitedOn(e)) work += span;
    }
    if (cut) {
      open = null;
      gap = null;
    }
    if (open === null && gap !== null) {
      if (waitedOn(e)) gapWaited = true;
      // A run brought back by a person, or one that ended, leaves the gap
      // before it to the person who read and decided.
      if (e.kind === "session.resume" || e.kind === "run.state") gapResumed = true;
      if (e.kind === "run.checkpoint" && e.payload?.allowed === false) gap = null;
    }
    if (e.kind === "turn.end") {
      open = null;
      gap = ts;
      gapWaited = false;
      gapResumed = false;
    } else if (e.kind === "user.msg" || e.kind === "eval.req" || e.kind === "run.turn") {
      // A run that went on by itself ran through the gap between its turns.
      if (open === null && gap !== null && e.kind === "run.turn" && !gapWaited && !gapResumed) {
        const span = Math.max(0, ts - gap);
        total += span;
        work += span;
      }
      gap = null;
      open = ts;
    }
    prev = ts;
  }
  return { total, work, open, prev };
}

// splitTime adds a stretch of the log up by what the session was doing in
// it: model is the time from each request to a model to its reply, tools
// the time from each tool.call to its tool.result, with the wait for a
// person's approval taken back out — the ask and the answer sit between a
// call and its result, and work leaves them out the same way. A request
// and its reply are paired in order, a result with its own call by id;
// stretches that overlap are merged, so a pair inside another is not
// counted twice. A pair still open at the stretch's end is not counted
// here: its start comes back as openModel or openTool (null when none),
// and the caller, which knows whether the session still works, counts it
// on to now. A pair a turn left behind — a request whose reply never
// came, a tool its turn outlived — is dropped at the turn's end and the
// session's resume and end: the time a turn that ended left open is
// nobody's, the rule walkTurns applies to a turn it cut off.
function splitTime(evs) {
  const model = [],
    tools = [],
    waits = [];
  const open = []; // requests to models waiting for their reply, in order
  const calls = new Map(); // tool calls waiting for their result, by id
  let prev = null;
  for (const e of evs) {
    const ts = tsOf(e);
    if (e.kind === "llm.req") {
      // Requests are sequential: a second one cannot begin while a first
      // waits, so anything still open here never got its reply — a failed
      // request records no reply (model.go records a note instead) — and
      // its wait ended where nobody recorded it. It is nobody's time, not
      // time up to now.
      open.length = 0;
      if (ts > 0) open.push(ts);
    } else if (e.kind === "llm.resp") {
      const start = open.pop();
      if (start !== undefined && ts > start) model.push([start, ts]);
    } else if (e.kind === "tool.call") {
      if (ts > 0) calls.set(e.payload?.id, ts);
    } else if (e.kind === "tool.result") {
      const start = calls.get(e.payload?.id);
      calls.delete(e.payload?.id);
      if (start !== undefined && ts > start) tools.push([start, ts]);
    } else if (e.kind === "turn.end" || e.kind === "session.resume" || e.kind === "session.end") {
      // The turn is over: a request it never answered or a tool it never
      // finished is nobody's time, the rule walkTurns applies to a turn a
      // crash cut off. What the next turn opens counts from itself, and a
      // pair of the turn that is still running here is untouched.
      open.length = 0;
      calls.clear();
    } else if (prev !== null && ts > prev && waitedOn(e)) waits.push([prev, ts]);
    prev = ts;
  }
  // A span that begins inside another extends it instead of adding a
  // second count of the same time.
  const merge = (spans) => {
    const out = [];
    for (const s of spans.sort((a, b) => a[0] - b[0])) {
      const last = out[out.length - 1];
      if (last && s[0] <= last[1]) last[1] = Math.max(last[1], s[1]);
      else out.push([...s]);
    }
    return out;
  };
  const sum = (spans) => spans.reduce((n, s) => n + s[1] - s[0], 0);
  // What two merged, sorted lists both count: the part of a tool's stretch
  // that was the wait for an approval.
  const overlap = (a, b) => {
    let n = 0,
      i = 0,
      j = 0;
    while (i < a.length && j < b.length) {
      const from = Math.max(a[i][0], b[j][0]),
        to = Math.min(a[i][1], b[j][1]);
      if (to > from) n += to - from;
      if (a[i][1] < b[j][1]) i++;
      else j++;
    }
    return n;
  };
  const ran = merge(tools);
  return {
    model: sum(merge(model)),
    tools: sum(ran) - overlap(ran, merge(waits)),
    openModel: open.length ? open[open.length - 1] : null,
    openTool: calls.size ? Math.min(...calls.values()) : null,
  };
}
