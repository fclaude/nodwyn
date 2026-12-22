// The task view's heading: the task's name and where it runs, its state,
// and its actions (Stop, Resume, the menu of rarer ones, renaming and
// deleting). Its methods are TaskView's (task.js mixes them in).
import { h, icon, shortPath, clock, ago, toast, toastError, labelBadge } from "./dom.js";
import { keychainForm } from "./setup.js";
import { effortLabel } from "./modelpicker.js";
import { manageSchedule } from "./schedule.js";
import { drafts } from "./taskcomposer.js";

export const headMethods = {
  status() {
    const item = this.item;
    if (!item) return { label: "", cls: "" };
    if (this.failed) return { label: "Not loaded", cls: "warn" };
    if (this.activePrompt()) return { label: "Waiting for you", cls: "warn" };
    if (item.run?.status === "running") return { label: `${item.run.unattended ? "Unattended run" : "Run"} · turn ${item.run.turns}${item.run.max_turns > 0 ? ` of ${item.run.max_turns}` : ""}`, cls: "run" };
    if (this.busy) return { label: this.statusDetail && this.statusDetail !== "busy" ? oneWord(this.statusDetail) : "Working", cls: "run" };
    if (item.open) return { label: "Idle", cls: "" };
    return { label: "Saved", cls: "" };
  },
  header() {
    if (!this.el || !this.item) return;
    // A details element says it opened a task after the click, in its toggle
    // event, and a redraw in between built the menu closed again, so a click
    // on one of its entries waited on a menu nobody could see: the menu on
    // the page is what counts.
    const shown = this.root.querySelector(".task-actions .more");
    if (shown) this.menuOpen = shown.open;
    const item = this.item;
    const home = this.desk.home;
    const st = this.status();
    // One primary action for the state the task is in, and one menu for the
    // rest: Stop while it works, Resume once it is saved; Search, Schedule,
    // Close, Archive and Delete are rarer, and Close or Delete beside the
    // other ghost buttons read as no different from Search.
    const actions = h("div", { class: "task-actions" });
    const button = (label, iconName, handler, cls = "") => h("button", { type: "button", class: `btn ${cls}`, disabled: !this.conn.live || this.acting, onclick: handler }, iconName ? icon(iconName, 15) : null, label);
    const menu = [];
    // An item of the menu: choosing it folds the menu away first, so the
    // redraw that follows its action does not leave it open.
    const entry = (label, handler, { danger = false, disabled = false, title = "" } = {}) =>
      h("button", { type: "button", class: `menu-item${danger ? " danger" : ""}`, disabled: disabled || !this.conn.live || this.acting, title: title || undefined, onclick: (event) => { this.menuOpen = false; event.target.closest("details")?.removeAttribute("open"); handler(); } }, label);
    if (this.conn.has("conversation.search") && this.conn.has("log.context")) menu.push(h("a", { class: "menu-item", href: this.desk.at(`search/${encodeURIComponent(item.id)}`), "aria-label": "Search conversation", onclick: () => (this.menuOpen = false) }, "Search"));
    if (this.conn.has("schedule.read") && (this.conn.has("schedule.set") || item.schedule?.definition)) menu.push(entry("Schedule…", () => manageSchedule(this.conn, item.id, async () => { await this.desk.refresh(); if (this.item?.id === item.id) { this.item = this.desk.sessions.get(item.id) || item; this.header(); if (this.item.open) await this.loadInfo(); } })));
    // A run comes from nodwyn run (ADR 35): Stop ends it, and a message
    // afterwards goes on with the task as a chat. A request waiting outside
    // a turn, an image's confirm, is stopped too: it is declined. It is shown
    // only while there is something to stop.
    if (this.canStop()) {
      const stop = button("Stop", "stop", () => this.stop());
      // ⌘. stops it too (app.js), as it cancels on a Mac.
      Object.assign(stop, { title: "Stop (⌘.)" });
      stop.setAttribute("aria-keyshortcuts", "Meta+. Control+.");
      actions.append(stop);
    }
    const keysLocked = !item.open && this.desk.keysLocked;
    if (!item.open && this.conn.has("session.resume")) {
      const resume = button("Resume", "up", () => this.resume(), "dark");
      resume.disabled = resume.disabled || keysLocked;
      actions.append(resume);
    }
    if (item.open && this.conn.has("session.close")) menu.push(entry("Close", () => this.act("session.close", "Closing the task; its conversation is kept."), { disabled: this.busy || !!this.activePrompt(), title: "Close the task. Its conversation is kept and can be resumed." }));
    // A closed task is archived or deleted (ADR 39); an open one is closed
    // first, so a task that can ask is never put away.
    if (!item.open && this.conn.has("session.archive")) menu.push(entry(item.archived ? "Unarchive" : "Archive", () => this.archive(!item.archived)));
    if (!item.open && this.conn.has("session.delete")) menu.push(entry("Delete…", () => { this.deleting = true; this.header(); }, { danger: true }));
    if (menu.length) {
      const more = h(
        "details",
        { class: "more", open: this.menuOpen, ontoggle: () => (this.menuOpen = more.open), onkeydown: (event) => { if (event.key === "Escape") { this.menuOpen = false; more.open = false; more.querySelector("summary").focus(); } } },
        h("summary", { class: "btn ghost", "aria-label": "More actions", title: "More actions" }, icon("more", 20, 3)),
        h("div", { class: "more-pop", role: "group", "aria-label": "More actions" }, menu),
      );
      actions.append(more);
    }
    const title = item.title || item.first_message || "Untitled task";
    const meta = h(
      "div",
      { class: "task-meta" },
      // A linked host's task says where it runs (ADR 54): its folders,
      // models and keys are that host's.
      this.desk.host ? h("span", { class: "host-chip", title: `Runs on ${this.desk.host}, a linked host` }, icon("server", 13), this.desk.host) : null,
      icon("folder", 15),
      h("strong", {}, this.desk.folderName(this.desk.project(item))),
      h("span", { class: "mono" }, shortPath(this.desk.project(item), home)),
      item.worktree ? h("span", { class: "badge plain mono", title: `In its own git worktree at ${item.worktree.path}` }, icon("commit", 13), item.worktree.branch) : null,
      item.started ? h("span", { class: "started" }, `· started ${sameDay(item.started) ? clock(item.started) : ago(item.started)}`) : null,
      !item.open && this.logModel ? h("span", { class: "started", id: "saved-model" }, `· ${this.logModel.model}${this.logModel.effort ? ` · ${effortLabel(this.logModel.effort)} effort` : ""}, as it was left`) : null,
      labelBadge(item.open ? this.info?.labels : null),
      item.archived ? h("span", { class: "badge plain" }, "archived") : null,
    );
    const canRename = this.conn.has("session.rename");
    let titles;
    if (this.renaming) titles = this.renameBox ||= h("div", { class: "titles" }, this.renameForm(), meta);
    else {
      this.renameBox = null;
      titles = h(
        "div",
        { class: "titles" },
        h("div", { class: "title-row" }, h("h1", { ondblclick: canRename ? () => this.startRename() : undefined }, title), canRename ? h("button", { type: "button", class: "icon-btn rename-btn", "aria-label": "Rename task", title: "Rename", onclick: () => this.startRename() }, icon("pencil", 15)) : null),
        meta,
      );
    }
    const rest = [
      st.label ? h("span", { class: `pill ${st.cls}` }, st.cls ? h("span", { class: `dot ${st.cls}` }) : null, st.label) : "",
      actions,
      this.deleting && !item.open
        ? h(
            "div",
            { class: "callout delete-confirm", role: "alert" },
            h("span", {}, "Delete this task for good? Its conversation and its log go; the files it changed stay as they are."),
            h("div", { class: "row-actions" }, h("button", { type: "button", class: "btn small dark", disabled: this.acting, onclick: () => this.remove() }, "Delete"), h("button", { type: "button", class: "btn small ghost", onclick: () => { this.deleting = false; this.header(); } }, "Cancel")),
          )
        : "",
      keysLocked ? h("details", { class: "callout", open: true }, h("summary", {}, "Unlock your keys to resume: this task's model needs one."), keychainForm({ conn: this.conn, desk: this.desk }, { onDone: () => this.header() })) : "",
      // Nothing says how much this model holds, so the window keeps its
      // small default and compacts early (ADR 41, amended 2026-10-05): said
      // where it is seen, not only in the log.
      item.open && this.info?.model?.context_unknown
        ? h(
            "div",
            { class: "callout context-unknown", role: "note" },
            h("span", {}, `This task works in a ${(this.desk.settings?.values?.["window.high_water"]?.value || 61440).toLocaleString("en-US")}-token window: nodwyn doesn't know how much context ${this.info.model.model} holds, so it compacts early and forgets more. Set its context length in Settings › Models.`),
            this.desk.host ? null : h("div", { class: "row-actions" }, h("button", { type: "button", class: "btn small", onclick: () => this.navigate("#/settings/models") }, "Open Settings")),
          )
        : "",
    ];
    // While a name is typed, the heading around it is redrawn but the field
    // stays, with its text and its focus.
    if (titles === this.el.head.firstChild) {
      while (this.el.head.lastChild !== titles) this.el.head.lastChild.remove();
      this.el.head.append(...rest);
    } else this.el.head.replaceChildren(titles, ...rest);
  },
  // canStop is whether there is something to stop: a response, or a request
  // waiting outside a turn.
  canStop() {
    return !!this.item?.open && this.conn.has("session.abort") && (this.busy || !!this.activePrompt());
  },
  // stop is the heading's Stop, and ⌘.'s (app.js).
  stop() {
    if (!this.canStop() || !this.conn.live || this.acting) return;
    this.act("session.abort", "Stopping…");
  },
  startRename() {
    this.renaming = true;
    this.header();
  },
  // renameForm is the field the heading becomes: Enter or leaving it saves,
  // Escape keeps the name as it was. An empty name gives the task back the
  // title its first message gives it.
  renameForm() {
    const item = this.item;
    const input = h("input", { class: "input title-input", value: item.title || "", maxlength: "120", "aria-label": "Task name", placeholder: "Name this task", autocomplete: "off" });
    let done = false;
    const finish = (save) => {
      if (done) return;
      done = true;
      this.renaming = false;
      const name = input.value.trim();
      if (save && name !== (item.title || "")) this.rename(item, name);
      else if (this.item === item) this.header();
    };
    input.addEventListener("keydown", (event) => {
      if (event.key === "Escape") {
        event.preventDefault();
        finish(false);
      }
    });
    input.addEventListener("blur", () => finish(true));
    setTimeout(() => {
      input.focus();
      input.select();
    }, 0);
    return h("form", { class: "rename", onsubmit: (event) => { event.preventDefault(); finish(true); } }, input);
  },
  async rename(item, name) {
    if (name) item.title = name;
    if (this.item === item) this.header();
    try {
      await this.conn.call("session.rename", { id: item.id, title: name });
    } catch (error) {
      toastError(error.message);
    }
    await this.desk.reload();
  },
  async archive(archived) {
    const item = this.item;
    this.acting = true;
    this.controls();
    try {
      await this.conn.call("session.archive", { id: item.id, archived });
      toast(archived ? "Archived. It waits under Archived in the sidebar." : "Back in the task list.");
      await this.desk.refresh();
    } catch (error) {
      toastError(error.message);
    } finally {
      this.acting = false;
      this.refreshAll();
    }
  },
  async remove() {
    const item = this.item;
    this.acting = true;
    this.header();
    try {
      await this.conn.call("session.delete", { id: item.id });
    } catch (error) {
      toastError(error.message);
      this.acting = false;
      this.refreshAll();
      return;
    }
    this.acting = false;
    this.deleting = false;
    toast("Deleted the task.");
    this.navigate("#/");
    await this.desk.reload();
    drafts.delete(item.id);
  },
  async act(method, message) {
    const item = this.item;
    this.acting = true;
    this.controls();
    try {
      toast(message);
      await this.conn.call(method, { id: item.id });
      if (method === "session.close") await this.desk.refresh();
    } catch (error) {
      toastError(error.message);
    } finally {
      this.acting = false;
      this.refreshAll();
    }
  },
  // resume opens the saved task again, and says whether it is open and
  // loaded now.
  async resume() {
    const item = this.item,
      version = this.version;
    this.acting = true;
    this.controls();
    try {
      await this.conn.call("session.resume", { id: item.id });
      await this.desk.refresh();
      this.acting = false;
      // The refresh may already have reopened this view (app.js does, for a
      // task that opens under a view showing it saved): that load is waited
      // for, not repeated. Another task opened meanwhile is never replaced.
      if (version === this.version) await this.open(item.id);
      else await this.opening;
      return this.item?.id === item.id && !!this.item.open && !this.failed;
    } catch (error) {
      toastError(error.message);
      return false;
    } finally {
      this.acting = false;
      this.controls();
    }
  },
};

function oneWord(detail) {
  const text = String(detail || "").replace(/^running /, "Running ");
  return text.length > 40 ? text.slice(0, 39) + "…" : text[0]?.toUpperCase() + text.slice(1);
}
function sameDay(when) {
  return new Date(when).toDateString() === new Date().toDateString();
}
