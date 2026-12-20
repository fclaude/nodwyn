// The Changes panel: the writes the task was allowed, their approved diffs,
// and each file's kept versions with Compare and Restore. Its open lists and
// comparisons live on the view (histories, changeOpen, comparisons) so they
// outlive the redraw every event makes. Its methods are TaskView's (task.js
// mixes them in).
import { h, icon, clock, ago, toast, toastError, basename } from "./dom.js";
import { parseDiff, diffView } from "./prompts.js";

export const changesMethods = {
  changesPanel() {
    const approvals = new Map();
    const seen = new Set();
    const decisions = this.conn.has("session.totals") ? this.totalSnapshot?.changes || [] : this.events().filter((e) => e.kind === "guard.decision").map((e) => e.payload);
    for (const p of decisions) {
      const allowed = p.decision === "allow" || (p.decision === "confirm" && (p.answer === "yes" || p.answer === "turn"));
      if (p.path && allowed) {
        seen.add(p.path);
        approvals.delete(p.path);
        approvals.set(p.path, p);
      }
    }
    const written = [...approvals.keys()];
    const pending = [...this.prompts.values()].map((e) => e.payload?.Prompt?.Path).filter((path) => path && !seen.has(path));
    if (!written.length && !pending.length) return null;
    const rows = [
      ...pending.map((path) => h("div", { class: "file-row" }, icon("file", 15), h("span", { class: "mono", title: path }, path), h("span", { class: "badge" }, "proposed"))),
      ...written.slice(-12).reverse().flatMap((path) => {
        const row = h(
          "div",
          { class: "file-row" },
          icon("file", 15),
          h("button", { type: "button", class: "btn small ghost change-toggle mono", title: path, dataset: { keep: `change ${path}` }, "aria-expanded": String(this.changeOpen.has(path)), onclick: () => { this.changeOpen.has(path) ? this.changeOpen.delete(path) : this.changeOpen.add(path); this.aside(); } }, path),
          h("span", { class: "badge plain" }, "approved"),
          // In git too: a file git cannot give back keeps a version (ADR 35).
          this.info && this.conn.has("versions.list")
            ? h("button", { type: "button", class: "btn small ghost", style: "margin-left:auto", onclick: () => this.history(path) }, "History")
            : null,
        );
        return [row, this.changeOpen.has(path) ? this.changeDiff(approvals.get(path).detail, "Approved preview—not proof of a successful write") : null, h("div", { class: "versions" }, this.historyList(path))];
      }),
    ];
    const note = written.length > 12 ? `${written.length} files · latest shown` : this.info?.git ? "git and kept versions are the undo" : this.info ? "previous versions kept" : "writes nodwyn was allowed";
    return h("section", { class: "panel" }, h("h2", {}, "Changes", h("span", { class: "note" }, note)), rows);
  },
  changeDiff(detail, label) {
    if (!detail) return h("p", { class: "hint change-inspector" }, "Preview unavailable: this approval did not record a diff.");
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
