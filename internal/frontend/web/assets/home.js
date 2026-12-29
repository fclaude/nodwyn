// Home: start anything, and see what needs you across every task, on every
// host the window shows (ADR 54).
import { h, icon, repoName, shortPath, ago, minutes, diffStats, toast, toastError, basename, labelBadge, folds, redrawing } from "./dom.js";
import { newSchedule, nextLine, scheduleTime, scheduleActions } from "./schedule.js";
import { takeNewSchedule } from "./schedules.js";
import { summary } from "./prompts.js";
import { keychainForm } from "./setup.js";
import { firstModel } from "./models.js";
import { Attachments, isImage } from "./attach.js";
import { keepDraft } from "./taskcomposer.js";
import { ModelPicker, defaultSelection, choicesOf, choiceNamed, carries, blocked, defaultJudge, judgesOf } from "./modelpicker.js";
import { hostState } from "./hosts.js";
import { usd } from "./transcript.js";
import { folderBrowser } from "./folders.js";
import { noticeOffer } from "./notices.js";

// The folder the next task starts in, for this tab. A tab that has not
// picked yet starts in the folder picked last: this browser's, else the
// daemon's — which survives an app restart, where the window's console is
// on a new loopback port and this browser remembers nothing (ADR 30).
const LAST_KEY = "nodwyn-last-folder";
let draft = "";
// Whether New task's Options and its Helpers fold are open. Home is drawn
// again whole at some changes (a reconnection, a model's state), and a fold
// the person had opened closed under them: the checkbox they were about to
// tick was gone. Starting a task closes them for the next.
let optionsOpen = false;
let helpersOpen = false;
// unattended is whether the task being written runs with nobody answering it.
// It is chosen for each task, and never kept for the next.
let unattended = false;
let current = null;
let drawnShape = ""; // what the composer on the page was built from (renderHome)
let files = null; // the files chosen for the next task, kept across redraws
let starting = false; // a start is in flight: one task per ask

// What the composer chose last for a new task, which the next one starts
// with (ADR 41, amended 2026-10-27): the host it runs on and, for each host,
// its model and effort, its judge, its helpers and, for each folder,
// whether it opens in a worktree. A field left out is that host's default:
// Settings' model, effort and judge, no helpers, and a worktree for a known
// git workspace. A task starts without limits (ADR 49, amended 2026-10-27). This computer's daemon keeps it
// (newtask.last), so the app's window, another browser and a console on
// another address start with it too, where this browser's storage, which is
// one origin's, has nothing (ADR 30); a daemon without the method leaves it
// to this browser. A linked host's choices are kept here too, under its
// name, since they are this person's.
const KEPT_KEY = "nodwyn-new-task";
let kept = null; // {runs_on, hosts: [{host, model, effort, judge, helpers, worktree}]}, once read
let keeper = null; // this computer's {conn, desk}, which reads and keeps it
// loadKept reads the choices once, or is null while the daemon's are not
// read yet.
function loadKept() {
  if (kept) return kept;
  const { conn, desk } = keeper;
  let read = null;
  if (conn.has("newtask.last")) {
    if (desk.newTask === undefined) return null;
    read = desk.newTask;
  } else {
    try {
      read = JSON.parse(localStorage.getItem(KEPT_KEY) || "null");
    } catch {
      /* a browser that refuses storage starts on the defaults */
    }
  }
  kept = { runs_on: typeof read?.runs_on === "string" ? read.runs_on : "", hosts: Array.isArray(read?.hosts) ? structuredClone(read.hosts) : [] };
  return kept;
}
// choicesFor is what was chosen for host's next task: {} for its defaults.
function choicesFor(host) {
  return loadKept()?.hosts.find((e) => e.host === host) || { host };
}
// keep changes host's choices (or, for null, the record itself) and keeps
// them. A choice made before the daemon's were read starts a record anew:
// it is the newest.
function keep(host, change) {
  if (!loadKept()) kept = { runs_on: "", hosts: [] };
  if (host === null) change(kept);
  else {
    let entry = kept.hosts.find((e) => e.host === host);
    if (!entry) kept.hosts.push((entry = { host }));
    change(entry);
  }
  const { conn } = keeper;
  if (conn.has("newtask.last")) conn.call("newtask.last", { choices: kept }).catch((error) => toastError(`The choice is not kept for the next task: ${error.message}`));
  else {
    try {
      localStorage.setItem(KEPT_KEY, JSON.stringify(kept));
    } catch {
      /* kept for this tab only */
    }
  }
}

// The worktree choices kept for a host, newest last, are at most this many,
// within the 256 the daemon takes.
const maxWorktreeChoices = 200;

// The host a new task starts on (ADR 54): "" for this computer, else a
// linked host's name.
const loadRunsOn = () => loadKept()?.runs_on || "";
function setRunsOn(name) {
  keep(null, (k) => (k.runs_on = name));
}
// awayLine is a host that cannot be read now, in one line: its name, its
// state, and the reason its connection last closed with, when it gave one.
function awayLine(e) {
  const [, words, why] = hostState(e);
  return `${e.name || "This computer"} · ${words}${why ? ` — ${why}` : ""}`;
}
// runsOnLabel is a host's option in Runs on, and its title. A host that
// cannot be read has no identity to show, since that comes with its hello:
// its option says why instead.
function runsOnLabel(e) {
  if (!e.conn.live) return [awayLine(e), hostState(e)[2]];
  const hello = e.conn.hello;
  return [`${e.name || "This computer"} · ${hello?.account && hello?.host ? `${hello.account}@${hello.host}` : "identity unavailable"}`, ""];
}
// keyFor is the name a choice is kept under in this browser: this
// computer's as it always was, a linked host's with the host's name, since
// its folders are its own.
const keyFor = (key, host) => (host ? `${key}@${host}` : key);
// What this tab chose for each host's next task: its folder.
const perHost = new Map();
function stateOf(host = "") {
  let st = perHost.get(host);
  if (!st) perHost.set(host, (st = { chosen: "" }));
  return st;
}

// The model and effort chosen for the next task, or null for the default of
// Settings (ADR 41). Picking the default again keeps no model, so the next
// task follows Settings' default if it changes. It never changes the default.
function pickedOf(host) {
  const c = choicesFor(host);
  return typeof c.model === "string" && c.model ? { name: c.model, effort: typeof c.effort === "string" ? c.effort : "" } : null;
}
// The judge chosen for the next task (ADR 47): "" is no judge; null is the
// default of Settings.
function pickedJudgeOf(host) {
  const judge = choicesFor(host).judge;
  return typeof judge === "string" ? judge : null;
}
function pickJudge(name, desk) {
  keep(desk.host, (e) => {
    if (name === null || name === defaultJudge(desk)) delete e.judge;
    else e.judge = name;
  });
}

// The models the next task's model may hand work to (ADR 27, amended
// 2026-10-09 and 2026-10-27): none by default, and those ticked last after.
// They are the models of the host they were ticked for; the model the task
// talks to is not offered, since it is the one delegating, nor the default,
// which is listed as "control", the name a task gives the model it talks to.
const helpersOffered = (desk, driving) => choicesOf(desk).filter((c) => c.name !== driving && c.name !== "control");
function helpersOf(desk, driving) {
  const offered = new Set(helpersOffered(desk, driving).map((c) => c.name));
  const helpers = choicesFor(desk.host).helpers;
  return Array.isArray(helpers) ? helpers.filter((name) => offered.has(name)) : [];
}

// helpersBox is the control for them: a fold that says how many are chosen,
// and lists the other models with the labels each carries.
function helpersBox(desk, driving, changed) {
  const others = helpersOffered(desk, driving);
  if (!others.length) return null;
  const count = h("span", {});
  const say = () => {
    const n = helpersOf(desk, driving).length;
    count.textContent = n ? `Helpers: ${n}` : "Helpers: none";
  };
  say();
  const tick = (name, on) =>
    keep(desk.host, (e) => {
      const rest = (Array.isArray(e.helpers) ? e.helpers : []).filter((n) => n !== name);
      if (on) rest.push(name);
      if (rest.length) e.helpers = rest;
      else delete e.helpers;
    });
  const chosen = new Set(helpersOf(desk, driving));
  return h(
    "details",
    { class: "helpers", id: "new-task-helpers", open: helpersOpen, ...folds((open) => (helpersOpen = open)) },
    h("summary", { title: "Other models this task's model may hand pieces of work to" }, count),
    h(
      "div",
      { class: "helpers-pop" },
      h("p", { class: "hint" }, "By default the task works with its own model alone. Tick a model to let it hand self-contained pieces of work to it; it chooses by the labels. What it sends there leaves for that model's provider."),
      others.map((c) =>
        h(
          "label",
          { class: "helper", dataset: { model: c.name } },
          h("input", { type: "checkbox", checked: chosen.has(c.name), onchange: (event) => { tick(c.name, event.target.checked); say(); changed(); } }),
          h("span", {}, c.model),
          (c.labels || []).map((l) => h("span", { class: "badge plain" }, l)),
        ),
      ),
    ),
  );
}

// labelledHelpers says which models a labelled folder's task may hand work to:
// every other one with the label, since the label is the leave (ADR 71).
function labelledHelpers(desk, driving, labels) {
  const others = helpersOffered(desk, driving).filter((c) => carries(c, labels));
  return h("p", { class: "hint", id: "labelled-helpers" }, others.length ? `Its model may hand pieces of work to the others labelled ${labels.join(" and ")}: ${others.map((c) => c.model).join(", ")}.` : `No other model is labelled ${labels.join(" and ")}, so its model works alone.`);
}

function pick(selection, desk) {
  const dflt = defaultSelection(desk);
  keep(desk.host, (e) => {
    if (!selection || (dflt && selection.name === dflt.name && selection.effort === dflt.effort)) {
      delete e.model;
      delete e.effort;
    } else {
      e.model = selection.name;
      if (selection.effort) e.effort = selection.effort;
      else delete e.effort;
    }
  });
}

// setFolder picks the folder the next task starts in on desk's host, in
// this tab, and remembers it — in this browser for a fresh tab, and with the
// daemon (workspace.active, local consoles only) for a fresh window or tab
// that this browser has never seen.
function setFolder(folder, desk) {
  const host = desk?.host || "";
  stateOf(host).chosen = folder;
  try {
    localStorage.setItem(keyFor(LAST_KEY, host), folder);
  } catch {
    /* this browser keeps nothing: the pick lives in this tab */
  }
  if (desk?.conn?.has("workspace.active")) desk.conn.call("workspace.active", { path: folder }).catch(() => {});
}

// chosenFolder is the folder Home would start the next task in on this
// computer, as far as this tab knows: what the sidebar's search takes its
// project from.
export function chosenFolder() {
  try {
    return stateOf("").chosen || localStorage.getItem(LAST_KEY) || "";
  } catch {
    return stateOf("").chosen || "";
  }
}

// changedWords says which files a finished task changed, and where. That none
// did is said only when the folder was compared (session.list's changed): the
// writes nodwyn allowed say nothing of what a command did.
function changedWords(item, folder) {
  const names = item.changes || [];
  const more = Math.max(item.changed || 0, names.length) - 1;
  if (names.length) return [icon("file", 14), h("span", { class: "mono" }, basename(names[0])), h("span", {}, `${more > 0 ? ` and ${more} more` : ""} · ${folder}`)];
  return [icon("folder", 14), h("span", {}, item.changed === 0 ? `No files changed · ${folder}` : folder)];
}

// startIn preselects, in this tab, the folder nodwyn app was started in. It is
// not kept as the folder picked last: nobody picked it.
export function startIn(folder) {
  stateOf("").chosen = folder;
}

// chooseFolder preselects the folder the next task starts in.
export function chooseFolder(folder, desk) {
  setFolder(folder, desk);
}

// forgetFolder stops preselecting a folder of host's that left the list,
// and drops it as the last pick, so a fresh tab does not start there either.
export function forgetFolder(folder, host = "") {
  const st = stateOf(host);
  if (st.chosen === folder) st.chosen = "";
  try {
    if (localStorage.getItem(keyFor(LAST_KEY, host)) === folder) localStorage.removeItem(keyFor(LAST_KEY, host));
  } catch {
    /* this browser keeps nothing */
  }
}

// What every task cost today and in the last seven days, by this browser's
// clock, on each host that can say (spend.read): the daemon adds its logs up
// by the hour, and the day starts at this browser's midnight. Home is drawn
// again at every change of the task list, so each host's answer is kept
// here and read again at most every half minute.
const spendRead = new Map(); // host name -> {at, since, result | error}
const spendPending = new Set();
const spendEvery = 30000;
let spendDrawn = null; // what the section on the page was drawn from, to draw it again

// midnight is the start of the day days before today, by this browser's clock.
function midnight(days) {
  const d = new Date();
  d.setHours(0, 0, 0, 0);
  d.setDate(d.getDate() - days);
  return d;
}

// spendSection is Home's Spend: a line for each host that offers spend.read.
function spendSection(live, hostChip) {
  const offered = live.filter((e) => e.conn.has("spend.read"));
  spendDrawn = { live, hostChip };
  if (!offered.length) return null;
  const today = midnight(0).getTime();
  const since = midnight(6).getTime();
  const section = h(
    "section",
    { class: "home-section home-spend", id: "home-spend", "aria-labelledby": "spend" },
    h("h2", { class: "eyebrow", id: "spend" }, "Spend"),
  );
  // It is out of sight, and still in the page for readSpend to replace, until
  // there is a figure or a failure to read one: nothing spent is no news.
  section.hidden = true;
  for (const e of offered) {
    const read = spendRead.get(e.name);
    if (!read || read.since !== since || Date.now() - read.at > spendEvery) readSpend(e, since);
    if (!read || !(read.error || read.result.unread || read.result.hours?.some((hr) => hr.cost || hr.unpriced))) continue;
    section.append(spendLine(read, today, hostChip(e.desk)));
    section.hidden = false;
  }
  return section;
}

// readSpend asks a host what its tasks cost since then, and draws the
// section again with the answer.
async function readSpend(e, since) {
  if (spendPending.has(e.name)) return;
  spendPending.add(e.name);
  let read;
  try {
    read = { at: Date.now(), since, result: await e.conn.call("spend.read", { since: new Date(since).toISOString() }) };
  } catch (error) {
    read = { at: Date.now(), since, error: error.message };
  } finally {
    spendPending.delete(e.name);
  }
  spendRead.set(e.name, read);
  const shown = document.getElementById("home-spend");
  if (shown && spendDrawn) shown.replaceWith(spendSection(spendDrawn.live, spendDrawn.hostChip) || "");
}

// spendLine is one host's today and last seven days. A request nothing
// priced, or a log that could not be read, makes a figure a lower bound.
function spendLine(read, today, chip) {
  if (read.error) return h("p", { class: "empty-note" }, chip, `Could not add up what tasks cost: ${read.error}`);
  const add = (hours) => hours.reduce((sum, hr) => ({ cost: sum.cost + hr.cost, unpriced: sum.unpriced + hr.unpriced, estimated: sum.estimated || hr.estimated }), { cost: 0, unpriced: 0, estimated: false });
  const words = (sum) => (sum.unpriced && !sum.cost ? "unpriced" : `${sum.unpriced || read.result.unread ? "at least " : ""}${usd(sum.cost, sum.estimated)}`);
  const hours = read.result.hours || [];
  return h(
    "div",
    { class: "spend-line", title: "What every task's model and judge requests cost, as far as their logs price them, by this browser's clock. A request nothing priced makes a figure a lower bound." },
    chip,
    h("span", {}, "Today ", h("strong", { dataset: { spend: "today" } }, words(add(hours.filter((hr) => new Date(hr.start).getTime() >= today))))),
    h("span", {}, "Last 7 days ", h("strong", { dataset: { spend: "week" } }, words(add(hours)))),
  );
}

export function renderHome(root, ctx, openSchedule = false) {
  const { navigate, hosts } = ctx;
  // The host a new task starts on (ADR 54), and what the composer offers
  // follows it: its folders, its models and the choices its console lets
  // this window make. A host that is gone or not reachable leaves the
  // choice made, and the composer says why it cannot start.
  const entries = hosts ? hosts.all() : [{ name: "", label: "This computer", conn: ctx.conn, desk: ctx.desk }];
  keeper = entries[0];
  const several = entries.length > 1;
  const target = entries.find((e) => e.name === loadRunsOn()) || entries[0];
  const { conn, desk } = target;
  const st = stateOf(target.name);
  // A folder chooser picks a folder on this computer.
  const pickFolder = target.name ? null : ctx.pickFolder;
  // What the forms on this page act on: the host a task starts on.
  const tctx = { ...ctx, conn, desk, pickFolder };
  // The lists below are every host's that can be read, each task with its
  // host's desk.
  const live = entries.filter((e) => e.conn.live);
  const everyHost = (list) => live.flatMap((e) => list(e.desk).map((item) => ({ item, desk: e.desk, conn: e.conn })));
  const newest = (a, b) => new Date(b.item.last_event) - new Date(a.item.last_event);
  // hostChip names the host of a task in a list, when there are several.
  const hostChip = (d) => (several ? h("span", { class: "host-chip" }, icon(d.host ? "server" : "laptop", 12), d.host || "This computer") : null);
  const folders = conn.live ? desk.folders() : [];
  // A tab that has not picked yet starts in the folder picked last: this
  // browser's, else the daemon's, which an app restart keeps.
  // A remembered pick of a folder forgotten since is dropped; a folder
  // picked in this tab is kept, forgotten or not, since a device that cannot
  // add folders chooses one by its path, and using it brings it back.
  if (!st.chosen) {
    try {
      st.chosen = localStorage.getItem(keyFor(LAST_KEY, target.name)) || desk.last || "";
    } catch {
      st.chosen = desk.last || "";
    }
    if (desk.forgotten.has(st.chosen)) {
      forgetFolder(st.chosen, target.name);
      st.chosen = "";
    }
  }
  if (!st.chosen || !folders.includes(st.chosen)) st.chosen = st.chosen && !folders.includes(st.chosen) && st.chosen.startsWith("/") ? st.chosen : folders[0] || "";
  const control = desk.control();
  // Every task is a chat (ADR 35): a long request is a message like any
  // other, and goes on until it is done.
  // A linked host that cannot be read now keeps its composer, which says so.
  const canStart = (conn.has("session.open") && conn.has("session.send")) || (!!target.name && !conn.live);
  // away says why that host cannot be read, with the reason its connection
  // last closed with: "not reachable" alone left the person to guess
  // between a host that is off, one that refuses this computer, and a link
  // that dropped.
  const away = target.name && !conn.live ? awayLine(target) : "";
  const hint = away || (several ? `Enter starts the task on ${target.name || "this computer"} · Shift+Enter for a new line` : "Enter starts the task · Shift+Enter for a new line");
  // The line under the composer says why a host is away; the model's
  // field only says that it is. In a labelled folder the daemon starts the
  // task on a model with the label, which need not be the default (ADR 71).
  const wanted = desk.labelsOf(st.chosen);
  const where = away ? "Not reachable" : wanted.length ? `a model labelled ${wanted.join(" and ")}` : control?.model ? `${control.model}${control.host ? ` · ${control.host}` : ""}` : "no model configured";
  // This computer chooses where a task's content goes (ADR 30, ADR 40): a
  // paired device starts tasks on the default model and says which it is.
  // A host that cannot be read now offers no choice: what its desk last
  // held is not what it would start a task on, nor are its warnings.
  const canChoose = conn.live && conn.has("session.model.set") && choicesOf(desk).length > 0;
  // A labelled folder's task asks only models with the label (ADR 71): when
  // the one chosen last has none, the first that has it and can be asked is
  // shown and used, and the choice kept for other folders stays as it was.
  const labels = () => desk.labelsOf(st.chosen);
  const selection = () => {
    const sel = pickedOf(target.name) || defaultSelection(desk);
    const want = labels();
    if (!want.length || (sel && carries(choiceNamed(desk, sel.name), want))) return sel;
    const have = choicesOf(desk).filter((c) => carries(c, want));
    const c = have.find((c) => !blocked(desk, { name: c.name, effort: "" })) || have[0];
    return c ? { name: c.name, effort: c.effort || "" } : sel;
  };
  // The judge is chosen under Options (ADR 47), on this computer only. Its
  // field is always there: with no judge to choose, or a host that does not
  // let this window choose, it says so rather than going away.
  const canDelegate = canChoose && conn.has("session.judge.set");
  const canJudge = canDelegate;
  const judgeChoice = () => pickedJudgeOf(target.name) ?? defaultJudge(desk);

  // Needs you: each waiting task says what it asks.
  const needs = h("section", { class: "home-section home-needs", "aria-labelledby": "needs" }, h("h2", { class: "eyebrow", id: "needs" }, "Needs you"));
  const waiting = everyHost((d) => d.needsYou()).sort(newest);
  for (const { item, desk: d, conn: c } of waiting) {
    const events = d.pending.get(item.id) || [];
    const first = events[0];
    const s = first ? summary(first) : { kind: "Approval", tool: "", title: "Waiting for your answer" };
    const stats = s.detail ? diffStats(s.detail) : null;
    const since = first ? d.firstSeen.get(first.payload.ID) : null;
    const actions = h("div", { class: "card-actions" }, h("a", { class: "btn small dark", href: d.href(item.id) }, s.path ? "Review the change" : "Review"));
    // Allow once from here only for a plain command or write: a security
    // confirmation or a send to another host needs what the task's card
    // shows (the reasons, the destination, the diff), so it gets Review.
    const plain = first?.kind === "prompt.confirm" && !first.payload?.Prompt?.Security && !first.payload?.Prompt?.Egress;
    if (plain && c.has("session.answer")) {
      actions.append(
        h(
          "button",
          {
            type: "button",
            class: "btn small",
            onclick: async (event) => {
              event.target.disabled = true;
              try {
                await c.call("session.answer", { id: item.id, prompt_id: first.payload.ID, reply: "y" });
                toast("Allowed once.");
                d.scheduleAttention();
              } catch (error) {
                toastError(`${error.message} Nothing was retried.`);
                event.target.disabled = false;
              }
            },
          },
          "Allow once",
        ),
      );
    }
    needs.append(
      h(
        "article",
        { class: "card warn" },
        h("div", { class: "card-head" }, h("span", { class: "badge" }, s.kind), s.tool ? h("span", { class: "mono", style: "font-size:12px;color:var(--warn-ink-2)" }, s.tool) : null, since ? h("span", { class: "when" }, ago(since)) : null),
        h(
          "div",
          { class: "stack-sm" },
          h("div", { class: "card-title" }, h("span", {}, s.title), stats ? [h("span", { class: "plus" }, `+${stats.plus}`), h("span", { class: "minus" }, `−${stats.minus}`)] : null),
          h("div", { class: "card-sub" }, hostChip(d), `${item.title || "Untitled task"} · ${d.folderName(d.project(item))}`),
        ),
        actions,
      ),
    );
  }

  if (waiting.length) needs.append(noticeOffer() || "");

  const running = h("section", { class: "home-section", "aria-labelledby": "running" }, h("h2", { class: "eyebrow", id: "running" }, "Running"));
  const active = everyHost((d) => d.running()).sort(newest);
  for (const { item, desk: d } of active) running.append(runningCard(item, d));

  const done = h("section", { class: "home-section", "aria-labelledby": "done" }, h("h2", { class: "eyebrow", id: "done" }, "Recently finished"));
  const recent = everyHost((d) => d.recent()).sort(newest).slice(0, 5);
  if (recent.length)
    done.append(
      h(
        "ul",
        { class: "finished" },
        recent.map(({ item, desk: d, conn: c }) =>
          h(
            "li",
            {},
            h(
              "a",
              { href: d.href(item.id) },
              h("div", { class: "row" }, h("span", {}, item.title || "Untitled task"), h("span", {}, ago(item.last_event))),
              h(
                "div",
                { class: "what" },
                hostChip(d),
                changedWords(item, d.folderName(d.project(item))),
              ),
            ),
            item.worktree && c.has("worktree.diff") ? h("a", { class: "btn small ghost", href: d.href(item.id, "/review") }, "Review") : null,
          ),
        ),
      ),
    );

  const schedules = h("section", { class: "home-section", "aria-label": "Scheduled tasks" }, h("h2", { class: "eyebrow" }, "Scheduled", " ", h("a", { class: "eyebrow-link", href: "#/schedules" }, "All schedules")));
  for (const { item, desk: d, conn: c } of everyHost((d) => [...d.sessions.values()])) if (item.schedule?.definition && !item.archived) {
    const s = item.schedule;
    const update = async (method, params = {}) => {
      try {
        await c.call(method, { id: item.id, ...params });
        await d.refresh();
      } catch (error) {
        toast(error.message);
      }
    };
    schedules.append(h("article", { class: "card" }, hostChip(d), h("a", { href: d.href(item.id) }, item.title || item.first_message || "Scheduled task"), h("p", { class: "hint" }, s.sentence || s.definition.repeat), h("p", { class: s.held ? "hint warn" : "hint", title: s.timezone }, s.definition.paused ? "Paused" : s.held || (s.next_words ? nextLine(s) : s.next?.length ? `Next ${scheduleTime(s.next[0])} · ${s.timezone}` : "No time pending")), h("div", { class: "row-actions" }, ...scheduleActions(c, s.definition, item.archived, update))));
  }
  const scheduled = schedules.querySelectorAll("article").length;
  // The daemon says of each schedule whether locked keys hold back its next
  // run: said once here, where the schedules are, and unlocked above. This
  // part of Home is drawn again when the list changes; the top is not while
  // a passphrase is being typed.
  if (live.some((e) => [...e.desk.sessions.values()].some((item) => item.schedule?.held && !item.archived))) schedules.querySelector("h2").after(h("p", { class: "hint warn", id: "schedules-held" }, "Your keys are locked, so scheduled runs wait until you unlock them, and then run once, late."));
  // A section is drawn when it has something in it: five headings over
  // "nothing yet" were most of what a new person's Home said. What waits has
  // a column to itself; with nothing waiting there is only the other.
  const rest = h("div", {}, spendSection(live, hostChip), active.length ? running : null, scheduled ? schedules : null, recent.length ? done : null);
  const grid = h("div", { class: waiting.length ? "home-grid" : "home-grid one" }, waiting.length ? needs : null, rest);
  // The ask being typed survives updates: while focus is in the top half,
  // only the lists below are replaced. This is decided before the composer
  // is built, and the composer is built only for a full redraw: the form
  // carries the shared attach input and attachment list, and building it
  // while the old top stays would steal both out of the live form, leaving
  // an attachment on the page that cannot be seen or removed.
  const main = root.querySelector(":scope > main.home");
  // Which keychain Home's block unlocks. This computer's comes first, and is
  // said whatever Runs on names: a link's token is one of these keys (ADR 54
  // §2), so a locked keychain here is why a linked host cannot be reached at
  // all, and a block for that host's keys would ask for a passphrase that
  // changes nothing. The host a task starts on is offered its own once these
  // are open, since a task there needs that host's keys.
  const keysFor = (connection, d) => !!(d.keychain?.exists && !d.keychain.unlocked && connection.has("keychain.unlock"));
  const keys = keysFor(ctx.conn, ctx.desk)
    ? { c: ctx, d: ctx.desk, host: "" }
    : keysFor(conn, desk)
      ? { c: tctx, d: desk, host: target.name }
      : null;
  const locked = !!keys;
  // The block says whose keys it unlocks and what the locked ones hold back.
  const keysWords = () => {
    if (keys.host) return keys.d.keysLocked ? `Unlock ${keys.host}'s keys to start a task there: its model needs one.` : `${keys.host}'s keys are locked. Unlock them to use them in tasks there.`;
    if (ctx.desk.keysLocked) return "Unlock your keys to start a task: the model needs one.";
    if (target.name) return "This computer's keys are locked. Unlock them to start tasks here and reach the computers linked to it.";
    return "Your saved keys are locked. Unlock them to use them in new tasks.";
  };
  // Startup finishes with a full redraw, but a passphrase already being
  // typed must stay in its masked field rather than move into the chat.
  const unlocking = locked && main?.querySelector("#keychain-pass")?.closest("form")?.contains(document.activeElement);
  // shape is what the top is built from, apart from what it patches in
  // place below. A linked host's details arrive after Home is first drawn,
  // with the message box already focused: kept, the top went on showing a
  // composer built before they came, with no picker, no folders and no
  // Options, until the person chose another host and back.
  const settingUp = !desk.configured && ["settings.provider.write", "settings.model.write", "settings.control.write"].every((method) => conn.has(method));
  const shape = JSON.stringify([entries.map((e) => e.name), target.name, conn.live, canStart, canChoose, canDelegate, canJudge, settingUp, locked, conn.has("worktree.open"), conn.has("schedule.set"), conn.has("session.model.set"), st.chosen, folders.slice(0, 7), desk.workspace(st.chosen)?.git]);
  const keepTop = main && (unlocking || (ctx.keepTop && shape === drawnShape)) && main.firstChild?.contains(document.activeElement);
  if (keepTop) {
    main.classList.toggle("urgent", waiting.length > 0);
    main.replaceChild(grid, main.lastChild);
    const label = main.querySelector(".ask-setup .where");
    if (label) label.textContent = where;
    // A host's connection comes and goes while Runs on or the message has
    // the focus: the options and the line under the composer say what it
    // is now, with the reason its link last closed with.
    for (const option of main.querySelectorAll("#runs-on option")) {
      const e = hosts?.get(option.value);
      if (e) [option.textContent, option.title] = runsOnLabel(e);
    }
    const hintLine = main.querySelector(".ask-hint");
    if (hintLine) {
      hintLine.dataset.hint = hint;
      hintLine.textContent = hint;
      hintLine.id = away ? "host-away-why" : "";
    }
    // The models' readiness arrives after the page is drawn, and changes
    // while it is open: the picker says so without a redraw of the composer.
    current?.refresh?.(desk);
    return current;
  }

  const task = h("textarea", {
    id: "task",
    rows: 3,
    placeholder: "Fix a failing test, tidy a folder, answer an email, reconcile a spreadsheet…",
    oninput: () => {
      draft = task.value;
      sync();
    },
    // Enter starts the task and Shift+Enter breaks the line, as in a task's
    // reply box; Cmd/Ctrl+Enter still starts it.
    onkeydown: (event) => {
      if (event.key === "Enter" && !event.shiftKey && !event.altKey && !event.isComposing) {
        event.preventDefault();
        form.requestSubmit();
      }
    },
  });
  task.value = draft;
  // unready says why a task cannot be started or scheduled yet, apart from
  // its message, or is "" when it can: a button that does nothing and says
  // nothing reads as a broken one.
  const needsFolder = "Choose a folder first.";
  const unready = () =>
    starting ? "A task is starting." : !conn.live ? (away || "Disconnected.") : desk.keysLocked ? "Unlock your keys first." : !st.chosen ? needsFolder : canChoose && blocked(desk, selection(), labels()) ? "The chosen model cannot be used yet." : "";
  const ready = () => canStart && !unready() && !!task.value.trim();
  const submit = h("button", { type: "submit", class: "send-round", "aria-label": "Start the task", disabled: true }, icon("up", 18, 2));
  // sync draws what depends on whether a task can start now.
  const sync = () => {
    submit.disabled = !ready();
    // With a message written, what keeps Send from working is said under it.
    const line = form.querySelector(".ask-hint");
    const why = task.value.trim() && !starting ? unready() : "";
    line.textContent = why || line.dataset.hint;
    line.classList.toggle("warn", !!why);
    if (scheduleButton) {
      const why = unready();
      scheduleButton.disabled = !!why;
      scheduleButton.title = why || "Run this task later, or on a repeat";
    }
  };
  files ||= new Attachments();
  const attach = files.button("Attach");
  // A task in a worktree works on its own checkout and branch, so several
  // can work on one repository without touching each other's files or the
  // one you work in. Only a daemon that offers worktree.open, and a bridge
  // that lets it through, shows the choice; only known git workspaces default
  // to it because other folders cannot be opened as worktrees.
  // A named workspace says whether it is a git repository; a folder a task
  // merely used does not, so it is left to the daemon, which refuses.
  const named = desk.workspace(st.chosen);
  const noWorktree = named && !named.git ? "Only a git repository can have worktrees, and this folder is not one." : named?.no_commit ? "A worktree starts from a commit, and this repository has none yet." : "";
  const worktreeDefault = () => !!named?.git && !noWorktree;
  // A choice made for this folder before is kept for the next task there.
  const worktreeChoice = () => {
    const list = choicesFor(target.name).worktree;
    return Array.isArray(list) ? list.find((w) => w.folder === st.chosen) : undefined;
  };
  const worktree = () => conn.has("worktree.open") && !noWorktree && (worktreeChoice() ? !!worktreeChoice().on : worktreeDefault());
  const keepWorktree = (on) =>
    keep(target.name, (e) => {
      const rest = (Array.isArray(e.worktree) ? e.worktree : []).filter((w) => w.folder !== st.chosen);
      rest.push({ folder: st.chosen, on });
      e.worktree = rest.slice(-maxWorktreeChoices);
    });
  const worktreeBox = conn.has("worktree.open") && st.chosen
    ? h(
        "label",
        { class: "worktree-toggle", title: noWorktree || "Start this task in a new git worktree of the folder, on a branch of its own: it does not touch the files you or other tasks are working on. Its changes stay on that branch until it is merged." },
        h("input", { type: "checkbox", disabled: !!noWorktree, checked: worktree(), onchange: (event) => { keepWorktree(event.target.checked); count(); } }),
        h("span", {}, "In a worktree"),
      )
    : null;
  // The rare choices sit behind one control, which says how many differ from
  // the defaults, so the bar holds what every task needs: the files, the
  // model and Send.
  const scheduleButton = conn.has("schedule.set")
    ? h("button", { type: "button", class: "btn small", id: "new-task-schedule", onclick: () => {
        options.open = false;
        // A retry in this dialog uses the task already opened for it.
        const attempt = { id: "" };
        newSchedule(conn, task.value, (definition, close) => startTask(null, { definition, attempt, close }));
      } }, "Schedule…")
    : null;
  // A run nobody answers (ADR 18 §5) is offered to whoever may start one: this
  // computer, or a device signed in with the person's passkey.
  const unattendedBox = conn.has("session.run")
    ? h(
        "label",
        { class: "worktree-toggle" },
        h("input", { type: "checkbox", id: "new-task-unattended", checked: unattended, onchange: (event) => { unattended = event.target.checked; count(); } }),
        h("span", {}, "Run unattended"),
      )
    : null;
  const optionsCount = h("span", { class: "count", hidden: true });
  const count = () => {
    const judged = canJudge && !labels().length && judgeChoice() !== defaultJudge(desk);
    const changed = (judged ? 1 : 0) + (unattendedBox && unattended ? 1 : 0) + (worktreeBox && !noWorktree && worktree() !== worktreeDefault() ? 1 : 0) + (canDelegate && !labels().length && helpersOf(desk, selection()?.name).length ? 1 : 0);
    optionsCount.textContent = String(changed);
    optionsCount.hidden = !changed;
  };
  const option = (control, hint) => (control ? h("div", { class: "option" }, control, h("p", { class: "hint" }, hint)) : null);
  // The model and effort the task starts on. What is shown is what is sent.
  // The judge is one of the rare choices, under Options (ADR 47).
  const picker = new ModelPicker("new-task-model", { judgeApart: true });
  // The helpers on offer follow the model chosen, which is not one of them.
  const helpersSlot = h("span", { class: "helpers-slot" });
  const drawPicker = () => {
    const sel = selection();
    const want = labels();
    if (canDelegate) helpersSlot.replaceChildren(...[want.length ? labelledHelpers(desk, sel?.name, want) : helpersBox(desk, sel.name, count)].filter(Boolean));
    count();
    picker.update({
      desk,
      labels: want,
      selection: sel,
      onPick: (next, reset) => {
        pick(next, desk);
        drawPicker();
        sync();
        if (reset) toast("That model takes other efforts: its own default is chosen.");
      },
      // A judge carries no label, so a labelled folder's task has none.
      judge: want.length ? undefined : judgeChoice(),
      judgeDisabled: !canJudge,
      judgeHint: canJudge ? "" : `${target.name || "This computer"} does not let this window choose a task's judge.`,
      onJudge: (name) => {
        pickJudge(name, desk);
        drawPicker();
      },
    });
  };
  const options = h(
    "details",
    { class: "options", id: "new-task-options", open: optionsOpen, ...folds((open) => (optionsOpen = open)), onkeydown: (event) => { if (event.key === "Escape") options.open = false; } },
    h("summary", { class: "btn", title: "Worktree, unattended, helpers, judge and scheduling" }, "Options", optionsCount),
    h(
      "div",
      { class: "options-pop stack-md" },
      option(worktreeBox, noWorktree || "Work on a branch of its own, so nothing you or other tasks are editing is touched."),
      option(unattendedBox, "It keeps going until the work is done or a turn changes nothing. Any question is answered no."),
      helpersSlot,
      canChoose ? h("div", { class: "option option-judge" }, picker.judgeField, h("p", { class: "hint" }, "What the task's Scheme may ask for a second opinion. It answers none of your questions.")) : null,
      option(scheduleButton, "Run this task later, or on a repeat, instead of now."),
    ),
  );
  options.hidden = !worktreeBox && !unattendedBox && !scheduleButton && !canChoose;
  count();
  // Runs on chooses the host the task starts on (ADR 54): the folders, the
  // models and the choices above follow it. A host that cannot be read now
  // is offered, saying so, and the composer says why it cannot start.
  const runsOnPicker = several
    ? h(
        "label",
        { class: "runs-on", title: "The computer this task starts on, with its folders, models and keys" },
        h("span", { class: "runs-on-label" }, "Runs on"),
        h(
          "select",
          {
            id: "runs-on",
            onchange: (event) => {
              setRunsOn(event.target.value);
              renderHome(root, { ...ctx, keepTop: false });
              root.querySelector("#runs-on")?.focus();
            },
          },
          entries.map((e) => {
            const [label, why] = runsOnLabel(e);
            return h("option", { value: e.name, selected: e === target, title: why }, label);
          }),
        ),
      )
    : null;
  // The schedule draft belongs to its dialog so an ordinary Send never uses it.
  let startTask;
  const form = h(
    "form",
    {
      class: "ask",
      onsubmit: startTask = async (event, scheduling = null) => {
        event?.preventDefault();
        if (scheduling) {
          const why = unready();
          if (why) throw new Error(why);
          if (!canStart) throw new Error("This view cannot start tasks.");
        } else if (!ready()) {
          if (task.value.trim() && unready() === needsFolder) askFolder();
          return;
        }
        const text = scheduling ? scheduling.definition.message : task.value;
        // The task's page is opened when the start gets there, which can be
        // after the person went elsewhere (an image's confirm waits, then is
        // stopped): it is opened from where they started it or on its own
        // page, and never pulls them back from another.
        const from = location.hash;
        const follow = (id) => {
          if (location.hash === from || location.hash === desk.href(id)) navigate(desk.href(id));
        };
        starting = true;
        submit.disabled = true;
        let opened = scheduling?.attempt.id || "";
        let attaching = false;
        try {
          // Check timing and run content in the daemon before creating a task or worktree.
          if (scheduling) await conn.call("schedule.next", scheduling.definition);
          // A model or effort chosen on this page is sent as it is. Left
          // alone, the picker shows the default and the task starts on it, as
          // a task always did: the daemon pins its effort in the log.
          const params = { repo: st.chosen };
          const sel = canChoose ? (labels().length ? selection() : pickedOf(target.name)) : null;
          if (sel) {
            params.name = sel.name;
            if (sel.effort) params.effort = sel.effort;
          }
          // So is a judge chosen here; left alone, the task asks the
          // default of Settings, as a task always did.
          if (canJudge && !labels().length && pickedJudgeOf(target.name) !== null) params.judge = pickedJudgeOf(target.name);
          // And the helpers ticked, if any.
          const helpers = canDelegate && !labels().length ? helpersOf(desk, selection()?.name) : [];
          if (helpers.length) params.delegates = [...helpers].sort();
          // A task starts without limits; they are set on its panel, for
          // the few tasks that want one (ADR 49, amended 2026-10-27).
          if (!opened) {
            const info = await conn.call(worktree() ? "worktree.open" : "session.open", params);
            opened = info.id;
            if (scheduling) scheduling.attempt.id = opened;
          }
          // An image waits for its own confirm, which the task's page shows.
          attaching = true;
          if (files.files.some(isImage)) {
            scheduling?.close();
            follow(opened);
          }
          if (files.files.length) await files.upload(opened, target.name);
          attaching = false;
          if (scheduling) await conn.call("schedule.set", { id: opened, ...scheduling.definition });
          else await conn.call(unattendedBox && unattended ? "session.run" : "session.send", { id: opened, text });
          draft = "";
          optionsOpen = helpersOpen = unattended = false;
          // The folds on the page close with them: one drawn open a moment ago
          // has yet to be told so, and would say that it is open after this.
          for (const fold of document.querySelectorAll("#new-task-options, #new-task-helpers")) fold.open = false;
          // What was chosen stays for the next task (ADR 41, amended
          // 2026-10-27).
          if (scheduling) await desk.reload();
          else await desk.refresh();
          follow(opened);
        } catch (error) {
          if (scheduling && !attaching) {
            if (opened) desk.reload();
            throw error;
          }
          if (attaching) {
            // The task opened, but an attachment was refused (an image's
            // confirm declined) before the message went: the message waits
            // in the task's reply box, to send there with or without the
            // files, and Home starts afresh rather than asking again.
            keepDraft(opened, text);
            draft = "";
            files.clear();
            toastError(`${error.message} The message was not sent: it waits in the task's reply box.`);
            follow(opened);
          } else {
            // The daemon's refusal before any task opened says so plainly;
            // a lost connection or a timeout may have started one, so those
            // still send the person to the task list.
            const refused = !opened && !/retried|timed out|Disconnected|Connection lost|Reconnecting/i.test(error.message);
            toastError(refused ? `The task did not start: ${error.message.replace(/^[a-z]+(\.[a-z]+)+: /, "")}` : `${error.message} Nothing was retried; check the task list before starting again.`);
          }
          desk.reload();
        } finally {
          starting = false;
          sync();
        }
      },
    },
    h("label", { class: "sr-only", for: "task" }, "Describe the task"),
    task,
    files.list,
    // Where the task runs and what it talks to are one row, the same on
    // every host: Runs on, then the model's fields filling the rest. A host
    // that offers no choice shows its model in the same box, read only, so
    // the composer keeps its shape whichever host it starts on.
    h(
      "div",
      { class: "ask-setup" },
      runsOnPicker,
      canChoose
        ? picker.el
        : h(
            "div",
            { class: "model-picker" },
            h(
              "div",
              { class: "mp-controls" },
              h(
                "div",
                { class: "mp-field mp-fixed" },
                h("span", {}, "Model"),
                h(
                  "span",
                  { class: "mp-value" },
                  h("span", { class: "where", title: where }, where),
                  // A link that only answers on a linked host chooses no
                  // model there; without a word, the missing picker read
                  // as a fault. It is said in the field, so the strip
                  // keeps its height.
                  target.name && conn.live && !conn.has("session.model.set")
                    ? h("a", { class: "where-why", id: "host-model-why", href: desk.at("settings"), title: `This computer only answers on ${target.name}: its Settings say how to make your choices there` }, "Why can't I choose?")
                    : null,
                ),
              ),
            ),
          ),
    ),
    // The files, the rare choices and Send: one row, Send at its end.
    h("div", { class: "ask-bar" }, attach, options, submit),
    h("p", { class: "hint ask-hint", id: away ? "host-away-why" : null, role: "status", dataset: { hint } }, hint),
  );
  sync();

  const chips = h("div", { class: "work-in", id: "work-in" }, h("span", {}, "Work in"));
  const listed = [st.chosen, ...folders.filter((f) => f !== st.chosen)].filter(Boolean);
  for (const folder of listed.slice(0, 6)) {
    chips.append(
      h(
        "button",
        {
          type: "button",
          class: "chip",
          "aria-pressed": String(folder === st.chosen),
          title: folder,
          // A pick changes the whole top, the chips, the ask bar's folder and
          // the worktree box, so it redraws it, whatever redraw came before;
          // the chip picked keeps the focus.
          onclick: () => {
            setFolder(folder, desk);
            renderHome(root, { ...ctx, keepTop: false });
            root.querySelector("#work-in button.chip[aria-pressed=true]")?.focus();
          },
        },
        desk.folderName(folder),
        labelBadge(desk.labelsOf(folder)),
      ),
    );
  }
  // The rest are on Workspaces, each with New task here: this computer's.
  if (listed.length > 6 && !target.name) chips.append(h("a", { class: "chip", href: "#/workspaces", style: "text-decoration:none", title: "Every folder, on Workspaces" }, `${listed.length - 6} more`));
  // askFolder opens the form for a folder, saying why.
  const askFolder = () => {
    addError.textContent = needsFolder;
    adding.hidden = false;
    pathInput.focus();
  };
  // For what the daemon answers: a page gone to meanwhile is not drawn over.
  const redraw = redrawing(root, "main.home", () => renderHome(root, { ...ctx, keepTop: false }, scheduleAfterFolder));
  // Adding a folder names it; where the console may save workspaces, the
  // folder joins the list for next time.
  let scheduleAfterFolder = false;
  const adding = h("form", { class: "add-folder card", hidden: true });
  const pathInput = h("input", { class: "input", id: "add-path", placeholder: "/absolute/path/to/a/folder", spellcheck: false, autocomplete: "off", required: true });
  const nameInput = h("input", { class: "input", id: "add-name", placeholder: "for example Receipts 2026", autocomplete: "off" });
  const addError = h("p", { class: "error", role: "alert" });
  const canSave = conn.has("workspace.save");
  // A folder chosen names itself, until the person types a name.
  const chose = (path) => {
    if (nameInput.value === basename(pathInput.value)) nameInput.value = basename(path);
    pathInput.value = path;
    addError.textContent = "";
  };
  const browser = !pickFolder && conn.has("folder.list") ? folderBrowser(conn, () => pathInput.value.trim(), chose) : null;
  adding.append(
    h("div", { class: "field" }, h("label", { for: "add-path" }, "Folder"), h("div", { class: "row-actions" }, pathInput, pickFolder ? h("button", { type: "button", class: "btn", onclick: async () => { const p = await pickFolder(); if (p) { pathInput.value = p; if (!nameInput.value) nameInput.value = p.split("/").pop(); } } }, "Choose…") : null, browser?.button), browser?.box),
    canSave ? h("div", { class: "field" }, h("label", { for: "add-name" }, "Name"), nameInput) : null,
    canSave ? h("p", { class: "hint" }, "nodwyn reads, writes and organizes the files there and can run programs. Unless git has a file committed and unchanged, it keeps the previous version before changing it.") : null,
    addError,
    h("div", { class: "row-actions" }, h("button", { type: "submit", class: "btn dark" }, canSave ? "Add this folder" : "Use this folder"), h("button", { type: "button", class: "btn ghost", onclick: () => {
      adding.hidden = true;
      addError.textContent = "";
      scheduleAfterFolder = false;
    } }, "Cancel")),
  );
  adding.addEventListener("submit", async (event) => {
    event.preventDefault();
    const path = pathInput.value.trim().replace(/\/+$/, "");
    if (!path.startsWith("/")) {
      addError.textContent = "Give the folder's full path, starting with /.";
      return;
    }
    if (canSave) {
      try {
        await conn.call("workspace.save", { path, name: nameInput.value.trim(), mounts: [] });
        await desk.refreshWorkspaces();
      } catch (e) {
        addError.textContent = e.message;
        return;
      }
    }
    setFolder(path, desk);
    redraw();
  });
  chips.append(
    h(
      "button",
      {
        type: "button",
        class: "chip dashed",
        onclick: async () => {
          adding.hidden = false;
          if (pickFolder && !pathInput.value) {
            const path = await pickFolder();
            if (path) {
              pathInput.value = path;
              nameInput.value = path.split("/").pop();
            }
          }
          (pathInput.value ? nameInput : pathInput).focus();
        },
      },
      icon("plus", 14),
      "Add a folder",
    ),
  );
  // The folders are the host's the task runs on.
  if (several) chips.append(h("span", { class: "hint work-in-host" }, target.name ? `Folders on ${target.name}` : "Folders on this computer"));

  // The first run (settingUp) sets a model up with the forms of Settings ›
  // Models, which write a provider, a model and the default: all three are
  // this computer's. The forms ask the daemon and draw again when it answers: a page left
  // meanwhile is not drawn over.
  const redrawSetup = () => {
    if (root.querySelector("#first-model")) renderHome(root, { ...ctx, keepTop: false });
  };
  const top = settingUp
    ? h(
        "div",
        { class: "home-col" },
        h("h1", {}, "Let's connect nodwyn to a model"),
        h("p", { class: "lede" }, "nodwyn thinks with a language model you choose: one running on this computer or your network, or a service you have a key for. Nothing is sent anywhere until you set this up."),
        h("div", { class: "card" }, firstModel(tctx, redrawSetup)),
      )
    : h(
        "div",
        { class: "home-col" },
        h("h1", {}, "What should we get done?"),
        locked ? h("details", { class: "callout", open: true }, h("summary", {}, keysWords()), keychainForm(keys.c, { onDone: async () => {
          // The daemon said of each schedule whether locked keys hold back
          // its next run; unlocked, the list read before is out of date.
          await keys.d.reload();
          redraw();
        } })) : null,
        canStart ? form : h("div", { class: "callout plain" }, "This view can't start tasks. Use an interactive view or the terminal."),
        canStart ? chips : null,
        canStart ? adding : null,
      );

  // The composer on the page is this one now.
  files.onChange = sync;
  // Setting a model up is typed into, and any change on the desk draws the
  // page again; the composer is drawn again under the message being typed
  // when what it offers changes. The field being typed in keeps the focus,
  // as in Settings.
  const focused = root.contains(document.activeElement) && document.activeElement.id ? document.activeElement : null;
  const typing = focused ? { id: focused.id, start: focused.selectionStart, end: focused.selectionEnd } : null;
  root.replaceChildren(h("main", { class: waiting.length ? "home urgent" : "home" }, top, grid));
  drawnShape = shape;
  if (typing) {
    const node = document.getElementById(typing.id);
    node?.focus({ preventScroll: true });
    try {
      if (typing.start !== null && typing.start !== undefined) node?.setSelectionRange(typing.start, typing.end);
    } catch {
      /* not a text field */
    }
  }
  const focus = () => (root.querySelector("#keychain-pass") || task).focus();
  // Not while setting up: the keychain form beside the provider's key is not
  // the field to land in.
  if (!draft && canStart && !settingUp && document.activeElement === document.body) focus();
  if (canChoose) drawPicker();
  // New schedule on the Schedules page comes here for the Schedule dialog,
  // which starts a task with every choice above.
  if (takeNewSchedule() || openSchedule) {
    const why = settingUp ? "Set up a model on Home first." : unready() || (!scheduleButton || !canStart ? "Choose a computer that can create schedules." : "");
    if (why === needsFolder && canStart) {
      scheduleAfterFolder = true;
      askFolder();
    } else if (why) toastError(why);
    else scheduleButton.click();
  }
  current = {
    focus,
    // Redrawn when the desk changes under a page being typed into.
    refresh: () => {
      if (canChoose) drawPicker();
      sync();
    },
  };
  return current;

  function runningCard(item, desk) {
    const run = item.run?.status === "running" ? item.run : null;
    const card = h(
      "article",
      { class: "card" },
      h(
        "div",
        { class: "stack-sm" },
        h("div", { style: "display:flex;align-items:center;gap:10px" }, h("span", { class: "run-dot" }), h("a", { href: desk.href(item.id), style: "font-size:15px;font-weight:600;text-decoration:none" }, item.title || "Untitled task"), hostChip(desk)),
        h("div", { class: "card-sub", style: "padding-left:18px" }, run ? `${run.unattended ? "Unattended run" : "Run"} · ${desk.folderName(desk.project(item))}` : `Working · ${desk.folderName(desk.project(item))}`),
      ),
    );
    if (run) {
      const deadline = run.deadline && !run.deadline.startsWith("0001-") ? new Date(run.deadline).getTime() : null;
      const left = deadline === null ? null : deadline - Date.now();
      const meter = (label, value, pct) =>
        h("div", { class: "meter" }, h("div", { class: "meter-head" }, h("span", {}, label), h("span", {}, value)), h("div", { class: "meter-track" }, h("div", { class: "meter-fill", style: `width:${Math.max(0, Math.min(100, pct))}%` })));
      card.append(h("div", { class: "meters" }, meter("Turns", run.max_turns > 0 ? `${run.turns} / ${run.max_turns}` : `${run.turns} · no limit`, run.max_turns > 0 ? (run.turns / run.max_turns) * 100 : 0), meter("Time left", left === null ? "no limit" : left > 0 ? minutes(left) : "expired", 0)));
    }
    card.append(h("div", { class: "card-foot" }, icon("folder", 15), h("span", { class: "mono", style: "color:var(--ink)" }, shortPath(desk.project(item), desk.home)), item.worktree ? h("span", { class: "mono branch" }, item.worktree.branch) : null, h("span", { style: "margin-left:auto" }, `active ${ago(item.last_event)}`)));
    return card;
  }
}
