// The task view: one session's conversation with its plan and its approval
// inline, and beside it, in tabs, the changes, this turn's budget, the
// project notes and the workspace. Every figure comes from the log or from
// session.info; a panel with no source says so instead of guessing.
//
// This file keeps the conversation's state and applies its events; the
// heading, the composer, the side panel and its panels, the plan, the
// review and the inspectors are modules of their own whose methods are
// mixed into TaskView below (mix), each sharing the view's `this`.
import { h, icon, toast, toastError } from "./dom.js";
import { Transcript } from "./transcript.js";
import { askCard, shortcut } from "./prompts.js";
import { noticeOffer } from "./notices.js";
import { Attachments } from "./attach.js";
import { ModelPicker } from "./modelpicker.js";
import { drafts, views, fitReply, composerMethods } from "./taskcomposer.js";
import { headMethods } from "./taskhead.js";
import { asideMethods } from "./taskaside.js";
import { changesMethods } from "./taskchanges.js";
import { statsMethods } from "./taskstats.js";
import { planMethods } from "./taskplan.js";
import { reviewMethods } from "./taskreview.js";
import { inspectorMethods } from "./taskinspect.js";
import { documentMethods } from "./taskdocument.js";

export class TaskView {
  constructor(conn, desk, navigate) {
    this.conn = conn;
    this.desk = desk;
    this.navigate = navigate;
    this.item = null;
    this.version = 0;
    this.loading = false;
    this.subscribed = false;
    this.queued = [];
    this.seen = new Map();
    this.historyCursor = 0;
    this.historyThrough = 0;
    this.olderLoading = false;
    this.prompts = new Map(); // live prompt events by ID, in arrival order
    this.resolved = new Set();
    this.held = []; // messages waiting behind the running response, whoever queued them (takeQueue)
    this.queueRevision = 0; // the revision of the daemon's queue this.held shows
    this.info = null;
    this.totalSnapshot = null;
    this.infoVersion = 0; // only the newest session.info read may redraw this task
    this.approveAllPending = null;
    // The task's limits panel: a change on its way, the limit being typed
    // ({key, draft}) and whether the kinds to add are shown.
    this.limitsPending = false;
    this.limitEdit = null;
    this.limitMenu = false;
    this.notes = null;
    this.index = null; // index.status: the project's repository index, or null when unknown
    // The project notes being edited, or null when they are not. Every
    // event redraws the side panel, so the field is drawn from here and
    // what was typed outlives the redraw.
    this.notesDraft = null;
    // A worktree review keeps its diff and drafts here, so closing the centre
    // view or redrawing it for an event does not discard the reader's work.
    this.review = null;
    this.kept = 0; // its latest turn that has the folder kept before it
    this.undoLast = null; // the offer to undo that turn, beside the changes
    // The Changes panel's open History lists, by path: what versions.list
    // answered, or an empty record while it has not. Every event redraws the
    // panel, so each list is drawn from here and outlives the redraw.
    this.histories = new Map();
    this.changeOpen = new Set();
    this.comparisons = new Map();
    this.inspecting = null;
    this.document = null; // the document open in the centre (taskdocument.js)
    this.operations = new Map(); // guarded operation id -> handler
    this.early = new Map(); // results that arrived before their id
    this.arrived = []; // results whose work has not ended yet
    this.busy = false;
    this.acting = false;
    this.renaming = false; // the heading is a field for the task's name
    this.deleting = false; // the heading asks whether to delete the task
    this.menuOpen = false; // the heading's menu of rarer actions is open
    this.renameBox = null;
    this.uploading = false; // attachments on their way, an image perhaps waiting for its confirm
    this.changing = false; // a model or effort is being changed (session.model.set)
    this.judging = false; // the judge is being changed (session.judge.set)
    this.modelChanged = false; // a choice made between turns, which the next message is the first to use
    this.logModel = null; // the model and effort the log last names, for a task that is not open
    this.timer = 0;
    this.streams = [];
    this.streamFrame = 0;
    this.failed = false; // the last load failed: the view is not to be kept
    this.scroll = null; // where the conversation was when another page was shown
    this.root = h("div", { class: "task" });
    this.unlisten = conn.onEvent((frame) => this.onFrame(frame));
    views.add(this);
    this.onKey = (event) => {
      if (!this.root.isConnected || this.inspecting || !this.item || this.loading) return;
      shortcut(this.el?.transcript.querySelector(".ask-card"), event);
    };
    document.addEventListener("keydown", this.onKey);
    this.onAway = (event) => {
      if (!this.menuOpen || event.target.closest?.(".more")) return;
      this.menuOpen = false;
      this.root.querySelector(".more")?.removeAttribute("open");
    };
    document.addEventListener("click", this.onAway);
  }

  // ---------- lifecycle ----------
  // open reads task id's conversation. The load in progress is kept, so
  // whoever started it, or a list refresh that reopened the view, can be
  // waited for (resume).
  open(id) {
    this.opening = this.load(id);
    return this.opening;
  }
  async load(id) {
    this.clearStreams();
    const version = ++this.version;
    clearTimeout(this.totalsTimer);
    this.totalsTimer = 0;
    delete this.root.dataset.loaded;
    const previous = this.item;
    if (previous) drafts.set(previous.id, this.el?.reply.value || "");
    if (previous?.open && previous.id !== id) this.conn.call("session.unsubscribe", { id: previous.id }).catch(() => {});
    let item = this.desk.sessions.get(id);
    if (!item) {
      await this.desk.reload();
      if (version !== this.version) return;
      item = this.desk.sessions.get(id);
    }
    if (!item) {
      this.root.replaceChildren(h("div", { class: "page" }, h("div", { class: "page-col" }, h("h1", {}, "No such task"), h("p", { class: "lede" }, "It may have been started by a daemon that is no longer running."), h("div", {}, h("a", { class: "btn", href: "#/" }, "Home")))));
      return;
    }
    this.item = item;
    // Whether the task was open when its conversation was read: a load that
    // failed is read again when the task opens since (app.js), not at every
    // change of the list.
    this.loadedOpen = !!item.open;
    this.loading = true;
    this.subscribed = false;
    this.failed = false;
    this.scroll = null;
    this.queued = [];
    this.seen = new Map();
    this.historyCursor = 0;
    this.historyThrough = 0;
    this.olderLoading = false;
    this.prompts = new Map();
    this.resolved = new Set();
    this.held = [];
    this.queueRevision = 0;
    this.queuing = false;
    this.info = null;
    this.totalSnapshot = null;
    this.infoVersion++;
    this.switching = false;
    this.approveAllPending = null;
    this.limitsPending = false;
    this.limitEdit = null;
    this.limitMenu = false;
    this.notes = null;
    this.index = null;
    // What was written for a review or for the notes outlives a reload of the
    // same task (a failed send or answer reloads it): only another task starts
    // without it, as the reply box's draft does.
    if (previous?.id !== id) {
      this.notesDraft = null;
      this.review = null;
      this.kept = 0;
      this.undoLast = null;
    } else if (this.review) Object.assign(this.review, { loading: false, sending: false, refresh: true });
    this.histories.clear();
    this.changeOpen.clear();
    this.comparisons.clear();
    this.inspecting = null;
    this.document = null;
    this.renaming = false;
    this.deleting = false;
    this.changing = false;
    this.modelChanged = false;
    this.logModel = null;
    this.operations.clear();
    this.early.clear();
    this.arrived = [];
    this.busy = !!item.busy;
    this.build();
    this.el.reply.value = drafts.get(id) || "";
    this.header();
    this.aside();
    this.controls();
    // A long log takes a while to read: the conversation says so until its
    // first event is drawn (render removes a placeholder).
    this.loadingNote = h("p", { class: "hint", role: "status", dataset: { placeholder: "1" } }, "Loading the conversation…");
    this.el.transcript.prepend(this.loadingNote);
    try {
      let page,
        pending = [],
        busy = item.busy;
      if (item.open) {
        const snapshot = await this.conn.call("session.subscribe", { id, after: 0, limit: 500, ...(this.conn.has("log.runs") ? { latest_run: true } : {}) });
        if (version !== this.version) return;
        this.subscribed = true;
        page = snapshot.page;
        pending = snapshot.pending || [];
        busy = snapshot.busy;
        // What waits behind the running response, whichever client queued
        // it; an older daemon says nothing, and the list is this page's own.
        if (snapshot.queue) this.takeQueue(snapshot.queue);
      } else page = await this.conn.call("log.read", { id, after: 0, limit: 500, ...(this.conn.has("log.runs") ? { latest_run: true } : {}) });
      if (version !== this.version) return;
      this.historyCursor = page.run?.seq || 0;
      this.historyThrough = page.through;
      // The inherited setup feeds the current model and gauges without
      // inserting old choices into this run's conversation.
      for (const event of page.context || []) {
        this.seen.set(event.seq, event);
        if (["session.start", "session.resume", "session.model"].includes(event.kind)) this.noteModel(event.kind, event.payload || {});
      }
      if (page.earlier) this.historyButton();
      const through = page.through;
      let truncated = false;
      for (;;) {
        if (version !== this.version) return;
        for (const event of page.events) this.render(event);
        truncated ||= page.truncated;
        if (!page.more) break;
        page = await this.conn.call("log.read", { id, after: page.next, through, limit: 500 });
      }
      if (version !== this.version) return;
      this.truncated = truncated;
      this.busy = busy;
      this.loading = false;
      this.loadingNote.remove();
      this.placePlan();
      for (const event of pending) this.render(event);
      for (const event of this.queued) this.render(event);
      this.queued = [];
      const details = Promise.all([item.open ? this.loadInfo() : null, this.loadNotes(), this.loadIndex(), this.loadTotals()]);
      if (this.transcript.empty) this.el.transcript.prepend(h("p", { class: "hint", dataset: { placeholder: "1" } }, item.open ? "Nothing yet. Say what you want done." : "This task has no conversation."));
      this.el.transcript.scrollTop = this.el.transcript.scrollHeight;
      this.refreshAll();
      this.focusReply();
      // The browser checks wait for this mark before they look at a task:
      // its conversation, its details and its notes are drawn.
      await details;
      if (version === this.version) {
        if (!this.subscribed && this.desk.sessions.get(id)?.open && this.conn.has("session.subscribe")) return this.open(id);
        this.root.dataset.loaded = "";
      }
    } catch (error) {
      if (version !== this.version) return;
      // A failed load must not enable sending against uncertain state, and
      // says so where the conversation would be, with a way to try again.
      this.loading = true;
      this.failed = true;
      this.queued = [];
      this.loadingNote.remove();
      this.el.transcript.prepend(
        h(
          "div",
          { class: "callout load-failed", role: "alert" },
          h("div", { class: "stack-sm" }, h("strong", {}, "This conversation could not be loaded."), h("span", {}, error.message)),
          h("button", { type: "button", class: "btn small", onclick: () => this.open(id) }, "Retry"),
        ),
      );
      this.header();
      this.controls();
    }
  }
  historyButton() {
    const button = h("button", { type: "button", class: "btn small earlier-runs", onclick: () => this.loadEarlierRuns() }, "Earlier runs");
    this.el.transcript.prepend(button);
    this.historyControl = button;
  }
  // Earlier runs start as previews. Opening one reads only its fixed range,
  // into its own renderer, so historical choices cannot change the live task.
  async loadEarlierRuns() {
    if (this.olderLoading || !this.item) return;
    const version = this.version, id = this.item.id;
    this.olderLoading = true;
    const button = this.historyControl;
    button.disabled = true;
    button.textContent = "Loading earlier runs…";
    try {
      const page = await this.conn.call("log.runs", { id, before: this.historyCursor, through: this.historyThrough, limit: 5 });
      if (version !== this.version) return;
      const scroll = this.el.transcript;
      const anchor = button.nextElementSibling;
      const top = anchor?.getBoundingClientRect().top;
      const fragment = document.createDocumentFragment();
      for (const run of [...page.runs].reverse()) fragment.append(this.earlierRun(run, version, id));
      button.after(fragment);
      this.historyCursor = page.before;
      button.hidden = !page.more;
      if (anchor && top !== undefined) scroll.scrollTop += anchor.getBoundingClientRect().top - top;
    } catch (error) {
      if (version === this.version) toastError(`Could not read earlier runs: ${error.message}`);
    } finally {
      if (version === this.version) {
        this.olderLoading = false;
        button.disabled = false;
        button.textContent = "Earlier runs";
      }
    }
  }
  earlierRun(run, version, id) {
    const body = h("div", { class: "run-transcript" });
    const state = h("p", { class: "hint" });
    const retry = h("button", { type: "button", class: "btn small", hidden: true, onclick: () => load() }, "Retry loading this run");
    const preview = h("p", { class: "run-preview" }, run.reply || "No reply recorded.");
    const detail = h("details", { class: "earlier-run", dataset: { run: String(run.seq) } },
      h("summary", {}, h("span", {}, `Run · ${new Date(run.ts).toLocaleString()}`), preview), state, retry, body);
    let loading = false, loaded = false;
    const load = async () => {
      if (loading || loaded || version !== this.version) return;
      loading = true; retry.hidden = true; state.textContent = "Loading this run…";
      const events = [];
      try {
        let after = run.seq - 1;
        for (;;) {
          const page = await this.conn.call("log.read", { id, after, through: run.through, limit: 500 });
          if (version !== this.version) return;
          events.push(...page.events);
          if (!page.more) break;
          if (page.next <= after) throw new Error("The history page did not advance.");
          after = page.next;
        }
        const transcript = new Transcript(body);
        for (const event of events) transcript.render(event);
        transcript.end();
        loaded = true; detail.dataset.loaded = ""; state.textContent = "";
      } catch (error) {
        if (version === this.version) {
          state.textContent = `Could not read this run: ${error.message}`;
          retry.hidden = false;
        }
      } finally { loading = false; }
    };
    detail.addEventListener("toggle", () => { if (detail.open) load(); });
    return detail;
  }
  // leave stops showing the task; with unsubscribe false it leaves the
  // subscription alone, as on a new connection, which never had it.
  leave(unsubscribe = true) {
    this.clearStreams();
    if (this.item) drafts.set(this.item.id, this.el?.reply.value || "");
    if (unsubscribe && this.item?.open && this.conn.live) this.conn.call("session.unsubscribe", { id: this.item.id }).catch(() => {});
    this.version++;
    clearTimeout(this.totalsTimer);
    this.totalsTimer = 0;
    this.item = null;
    clearInterval(this.timer);
  }
  // dispose ends the view for good: it stops listening, and leaves its task.
  dispose(unsubscribe = true) {
    this.leave(unsubscribe);
    views.delete(this);
    this.unlisten();
    document.removeEventListener("keydown", this.onKey);
    document.removeEventListener("click", this.onAway);
  }
  // keeps says whether this view can be shown again for task id as it is,
  // without reading the conversation again: the task is open and still
  // subscribed here, so every event since reached the view, and nothing
  // failed to load. Provisional fragments may still be waiting to be drawn.
  keeps(id) {
    return this.item?.id === id && !!this.item.open && this.subscribed && !this.failed && this.conn.live;
  }
  // park takes the view off screen and keeps its subscription. Recorded
  // events keep drawing; provisional fragments wait until they are needed.
  park() {
    if (!this.el || !this.item) return;
    this.flushStreams();
    drafts.set(this.item.id, this.el.reply.value || "");
    const t = this.el.transcript;
    this.scroll = { top: t.scrollTop, end: t.scrollHeight - t.scrollTop - t.clientHeight < 120 };
    clearInterval(this.timer);
    // A key being typed is never kept off screen: switching tasks clears it,
    // as it always did (browser.md).
    for (const input of this.root.querySelectorAll("input[type=password]")) input.value = "";
  }
  // show puts a kept view back on screen with the list's newest word on the
  // task, where its conversation was, or at its end if it followed it.
  show(fresh) {
    if (fresh && this.item) Object.assign(this.item, { open: fresh.open, run: fresh.run, title: fresh.title, archived: fresh.archived, worktree: fresh.worktree, schedule: fresh.schedule });
    this.flushStreams();
    this.refreshAll();
    // Settings may have changed what the task's details say while it was
    // off screen (Don't ask offered or taken away): read them again.
    if (this.item?.open && !this.loading) this.loadInfo();
    const t = this.el.transcript;
    t.scrollTop = !this.scroll || this.scroll.end ? t.scrollHeight : this.scroll.top;
    this.scroll = null;
    this.focusReply();
  }
  // focusReply puts the focus in the message box once the switch is drawn,
  // on the next frame so the box is in the new layout: a word typed now
  // goes to the task's reply. A load that failed, or a view whose box is
  // hidden or disabled, has nothing to answer in yet. A question that is
  // waiting is answered from its card, not the box: its keyboard answers
  // (y, n, …) would be typed as text if the focus were in a field, so the
  // box stays out of the way while one is up.
  focusReply() {
    if (this.failed || this.el?.form.hidden || this.el?.reply.disabled || this.activePrompt()) return;
    setTimeout(() => this.el?.reply?.focus(), 0);
  }
  // Totals come from the durable log's index, even for a closed task. A
  // response for an older task cannot overwrite the one now being shown.
  async loadTotals() {
    if (!this.item || !this.conn.has("session.totals")) return;
    const version = this.version;
    if (this.totalsRead?.version === version) {
      this.totalsRead.dirty = true;
      return this.totalsRead.promise;
    }
    const read = { version, dirty: false };
    this.totalsRead = read;
    read.promise = (async () => {
      try {
        do {
          read.dirty = false;
          const totals = await this.conn.call("session.totals", { id: this.item.id });
          if (version !== this.version) return;
          this.totalSnapshot = totals;
          this.aside();
        } while (read.dirty);
      } catch (error) {
        if (version === this.version) {
          this.totalSnapshot = null;
          toastError(`Could not read totals: ${error.message}`);
          this.aside();
        }
      } finally {
        if (this.totalsRead === read) this.totalsRead = null;
      }
    })();
    return read.promise;
  }
  scheduleTotals() {
    if (!this.conn.has("session.totals") || this.totalsTimer) return;
    this.totalsTimer = setTimeout(() => {
      this.totalsTimer = 0;
      this.loadTotals();
    }, 40);
  }
  async loadInfo() {
    const version = this.version;
    const infoVersion = ++this.infoVersion;
    try {
      const info = await this.conn.call("session.info", { id: this.item.id });
      if (version === this.version && infoVersion === this.infoVersion) {
        this.info = info;
        this.aside();
        this.header();
        this.controls();
      }
    } catch {
      /* a closed session has no current details */
    }
  }
  // loadIndex reads what the project's repository index holds (ADR 50),
  // nodwyn's own data like the notes: the Workspace panel says so.
  async loadIndex() {
    if (!this.conn.has("index.status") || !this.item?.repo) return;
    const version = this.version;
    try {
      const index = await this.conn.call("index.status", { repo: this.desk.project(this.item) });
      if (version === this.version) {
        this.index = index;
        this.aside();
      }
    } catch {
      this.index = null;
    }
  }
  async loadNotes() {
    if (!this.conn.has("notes.read") || !this.item?.repo) return;
    const version = this.version;
    try {
      // Notes are the project's: a task in a worktree has its repository's.
      const notes = await this.conn.call("notes.read", { repo: this.desk.project(this.item) });
      if (version === this.version) {
        this.notes = notes.text;
        this.aside();
      }
    } catch {
      this.notes = null;
    }
  }

  // ---------- events ----------
  onFrame(frame) {
    if (!this.item) return;
    if ((frame.method === "session.closed" || (frame.method === "session.event" && frame.params?.kind === "session.closed")) && frame.params?.id === this.item.id) {
      this.flushStreams();
      this.item.open = false;
      this.subscribed = false;
      this.busy = false;
      this.prompts.clear();
      this.held = [];
      this.drawHeld();
      this.deliver();
      this.scheduleTotals();
      this.refreshAll();
      if (this.root.isConnected) toast("This task was closed. Its conversation is kept.");
      return;
    }
    if (frame.method !== "session.event" || frame.params?.id !== this.item.id || frame.params.kind === "session.state") return;
    if (this.loading) this.queued.push(frame.params);
    else {
      if (frame.params.kind === "stream.text" || frame.params.kind === "stream.thinking") {
        this.queueStream(frame.params);
        return;
      }
      // A recorded reply or a question must follow every preceding fragment,
      // even when a background tab has stopped receiving animation frames.
      this.flushStreams();
      this.render(frame.params);
      this.refreshAll();
    }
  }
  // Fragments change only the transcript. Joining them before the next
  // frame avoids rebuilding the heading and every panel for each token.
  queueStream(event) {
    let last = this.streams.at(-1);
    if (!last || last.kind !== event.kind) {
      last = { kind: event.kind, chunks: [] };
      this.streams.push(last);
    }
    last.chunks.push(event.payload?.Text ?? event.payload?.text ?? "");
    // A kept view is caught up when shown, or before the next non-stream
    // event; drawing its provisional text while detached serves no reader.
    if (!this.streamFrame && this.root.isConnected) this.streamFrame = requestAnimationFrame(() => this.flushStreams());
  }
  clearStreams() {
    cancelAnimationFrame(this.streamFrame);
    this.streamFrame = 0;
    this.streams = [];
  }
  flushStreams() {
    const streams = this.streams;
    this.clearStreams();
    if (!streams.length) return;
    const view = this.el.transcript;
    const follow = this.root.isConnected && view.scrollHeight - view.scrollTop - view.clientHeight < 120;
    view.querySelector(":scope > [data-placeholder]")?.remove();
    for (const stream of streams) this.transcript.render({ kind: stream.kind, payload: { Text: stream.chunks.join("") } });
    this.placePlan();
    const placed = this.placePrompt();
    if (follow && !placed) view.scrollTop = view.scrollHeight;
  }
  render(event) {
    if (event.seq && this.seen.has(event.seq)) return;
    // Live notifications carry no timestamp; the arrival time stands in.
    if (event.seq && !event.ts) event.ts = new Date().toISOString();
    if (event.seq) {
      this.seen.set(event.seq, event);
      if (!this.loading) this.scheduleTotals();
    }
    const p = event.payload || {};
    const view = this.el.transcript;
    const follow = view.scrollHeight - view.scrollTop - view.clientHeight < 120;
    view.querySelector(":scope > [data-placeholder]")?.remove();
    if (p.prompt_id && ["guard.decision", "turn.checkpoint", "cred.register", "run.checkpoint", "setting.change"].includes(event.kind)) this.resolve(p.prompt_id);
    // "Don't ask" switched, here or on another screen: show it as it is.
    if (event.kind === "approval.change" && p.kind === "all" && !this.loading && this.item?.open) this.loadInfo();
    // A name given here or on another screen: the list and the heading follow.
    if (event.kind === "session.title" && !this.loading) this.desk.reload();
    // A model or effort chosen here or on another screen, or applied as a
    // response ended: the picker shows what the conversation has now.
    if ((event.kind === "schedule.run" || event.kind === "session.schedule" || event.kind === "session.model" || event.kind === "session.judge") && !this.loading && this.item?.open) this.loadInfo();
    // A run started, went on or ended, here or on another screen: the
    // heading and the reply box follow the list's word on it.
    if ((event.kind === "run.state" || event.kind === "run.turn") && !this.loading) this.desk.reload();
    // Limits set here or on another screen: the panel and the budget follow.
    if (event.kind === "session.limits" && !this.loading && this.item?.open) this.loadInfo();
    // The repository's index built or refreshed: Details says so.
    if (event.kind === "index.update" && !this.loading) this.loadIndex();
    if (event.kind === "session.start" || event.kind === "session.resume" || event.kind === "session.model") this.noteModel(event.kind, p);
    if (event.kind === "user.msg") this.modelChanged = false;
    // The folder was kept before this turn: there is something to review.
    if (event.kind === "turn.snapshot") this.kept = p.turn;
    switch (event.kind) {
      case "prompt.confirm":
      case "prompt.secret":
      case "prompt.choice":
        // A request is not a turn: an image's confirm comes before any, and
        // no idle follows its answer. Only a status says a turn runs, or the
        // page stayed Working with nothing to stop.
        if (!this.resolved.has(p.ID)) {
          this.prompts.set(p.ID, event);
          if (!this.desk.firstSeen.has(p.ID)) this.desk.firstSeen.set(p.ID, Date.now());
        }
        break;
      case "status": {
        const state = p.State ?? p.state;
        if (state === "idle") {
          this.busy = false;
          // Idle does not say the queue is empty: the daemon announces
          // every queue change, including each start and a Stop's discard,
          // and those events alone govern this.held. Clearing it here
          // would drop messages still waiting whenever an idle report
          // arrived between turns, with no queue event to restore them.
          this.transcript.end();
          for (const id of this.prompts.keys()) this.resolved.add(id);
          this.prompts.clear();
          // A choice made while the response ran has applied, or said why it
          // could not: the state has it now.
          if (!this.loading && this.item?.open) this.loadInfo();
          // What the turn changed is in the review once it has been
          // opened, without asking for a refresh.
          if (this.review?.files && !this.loading && this.item?.open) this.loadReview();
        } else this.busy = true;
        this.statusDetail = p.Detail ?? p.detail ?? "";
        this.deliver();
        break;
      }
      case "user.msg":
      case "eval.req":
        if (!this.loading) this.busy = true;
        this.deliver();
        if (event.kind === "user.msg" || (event.kind === "harness.msg" && p.correction)) this.releaseHeld(p.text);
        this.transcript.render(event);
        break;
      case "policy.result":
        this.arrived.push(p);
        break;
      case "prompt.closed":
        this.resolve(p.ID);
        break;
      case "queue":
        this.takeQueue(p);
        break;
      default:
        this.transcript.render(event);
    }
    this.placePlan();
    const placed = this.placePrompt();
    if (follow && !placed) view.scrollTop = view.scrollHeight;
  }
  resolve(id) {
    this.resolved.add(id);
    this.prompts.delete(id);
  }
  activePrompt() {
    for (const event of this.prompts.values()) if (!this.resolved.has(event.payload.ID)) return event;
    return null;
  }
  // The pending prompt is drawn at the end of the conversation, where the
  // work stopped to ask.
  placePrompt() {
    const view = this.el.transcript;
    const active = this.activePrompt();
    this.transcript.waiting(!!active);
    const current = view.querySelector(":scope > .ask-card");
    if (current && current.dataset.prompt === active?.payload.ID) {
      view.append(current);
      return false;
    }
    current?.remove();
    if (!active) return false;
    const id = active.payload.ID;
    const card = askCard(active, {
      methods: this.conn.methods,
      readOnly: !this.conn.has("session.answer"),
      since: this.desk.firstSeen.get(id),
      who: this.who(),
      reply: (method, params) => this.answer(id, method, params),
    });
    card.append(noticeOffer() || "");
    view.append(card);
    // On a phone the card opens at its title; elsewhere the conversation
    // follows to its end, where the card is.
    if (window.matchMedia("(max-width: 760px)").matches) requestAnimationFrame(() => card.scrollIntoView({ block: "start" }));
    else view.scrollTop = view.scrollHeight;
    return true;
  }
  who() {
    const peer = this.conn.hello?.peer || "";
    const via = / via (\S+)/.exec(peer);
    return via ? via[1].replace(/^web:/, "") : "";
  }
  async answer(promptID, method, params) {
    if (this.acting || !this.item) return;
    const item = this.item,
      version = this.version;
    this.acting = true;
    this.controls();
    try {
      await this.conn.call(method, { id: item.id, prompt_id: promptID, ...params });
      if (version === this.version) {
        this.resolve(promptID);
        this.placePrompt();
      }
    } catch (error) {
      toastError(`${error.message} Nothing was retried; check the conversation before answering again.`);
      // Never reuse an uncertain prompt or keep typed secrets after an error.
      if (version === this.version && this.conn.live) this.open(item.id);
    } finally {
      this.acting = false;
      this.controls();
      // The card answered held the focus, and it is gone: the reply box
      // takes it, so the next answer is not a key typed into the page.
      if (!this.el?.transcript.contains(document.activeElement)) this.focusReply();
    }
  }

  // ---------- layout ----------
  build() {
    const transcript = h("div", { class: "transcript", "aria-label": "Conversation", "aria-live": "polite" });
    const reply = h("textarea", {
      id: "reply",
      rows: 1,
      placeholder: "Steer it, or answer in words…",
      oninput: () => {
        fitReply(reply);
        drafts.set(this.item.id, reply.value);
        this.controls();
      },
      onkeydown: (event) => {
        if (event.key === "Enter" && !event.shiftKey && !event.isComposing && !event.altKey) {
          event.preventDefault();
          form.requestSubmit();
        }
      },
    });
    const send = h("button", { type: "submit", class: "send-round", "aria-label": "Send" }, icon("up", 16, 2));
    // Sending while a response runs steers it; Queue explicitly waits for
    // the response to finish instead.
    const queue = h("button", { type: "button", id: "reply-queue", class: "btn small", title: "Send this when the response ends", onclick: () => this.sendLater("queue") }, "Queue");
    const interrupt = h("button", { type: "button", id: "reply-interrupt", class: "btn small", title: "Stop this response and send immediately", onclick: () => this.sendLater("steer") }, "Interrupt");
    const later = h("div", { class: "reply-later", hidden: true }, queue, interrupt);
    // What was queued or steered and has not started yet.
    const held = h("div", { class: "queued-list", id: "queued-list", hidden: true, "aria-label": "Queued messages" });
    // Files chosen but not yet sent survive a reload of the same task.
    const kept = this.files?.task === this.item?.id ? this.files.files : [];
    this.files = new Attachments(() => this.controls());
    this.files.task = this.item?.id;
    this.files.files = kept;
    // "Don't ask" is the session's, in Go: no Scheme reaches it, and only
    // this computer turns it on (session.approve_all; a paired device may
    // turn it off, and shows the box only while it is on), and only once
    // Settings › General › Approvals offers it (approve_all_offered; ADR 17, amended
    // 2026-10-05).
    const dontAsk = h(
      "label",
      { class: "dont-ask", title: "Writes and commands in this task are approved without asking until you uncheck this or the task closes. Protected files written by the model's file tools, writes that look like a key and commands built from tool output still ask, but a command that changes a protected file runs; what the guard refuses stays refused." },
      h("input", { type: "checkbox", onchange: (event) => this.setApproveAll(event.target.checked) }),
      h("span", {}, "Don't ask: approve writes and commands"),
    );
    // The next message starts a run nobody answers (session.run). It is
    // chosen for each message, and offered while the task is at rest.
    const unattended = h(
      "label",
      { class: "dont-ask", id: "reply-unattended", title: "nodwyn keeps going turn after turn until the work is done or a turn changes nothing. Any question is answered no, or, with Don't ask on, an ordinary one yes. Afterwards the task is a chat again." },
      h("input", { type: "checkbox", onchange: () => this.controls() }),
      h("span", {}, "Run unattended"),
    );
    // The model and effort the next message is answered with, changeable
    // here at any time: while a response runs the change waits for its end.
    const picker = new ModelPicker("task-model", { compact: true });
    // The models this task's model may hand work to, chosen when it opened.
    const helpers = h("span", { class: "task-helpers", id: "task-helpers", hidden: true, title: "Chosen when the task started; labels can be edited in Settings › Models at any time" });
    const opts = h("div", { class: "reply-opts" }, picker.el, helpers, dontAsk, unattended);
    picker.el.hidden = true;
    const form = h(
      "form",
      { class: "reply", onsubmit: (event) => { event.preventDefault(); this.send(); } },
      h("label", { class: "sr-only", for: "reply" }, "Reply to nodwyn"),
      h("div", { class: "reply-body" }, this.files.list, reply, opts),
      this.files.button(),
      later,
      send,
    );
    const main = h("div", { class: "task-main" }, transcript, held, form);
    const inspector = h("div", { class: "inspector-view", id: "task-inspector", hidden: true });
    main.append(inspector);
    const side = h("aside", { class: "task-aside", "aria-label": "Task details" });
    const head = h("header", { class: "task-head" });
    this.root.replaceChildren(head, h("div", { class: "task-body" }, main, side));
    this.picker = picker;
    this.el = { head, transcript, reply, send, queue, interrupt, later, held, form, side, inspector, main, dontAsk, unattended, helpers };
    this.transcript = new Transcript(transcript);
    this.transcript.onUndo = (turn, holder, idle) => this.undoTurn(turn, holder, idle);
  }
  // undoTurn puts the folder back as it was before a turn (ADR 65), when
  // the task is open and idle: the daemon refuses it during a turn.
  // With redo it puts back what the latest undo of the turn replaced, which
  // is offered where the undo was.
  async undoTurn(turn, holder, idle, redo = false) {
    if (!this.item?.open || !this.conn.has("session.undo_turn")) {
      toastError("Resume the task to undo a turn.");
      idle();
      return;
    }
    holder.replaceChildren(h("span", { class: "hint" }, redo ? "Putting the changes back…" : "Undoing…"));
    try {
      const started = await this.conn.call("session.undo_turn", { id: this.item.id, turn, ...(redo ? { redo } : {}) });
      this.expect(started.operation_id, (result) => {
        idle();
        if (result.Err) toastError(redo ? `Not put back: ${result.Err}` : `Not undone: ${result.Err}`);
        else toast(redo ? "The changes are back." : "The folder is back as it was before that message.");
        // A review on screen shows what was just put back.
        if (this.review?.files) this.loadReview();
        if (result.Err || redo) return;
        holder.replaceChildren(
          h("span", { class: "hint" }, "Undone."),
          h("button", { type: "button", class: "btn small ghost", onclick: () => this.undoTurn(turn, holder, idle, true) }, "Put the changes back"),
        );
      });
    } catch (error) {
      idle();
      toastError(error.message);
    }
  }
  refreshAll() {
    this.header();
    this.aside();
    this.controls();
    clearInterval(this.timer);
    // A view kept off screen draws its events but counts no seconds.
    if (this.busy && this.root.isConnected)
      this.timer = setInterval(() => {
        this.meters();
        this.tickTotals();
      }, 1000);
  }

  // ---------- the log every panel reads ----------
  // events is the conversation in log order. Every panel reads it on each
  // redraw, so it is sorted once per new event, and the same list, which
  // nothing changes, is handed out until one arrives.
  events() {
    if (this.sorted?.from !== this.seen || this.sorted.size !== this.seen.size) this.sorted = { from: this.seen, size: this.seen.size, list: [...this.seen.values()].sort((a, b) => a.seq - b.seq) };
    return this.sorted.list;
  }
  lastTurn() {
    const events = this.events();
    const start = events.findLastIndex((e) => e.kind === "user.msg" || e.kind === "eval.req");
    return start < 0 ? null : { start: events[start], tail: events.slice(start + 1) };
  }
  // expect pairs a guarded operation's result event with its handler; the
  // event can arrive before the call that started it returns.
  expect(id, handler) {
    const early = this.early.get(id);
    if (early) {
      this.early.delete(id);
      handler(early);
    } else this.operations.set(id, handler);
  }
  // deliver hands over the results that arrived, once the work that made
  // them has ended. An operation is a turn of the session's, and its result
  // comes before that turn's end: shown at once, it offered buttons (Reload
  // file, Put the changes back) that were refused until the task was idle. A
  // message waiting behind the operation starts the next turn with no idle
  // between, so that turn's first event delivers too.
  deliver() {
    for (const result of this.arrived.splice(0)) this.operationResult(result);
  }
  operationResult(result) {
    const handler = this.operations.get(result.ID);
    if (handler) {
      this.operations.delete(result.ID);
      handler(result);
    } else this.early.set(result.ID, result);
  }
}

// mix puts each module's methods on TaskView. Two modules defining one name
// would let the later silently replace the earlier, so a duplicate throws
// as the console loads, which every browser check sees.
function mix(cls, ...parts) {
  for (const part of parts)
    for (const [name, method] of Object.entries(part)) {
      if (name in cls.prototype) throw new Error(`TaskView.${name} is defined twice`);
      cls.prototype[name] = method;
    }
}
mix(TaskView, composerMethods, headMethods, asideMethods, changesMethods, statsMethods, planMethods, reviewMethods, inspectorMethods, documentMethods);

