// The Changes panel: the files the task changed, by its file tools or by its
// commands, each with its diff as the review reads it, the kept versions with
// Compare and Restore, and what can be done with it all: undo the last turn,
// land the work. Its open lists and
// comparisons live on the view (histories, changeOpen, comparisons) so they
// outlive the redraw every event makes. Its methods are TaskView's (task.js
// mixes them in).
import { h, icon, clock, ago, toast, toastError, basename } from "./dom.js";
import { parseDiff, diffView } from "./prompts.js";
import { undoOffer } from "./transcript.js";

// What a file's status in a comparison is called, and its badge.
const words = { A: ["added", "ok"], M: ["modified", "plain"], D: ["deleted", "bad"], outside: ["written", "plain"], allowed: ["allowed", "plain"] };

export const changesMethods = {
  // changedFiles is what the task changed: the host's comparison at the end
  // of its last turn (turn.changes), with what was written where that does not
  // look, or, in a task that has none, the writes nodwyn allowed, which say
  // nothing of what its commands did.
  changedFiles() {
    const has = this.conn.has("session.totals");
    const allowed = new Map();
    for (const p of has ? this.totalSnapshot?.changes || [] : this.events().filter((e) => e.kind === "guard.decision").map((e) => e.payload)) {
      if (!p.path || !(p.decision === "allow" || (p.decision === "confirm" && (p.answer === "yes" || p.answer === "turn")))) continue;
      allowed.delete(p.path);
      allowed.set(p.path, p.detail);
    }
    const compared = has ? this.totalSnapshot?.files : this.events().findLast((e) => e.kind === "turn.changes")?.payload;
    const files = compared
      ? [...(compared.files || []), ...(compared.outside || []).map((path) => ({ path, status: "outside" }))]
      : [...allowed.keys()].reverse().map((path) => ({ path, status: "allowed" }));
    return { files, allowed, landing: compared?.landing, compared: !!compared, total: files.length + (compared?.omitted || 0) };
  },
  changesPanel() {
    const { files, allowed, landing, compared, total } = this.changedFiles();
    const pending = [...this.prompts.values()].map((e) => e.payload?.Prompt?.Path).filter((path) => path && !files.some((f) => f.path === path));
    // An undo that leaves nothing changed keeps its way back on the page.
    const undone = this.undoLast?.turn === this.kept && this.undoLast.node.childElementCount > 1;
    if (!files.length && !pending.length && !undone && !landing) return null;
    const rows = [
      ...pending.map((path) => h("div", { class: "file-row" }, icon("file", 15), h("span", { class: "mono", title: path }, path), h("span", { class: "badge" }, "proposed"))),
      ...files.slice(0, 50).flatMap(({ path, status, uncommitted }) => {
        const [word, tone] = words[status] || [status, "plain"];
        const row = h(
          "div",
          { class: "file-row" },
          icon("file", 15),
          h("button", { type: "button", class: "btn small ghost change-toggle mono", title: path, dataset: { keep: `change ${path}` }, "aria-expanded": String(this.changeOpen.has(path)), onclick: () => this.toggleChange(path) }, path),
          h("span", { class: `badge ${tone}` }, uncommitted ? word + " · uncommitted" : word),
          // In git too: a file git cannot give back keeps a version (ADR 35).
          this.info && this.conn.has("versions.list")
            ? h("button", { type: "button", class: "btn small ghost", style: "margin-left:auto", onclick: () => this.history(path) }, "History")
            : null,
        );
        return [row, this.changeOpen.has(path) ? this.changeOf(path, status, allowed.get(path)) : null, h("div", { class: "versions" }, this.historyList(path))];
      }),
    ];
    const note = !compared ? "writes nodwyn allowed" : `${total} file${total === 1 ? "" : "s"}${total > 50 ? " · first 50 shown" : ""}`;
    return h(
      "section",
      { class: "panel changes" },
      h("h2", {}, "Changes", h("span", { class: "note" }, note)),
      landing ? h("div", { class: "hint landing-receipt" },
        h("strong", {}, landing.state + " · " + (landing.remote ? landing.remote + "/" : "") + landing.branch),
        h("div", { class: "mono", title: "Rebased from " + landing.original + " onto " + landing.base }, landing.head),
        h("div", {}, (landing.verification || []).join(" · ")),
        h("div", {}, landing.local),
        h("div", {}, "Last validate before landing · " + (landing.validation || "not reported")),
      ) : null,
      rows,
      compared ? null : h("p", { class: "hint" }, "What its commands changed is not known: this task's folder was not kept before its turns."),
      this.changesActions(total || undone),
    );
  },
  // changesActions are what can be done with the changes, beside them: put
  // back the last turn, as under its message, and land a worktree's work, as
  // in the review, which has its own Land while it is open.
  changesActions(changed) {
    if (!this.item.open || !changed) return null;
    // One offer for each turn, kept through the panel's redraws, or an event
    // arriving would take its question off the page.
    if (this.kept && this.conn.has("session.undo_turn") && this.undoLast?.turn !== this.kept) this.undoLast = { turn: this.kept, node: undoOffer(this.kept, (...args) => this.undoTurn(...args), "Undo the last turn") };
    return [this.undoLast?.turn === this.kept ? this.undoLast.node : null, this.inspecting === "review" ? null : this.landRow(changed)];
  },
  toggleChange(path) {
    if (this.changeOpen.has(path)) this.changeOpen.delete(path);
    else {
      this.changeOpen.add(path);
      if (!this.reviewState().files) this.loadReview();
    }
    this.aside();
  },
  // changeOf is a file's change as the review reads it from the folder. A
  // closed task's folder is not read, so only a write that was allowed has
  // something to show: what it said it would do.
  changeOf(path, status, detail) {
    if (status !== "allowed" && status !== "outside" && this.item.open && this.reviewable()) {
      const { files, error } = this.review || {};
      const now = files?.find((f) => f.path === path);
      if (now) return /^\([^\n]*\)$/.test(now.diff) ? h("p", { class: "hint change-inspector" }, now.diff) : this.changeDiff(now.diff, "Since the task began");
      if (error) return h("p", { class: "error change-inspector", role: "status" }, error);
      return h("p", { class: "hint change-inspector", role: "status" }, files ? "The review has no room for this file: read it in its folder." : "Reading the change…");
    }
    if (detail || this.item.open) return this.changeDiff(detail, "As it was allowed: the file may have changed since");
    return h("p", { class: "hint change-inspector" }, "Resume this task to read its change: it is read from the folder while the task is open.");
  },
  changeDiff(detail, label) {
    if (!detail) return h("p", { class: "hint change-inspector" }, "No diff of this write was recorded.");
    // The host's "too large" note is a line of its own, while every line of a
    // diff's content starts with a space, + or -: matching the text anywhere
    // would hide the diff of a file that mentions it.
    if (detail.split("\n").includes("(diff too large to show)") || detail.length > 262144) return h("p", { class: "hint change-inspector" }, label, " · Diff too large to show.");
    if (!parseDiff(detail).some((row) => row.kind === "add" || row.kind === "del")) return h("p", { class: "hint change-inspector" }, label, " · No content differences.");
    return h("div", { class: "change-inspector" }, diffView(detail, label));
  },
  async compareVersion(path, hash) {
    const key = JSON.stringify([path, hash]);
    const asked = {};
    const version = this.version;
    const history = this.histories.get(path);
    this.comparisons.set(key, asked);
    this.aside();
    let answer;
    try {
      answer = await this.conn.call("versions.diff", { repo: this.item.repo, path, hash });
    } catch (error) {
      answer = { error: error.message };
    }
    // A reply belongs only to the task, open History and request that asked.
    if (version !== this.version || this.histories.get(path) !== history || this.comparisons.get(key) !== asked) return;
    this.comparisons.set(key, answer);
    this.aside();
  },
  comparison(path, hash) {
    const answer = this.comparisons.get(JSON.stringify([path, hash]));
    if (!answer) return null;
    if (answer.error) return h("p", { class: "error", role: "status" }, answer.error);
    if (!answer.label) return h("p", { class: "hint", role: "status" }, "Comparing with current file…");
    return this.changeDiff(answer.diff, answer.label);
  },
  async history(path) {
    if (this.histories.has(path)) {
      this.histories.delete(path);
      for (const key of this.comparisons.keys()) if (JSON.parse(key)[0] === path) this.comparisons.delete(key);
      this.aside();
      return;
    }
    const version = this.version;
    const asked = {};
    this.histories.set(path, asked);
    this.aside();
    let answer;
    try {
      answer = { versions: await this.conn.call("versions.list", { repo: this.item.repo, path }) };
    } catch (error) {
      answer = { error: error.message };
    }
    // The list may have been closed, reopened or left for another task
    // while it was read: only the request that opened it now fills it.
    if (version !== this.version || this.histories.get(path) !== asked) return;
    this.histories.set(path, answer);
    this.aside();
  },
  // historyList draws an open History list from what versions.list answered,
  // with Restore as the task is now: a run refuses a restore.
  historyList(path) {
    const answer = this.histories.get(path);
    if (!answer) return null;
    if (answer.error) return h("p", { class: "error" }, answer.error);
    if (!answer.versions) return h("p", { class: "hint" }, "Reading kept versions…");
    if (!answer.versions.length) return h("p", { class: "hint" }, "No earlier version is kept: the file did not exist before, or git has it committed and is its undo.");
    const canRestore = this.item.open && this.conn.has("session.restore");
    return [
      ...answer.versions.slice(0, 8).map((v) =>
        h("div", { class: "version-entry" }, h(
          "div",
          { class: "kv version-row" },
          h("span", {}, `${clock(v.time)} · ${ago(v.time)} · ${v.bytes.toLocaleString()} bytes`),
          this.conn.has("versions.diff") ? h("button", { type: "button", class: "btn small ghost", onclick: () => this.compareVersion(path, v.hash) }, "Compare with current file") : null,
          canRestore ? h("button", { type: "button", class: "btn small", disabled: this.busy, onclick: () => this.restore(path, v.hash) }, "Restore") : h("span", { class: "mono" }, v.hash.slice(0, 12)),
        ), this.comparison(path, v.hash)),
      ),
      canRestore ? h("p", { class: "hint" }, "Restoring is a write like any other: it shows the change, and asks first only if writes ask (Settings › General › Approvals). The current content is kept too.") : h("p", { class: "hint" }, "Resume the task to restore a version."),
    ];
  },
  async restore(path, hash) {
    try {
      const started = await this.conn.call("session.restore", { id: this.item.id, path, hash });
      this.expect(started.operation_id, (result) => (result.Err ? toastError(`Not restored: ${result.Err}`) : toast(`Restored ${basename(path)}.`)));
    } catch (error) {
      toastError(error.message);
    }
  },
};
