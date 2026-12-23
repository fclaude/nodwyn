// The review of a task's changes: a task in a worktree of its own shows what
// it changed since its base (ADR 34), and one in the folder itself what
// changed since its first message (ADR 65, amended 2026-12-21), and the reader's comments go to it as one message.
// Its state is the view's `review` record, which outlives a reload of the
// same task. Its methods are TaskView's (task.js mixes them in).
import { h, icon, toast, toastError } from "./dom.js";
import { parseDiff, splitDiff } from "./prompts.js";

export const reviewMethods = {
  // reviewable is whether there is something to compare with: a worktree's
  // base, or a turn before which the folder was kept (turn.snapshot).
  reviewable() {
    return !!(this.item?.worktree || this.kept) && this.conn.has("worktree.diff");
  },
  // Review shares the centre inspector, not its snapshot semantics: events
  // redraw it and an idle task refreshes the diff without reopening it.
  openReview() {
    if (!this.el || !this.reviewable()) return;
    const first = !this.review?.files;
    this.reviewState();
    this.inspecting = "review";
    this.el.transcript.hidden = true;
    this.el.inspector.hidden = false;
    this.el.inspector.classList.add("review-view");
    this.controls();
    this.aside(true);
    // A review kept across a reload of the task is read again.
    if ((first || this.review.refresh) && this.item.open) {
      this.review.refresh = false;
      this.loadReview();
    }
  },
  // reviewState is the review's record, made when the first diff is wanted,
  // here or in Changes.
  reviewState() {
    return (this.review ||= { comments: [], composing: null, draft: "", note: "", loading: false, mode: "unified", scroll: 0, positions: new Map(), focus: null });
  },
  // Nested file diffs and the centre view each keep their reading position.
  // Selection is recorded as it changes, since clicking Close takes focus
  // away before its handler can save the caret in an unfinished draft.
  rememberReview() {
    const state = this.review;
    if (!state || this.inspecting !== "review") return;
    const view = this.el.inspector;
    if (!view.querySelector(".review")) return;
    state.scroll = view.scrollTop;
    for (const body of view.querySelectorAll(".review-file .diff-body")) state.positions.set(body.dataset.path, [body.scrollTop, body.scrollLeft]);
    const field = view.querySelector("textarea:focus");
    if (field) state.focus = { name: field.dataset.notes, caret: [field.selectionStart, field.selectionEnd, field.scrollTop] };
  },
  drawReview(focusDraft = false) {
    if (this.inspecting !== "review" || !this.el) return;
    const state = this.review;
    // Every recorded event redraws the side panel, and this with it: a diff of
    // thousands of lines, a selection in it and the reading place are not
    // thrown away for an event that changed none of what it shows. A draft
    // being typed is not in the signature: its field keeps its own text.
    const shown = JSON.stringify([state.filesId, state.base, state.since, state.omitted, state.mode, state.composing, state.comments, state.loading, state.error, state.sending, state.landing, this.conn.live, this.working(), this.item.open, this.item.worktree?.base, this.acting, this.desk.keysLocked]);
    if (!focusDraft && shown === state.shown) return;
    state.shown = shown;
    this.rememberReview();
    const view = this.el.inspector;
    const active = view.contains(document.activeElement) ? document.activeElement : null;
    const control = active?.getAttribute("aria-label");
    const focus = state.focus && { name: state.focus.name, caret: [...state.focus.caret] };
    view.replaceChildren(
      h("div", { class: "bar review-bar" }, h("h2", {}, "Review changes"), h("button", { type: "button", class: "btn small review-close", "aria-label": "Close review", onclick: () => this.closeInspector() }, icon("cross", 14), "Close review")),
      this.reviewPanel(),
    );
    view.scrollTop = state.scroll;
    for (const body of view.querySelectorAll(".review-file .diff-body")) {
      const position = state.positions.get(body.dataset.path);
      if (position) [body.scrollTop, body.scrollLeft] = position;
    }
    const field = focus && [...view.querySelectorAll("textarea[data-notes]")].find((area) => area.dataset.notes === focus.name);
    if (field) {
      if (focusDraft || active?.matches("textarea[data-notes]")) field.focus({ preventScroll: true });
      field.setSelectionRange(focus.caret[0], focus.caret[1]);
      field.scrollTop = focus.caret[2];
    }
    if (control && !active?.matches("textarea[data-notes]")) [...view.querySelectorAll("[aria-label]")].find((node) => node.getAttribute("aria-label") === control)?.focus({ preventScroll: true });
  },
  reviewLabel() {
    const n = this.review?.comments.length;
    return n ? `Review (${n})` : "Review";
  },
  // loadReview reads what the task changed since its base commit. A reply
  // belongs only to the task that asked, and only the latest read counts: a
  // turn that ends while one is under way asks again, and the older answer
  // must not replace the newer. A failed read keeps the diff already shown
  // rather than saying nothing changed.
  async loadReview() {
    const version = this.version;
    const state = this.review;
    if (!state || !this.item?.open || !this.reviewable()) return;
    const asked = (state.asked = (state.asked || 0) + 1);
    state.loading = true;
    this.aside();
    let answer;
    try {
      answer = await this.conn.call("worktree.diff", { id: this.item.id });
    } catch (error) {
      answer = { error: error.message };
    }
    if (version !== this.version || this.review !== state || state.asked !== asked) return;
    state.loading = false;
    state.error = answer.error || null;
    if (!answer.error) {
      state.filesId = (state.filesId || 0) + 1;
      state.files = answer.changes;
      state.base = answer.base;
      state.since = answer.since;
      state.omitted = answer.omitted;
    }
    this.aside();
  },
  addComment(path, line, quote) {
    const state = this.review;
    const text = state.draft.trim();
    if (!text) return;
    // The line's text stays here, to notice when the line has changed by the
    // time the review is sent: only the number and the comment go to the task.
    state.comments.push({ path, line, quote, text });
    state.composing = null;
    state.draft = "";
    state.focus = null;
    this.aside();
  },
  // working is whether the task is answering something: a review is refused
  // meanwhile, so Send waits instead of failing after the click.
  working() {
    return this.busy || this.item?.run?.status === "running";
  },
  // sendReview sends every comment as one message to the task and clears them
  // once it is accepted; a refusal keeps them.
  async sendReview() {
    const state = this.review;
    if (!state?.comments.length || state.sending) return;
    state.sending = true;
    state.error = null;
    this.aside();
    try {
      await this.conn.call("worktree.review", { id: this.item.id, note: state.note.trim() || undefined, comments: state.comments.map(({ path, line, text }) => ({ path, line, text })) });
      state.comments = [];
      state.note = "";
      toast("Review sent.");
    } catch (error) {
      state.error = error.message;
    }
    state.sending = false;
    this.aside();
  },
  // land asks the task to land its work on its base branch with the message
  // a person types for it, so the model calls git-land, which commits,
  // rebases and pushes in one step and asks first, as any irreversible call
  // does, unless Don't ask is on (ADR 34, amended 2026-10-05, 2026-10-23 and
  // 2026-12-19). The review closes, so the question shows where it is asked:
  // in the conversation.
  async land() {
    const state = this.reviewState();
    const item = this.item;
    const w = item?.worktree;
    if (!w || state.landing || this.working() || state.comments.length) return;
    const base = w.base || "its base branch";
    state.landing = true;
    this.aside();
    try {
      await this.conn.call("session.send", { id: item.id, text: `Land this work on ${base}: commit it and push it to ${base}.` });
      if (this.item === item && this.inspecting === "review") this.closeInspector();
      toast(`Asked the task to land its work on ${base}.`);
    } catch (error) {
      toastError(`${error.message} Nothing was retried; check the conversation before landing again.`);
    } finally {
      state.landing = false;
      this.aside();
    }
  },
  // landRow is the Land button of the review and of Changes, with why it
  // waits when it does; changed is how many files there are to land.
  landRow(changed) {
    if (!this.item.worktree || !this.conn.has("session.send")) return null;
    const state = this.reviewState();
    const base = this.item.worktree.base;
    const why = state.comments.length
      ? "Send or remove the comments first: landing does not read them."
      : this.working()
        ? "The task is working: land it when it is idle."
        : !changed
          ? "Nothing to land yet."
          : `Asks the task to commit, rebase onto the newest ${base || "base"} and push it there, fast-forward only. It asks you before it pushes, unless Don't ask is on.`;
    const disabled = state.landing || !this.conn.live || this.working() || !!state.comments.length || !changed;
    return h(
      "div",
      { class: "row-actions review-land" },
      h("button", { type: "button", class: "btn small dark", "aria-label": "Land", disabled, onclick: () => this.land() }, state.landing ? "Asking…" : base ? `Land on ${base}` : "Land"),
      h("span", { class: "hint" }, why),
    );
  },
  reviewPanel() {
    const item = this.item;
    const panel = h("section", { class: "panel review", "aria-label": "Review" });
    // The changes are read from the folder of an open task.
    if (!item.open) {
      panel.append(
        h("p", { class: "hint" }, "Resume this task to review its changes: they are read from its folder while it is open."),
        h("div", { class: "row-actions" }, h("button", { type: "button", class: "btn dark resume-review", disabled: !this.conn.has("session.resume") || this.desk.keysLocked || this.acting, onclick: async () => { if (await this.resume()) this.openReview(); } }, "Resume and review")),
      );
      return panel;
    }
    const state = this.review;
    panel.append(h("div", { class: "row-actions review-controls" },
      h("div", { class: "review-modes", role: "group", "aria-label": "Diff layout" }, [["unified", "Unified"], ["split", "Side-by-side"]].map(([mode, label]) => h("button", { type: "button", class: "btn small", "aria-label": label, "aria-pressed": String(state.mode === mode), onclick: () => { state.mode = mode; this.aside(); } }, label))),
      h("button", { type: "button", class: "btn small ghost", "aria-label": "Refresh review", disabled: state.loading, onclick: () => this.loadReview() }, "Refresh"),
    ));
    if (state.error) panel.append(h("p", { class: "error", role: "status" }, state.error));
    if (!state.files) {
      if (!state.error) panel.append(h("p", { class: "hint", role: "status" }, "Reading the changes…"));
      return panel;
    }
    const w = item.worktree;
    const total = state.files.length + state.omitted;
    const from = w ? `${w.base ? `${w.base} at ` : ""}${state.base.slice(0, 7)}` : `this task began, ${new Date(state.since).toLocaleString()}, by it or by you`;
    panel.append(h("p", { class: "hint" }, `${total} file${total === 1 ? "" : "s"} changed since ${from}.`, state.omitted ? ` ${state.omitted} not shown: there are more than a review can list.` : ""));
    panel.append(this.landRow(total) || "");
    const statuses = { A: ["added", "ok"], M: ["modified", "plain"], D: ["deleted", "bad"] };
    // Diff content is session content: h() makes it text, never markup.
    const drawn = new Set();
    for (const file of state.files) {
      const body = h("div", { class: `diff-body ${state.mode === "split" ? "diff-split" : "diff-unified"}`, dataset: { path: file.path } });
      const rows = parseDiff(file.diff);
      const comment = (row, line, target) => {
        // Old-only deletions have no current-file position to send.
        if (!row?.new) return;
        const key = `${file.path}:${row.new}`;
        line.append(h("button", { type: "button", class: "add-comment", title: "Add a comment", "aria-label": `Comment on ${file.path} line ${row.new}`, onclick: () => { state.composing = key; state.draft = ""; state.focus = null; this.aside(); } }, "+"));
        for (const c of state.comments.filter((c) => c.path === file.path && c.line === row.new)) {
          drawn.add(c);
          target.append(this.commentCard(c, c.quote === row.text ? "" : "This line has changed since you commented on it."));
        }
        if (state.composing === key) target.append(this.commentForm("comment", () => this.addComment(file.path, row.new, row.text)));
      };
      if (state.mode === "split") {
        body.append(h("div", { class: "review-columns" }, h("span", {}, "Old"), h("span", {}, "New · current file")));
        const cell = (row, side) => h("div", { class: `diff-line ${side} ${row?.kind || "blank"}` }, h("span", { class: "n" }, String(row?.[side === "old" ? "old" : "new"] || "")), h("span", { class: "s" }, row?.sign || ""), h("span", { class: "t" }, row?.text || ""));
        for (const pair of splitDiff(rows)) {
          if (pair.note) {
            body.append(h("div", { class: `diff-line ${pair.note.kind}` }, h("span", { class: "t" }, pair.note.text)));
            continue;
          }
          const current = cell(pair.current, "new");
          const notes = h("div", { class: "review-line-notes" });
          const line = h("div", { class: "diff-pair" }, cell(pair.old, "old"), current, notes);
          comment(pair.current, current, notes);
          body.append(line);
        }
      } else {
        body.append(h("div", { class: "review-columns unified-columns" }, h("span", {}, "Old"), h("span", {}, "New"), h("span", {}, "Current-file comments")));
        for (const row of rows) {
          const line = h("div", { class: `diff-line ${row.kind}` }, h("span", { class: "n old", title: "Old line" }, String(row.old)), h("span", { class: "n new", title: "Current-file line" }, String(row.new)), h("span", { class: "s" }, row.sign), h("span", { class: "t" }, row.text));
          body.append(line);
          comment(row, line, body);
        }
      }
      const whole = state.comments.filter((c) => c.path === file.path && !c.line);
      for (const c of whole) drawn.add(c);
      const [word, tone] = statuses[file.status] || [file.status, "plain"];
      panel.append(h("div", { class: "diff review-file" }, h("div", { class: "diff-head" }, h("span", { class: "mono" }, file.path, " ", h("span", { class: `badge ${tone}` }, word)), h("button", { type: "button", class: "btn small ghost", onclick: () => { state.composing = file.path; state.draft = ""; state.focus = null; this.aside(); } }, "Comment on file")), body, whole.map((c) => this.commentCard(c, "")), state.composing === file.path ? this.commentForm("comment", () => this.addComment(file.path, 0, "")) : null));
    }
    if (!state.files.length) panel.append(h("p", { class: "hint" }, w ? "This task has not changed anything since it branched." : "Nothing here has changed since this task began."));
    // A comment whose file or line the diff no longer shows is still sent, so
    // it is listed where it can be read and removed.
    const orphans = state.comments.filter((c) => !drawn.has(c));
    if (orphans.length) panel.append(h("div", { class: "review-orphans" }, h("h3", {}, "Comments on lines the diff no longer shows"), orphans.map((c) => this.commentCard(c, `${c.path}${c.line ? `, line ${c.line}` : ""}`))));
    if (state.comments.length) {
      const note = h("textarea", { class: "input", rows: 2, "aria-label": "Overall note", placeholder: "Overall note (optional)", dataset: { notes: "note" }, oninput: (event) => (state.note = event.target.value) });
      note.value = state.note;
      panel.append(note, h("div", { class: "row-actions" }, h("button", { type: "button", class: "btn small dark", disabled: state.sending || this.working(), onclick: () => this.sendReview() }, `Send review (${state.comments.length})`), this.working() ? h("span", { class: "hint" }, "The task is working: send when it is idle.") : null));
    }
    panel.append(h("p", { class: "hint" }, "Comments go to the task together, as one message. To change direction, close review and write to the task instead."));
    for (const area of panel.querySelectorAll("textarea[data-notes]")) {
      const remember = () => { state.focus = { name: area.dataset.notes, caret: [area.selectionStart, area.selectionEnd, area.scrollTop] }; };
      for (const event of ["focus", "input", "select", "keyup", "click", "blur"]) area.addEventListener(event, remember);
    }
    return panel;
  },
  // commentCard draws a comment, with a line of what is wrong with where it
  // points when something is.
  commentCard(c, remark) {
    return h("div", { class: "review-comment" }, h("div", {}, remark ? h("div", { class: "hint" }, remark) : null, h("span", {}, c.text)), h("button", { type: "button", class: "btn small ghost", "aria-label": "Remove comment", onclick: () => { this.review.comments.splice(this.review.comments.indexOf(c), 1); this.aside(); } }, "Remove"));
  },
  // commentForm is the field a comment is written in. kind names it for
  // drawReview(), which keeps the caret in the field being typed in.
  commentForm(kind, save) {
    const state = this.review;
    const area = h("textarea", { class: "input", rows: 2, spellcheck: true, "aria-label": "Comment", dataset: { notes: kind }, oninput: (event) => (state.draft = event.target.value) });
    area.value = state.draft;
    return h("div", { class: "review-form" }, area, h("div", { class: "row-actions" }, h("button", { type: "button", class: "btn small dark", onclick: save }, "Add comment"), h("button", { type: "button", class: "btn small ghost", onclick: () => { state.composing = null; state.focus = null; this.aside(); } }, "Cancel")));
  },
};
