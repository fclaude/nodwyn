// The task view's side panel: the monitor, the limits, the Review button and
// the tabs (Changes, Statistics, Workspace) with the panels that have no
// module of their own. Every event redraws it, so what is being typed or
// focused in it is carried across the redraw here. Its methods are
// TaskView's (task.js mixes them in).
import { h, shortPath, ago, toast, toastError, sizeOf } from "./dom.js";
import { attachmentChip } from "./attach.js";
import { limitsPanel, parseLimit } from "./limits.js";

export const asideMethods = {
  aside(reviewOpening = false) {
    if (!this.el || !this.item) return;
    const side = this.el.side;
    // Each tab keeps its reading position through events and tab switches.
    const previousBody = side.querySelector(".aside-panel");
    if (previousBody) this.asideScroll.set(previousBody.dataset.tab, previousBody.scrollTop);
    // A redraw replaces the project notes field being typed in: the new one
    // takes the focus and the caret, so typing carries on where it was.
    const typing = [...side.querySelectorAll("textarea[data-notes]")].find((field) => field === document.activeElement);
    const caret = typing ? [typing.selectionStart, typing.selectionEnd, typing.scrollTop] : null;
    // A tab button the reader is on keeps the focus across the redraw, as
    // the notes field keeps its caret; so does a control of the limits, the
    // limit being typed with its caret.
    const focusing = side.querySelector("[role=tab]:focus");
    // So does any control that names itself to be kept (data-keep): a
    // change's toggle, opened from the keyboard, lost the focus to an event
    // arriving between the Tab and the Enter, and the Enter went nowhere.
    const keeping = side.contains(document.activeElement) ? document.activeElement.dataset?.keep : undefined;
    const limitFocus = side.contains(document.activeElement) ? document.activeElement.dataset?.limitFocus : undefined;
    const limitCaret = limitFocus === "input" ? [document.activeElement.selectionStart, document.activeElement.selectionEnd] : null;
    const tabs = this.asideTabs();
    this.tab ||= tabs[0].id;
    let at = tabs.findIndex((t) => t.id === this.tab);
    if (at < 0) {
      at = 0;
      this.tab = tabs[0].id;
    }
    const bar = h(
      "div",
      { class: "tabs aside-tabs", role: "tablist", "aria-label": "Task details" },
      tabs.map((t, i) =>
        h(
          "button",
          {
            type: "button",
            role: "tab",
            id: `aside-tab-${t.id}`,
            "aria-selected": String(i === at),
            "aria-controls": "aside-panel",
            tabindex: i === at ? 0 : -1,
            onclick: () => {
              this.tab = t.id;
              // The index changes outside the task (another task's search,
              // Forget on Workspaces): read it again when it is looked at.
              if (t.id === "workspace") this.loadIndex();
              this.aside();
            },
            onkeydown: (event) => this.tabKey(event),
          },
          t.label,
        ),
      ),
    );
    const shown = tabs[at].draw().filter(Boolean);
    const body = h(
      "div",
      { class: "aside-panel", dataset: { tab: tabs[at].id }, role: "tabpanel", id: "aside-panel", "aria-labelledby": `aside-tab-${tabs[at].id}` },
      ...(shown.length ? shown : [h("p", { class: "hint" }, tabs[at].empty)]),
    );
    const review = this.item.worktree && this.conn.has("worktree.diff")
      ? h("button", { type: "button", class: "btn small review-open", "aria-expanded": String(this.inspecting === "review"), "aria-controls": "task-inspector", onclick: () => this.openReview() }, this.reviewLabel())
      : null;
    const reviewFocused = side.querySelector(".review-open:focus");
    side.replaceChildren(...[this.monitorPanel(), this.limitsSection(), review, bar, body].filter(Boolean));
    if (limitFocus) {
      const node = side.querySelector(`[data-limit-focus="${limitFocus}"]`);
      node?.focus({ preventScroll: true });
      if (node && limitCaret) node.setSelectionRange(limitCaret[0], limitCaret[1]);
    }
    if (reviewFocused) review?.focus({ preventScroll: true });
    body.scrollTop = this.asideScroll.get(tabs[at].id) || 0;
    if (focusing) side.querySelector(`#${focusing.id}`)?.focus();
    if (keeping) [...side.querySelectorAll("[data-keep]")].find((node) => node.dataset.keep === keeping)?.focus({ preventScroll: true });
    const area = caret && side.querySelector(`textarea[data-notes="${typing.dataset.notes}"]`);
    if (area) {
      area.focus({ preventScroll: true });
      area.setSelectionRange(caret[0], caret[1]);
      area.scrollTop = caret[2];
    }
    if (this.inspecting === "review") this.drawReview(reviewOpening);
  },

  // The summary stays visible across tabs; diagnostic figures belong in
  // Statistics, and retained notes belong with the workspace they describe.
  asideTabs() {
    const tabs = [
      { id: "changes", label: "Changes", draw: () => [this.changesPanel(), this.documentsPanel(), this.attachmentsPanel()], empty: "No approved changes yet." },
      { id: "statistics", label: "Statistics", draw: () => [this.turnPanel(), this.totalsPanel()], empty: "Nothing has run yet." },
      { id: "workspace", label: "Workspace", draw: () => [this.workspacePanel(), this.toolsPanel(), this.detailsPanel(), this.notesPanel()], empty: "Nothing to show." },
    ];
    return tabs;
  },

  // The tabs follow the arrow keys, the tab that takes focus being the one
  // shown (roving tabindex).
  tabKey(event) {
    const step = { ArrowLeft: -1, ArrowRight: 1, Home: -Infinity, End: Infinity }[event.key];
    if (step === undefined) return;
    const tabs = [...(this.el?.side?.querySelectorAll("[role=tab]") || [])];
    if (tabs.length < 2) return;
    const at = tabs.findIndex((t) => t.getAttribute("aria-selected") === "true");
    const next = step === -Infinity ? 0 : step === Infinity ? tabs.length - 1 : Math.max(0, Math.min(tabs.length - 1, at + step));
    if (next === at) return;
    event.preventDefault();
    tabs[next].click();
    this.el.side.querySelector(`#${tabs[next].id}`)?.focus();
  },
  // limitsSection is the task's limits on its panel (ADR 49, amended
  // 2026-10-27): none unless set here or on the command line, each one the
  // task's own. It shows for an open task whose daemon takes them; a run
  // keeps the limits it started with, so they are only read while it goes.
  limitsSection() {
    const limits = this.info?.limits;
    if (!this.item?.open || !this.conn.has("session.limits.set") || !limits || typeof limits !== "object") return null;
    return limitsPanel(
      {
        limits,
        edit: this.limitEdit,
        menu: this.limitMenu,
        busy: this.limitsPending || !this.conn.live,
        locked: this.item.run?.status === "running",
        // A paired device's hello lacks what is this computer's to choose;
        // the daemon lets it add a limit or lower one, and nothing else.
        device: !this.conn.has("session.model.set"),
      },
      {
        menu: (open) => {
          this.limitMenu = open;
          this.aside();
        },
        edit: (key, draft) => {
          this.limitEdit = { key, draft };
          this.limitMenu = false;
          this.aside();
          this.el?.side.querySelector("#limit-edit-input")?.focus();
        },
        draft: (text) => {
          if (this.limitEdit) this.limitEdit.draft = text;
        },
        cancel: () => {
          this.limitEdit = null;
          this.aside();
        },
        save: (key, text) => {
          let value;
          try {
            value = parseLimit(key, text);
          } catch (error) {
            toastError(error.message);
            return;
          }
          this.changeLimits({ ...limits, [key]: value });
        },
        remove: (key) => {
          const next = { ...limits };
          delete next[key];
          this.changeLimits(next);
        },
      },
    );
  },
  // changeLimits replaces the task's limits from its next turn, and draws
  // the daemon's answer: a refusal keeps what was typed, to correct.
  async changeLimits(next) {
    const id = this.item?.id;
    if (!id || this.limitsPending) return;
    const version = this.version;
    this.limitsPending = true;
    this.aside();
    let saved = false;
    try {
      await this.conn.call("session.limits.set", { id, limits: next });
      saved = true;
    } catch (error) {
      toastError(error.message);
    } finally {
      if (version === this.version) {
        if (saved) this.limitEdit = null;
        await this.loadInfo();
        this.limitsPending = false;
        this.aside();
        if (!this.limitEdit) this.el?.side.querySelector("[data-limit-focus=add]")?.focus({ preventScroll: true });
      }
    }
  },
  // toolsPanel lists where this task's tools come from, when some come from
  // MCP servers.
  toolsPanel() {
    const servers = this.info?.mcp || [];
    if (!servers.length) return null;
    const builtin = (this.info.tools || []).filter((t) => !t.name.includes("__")).length;
    const words = { ready: (s) => `${s.tools.length} tool${s.tools.length === 1 ? "" : "s"}`, unapproved: () => "not reviewed", changed: () => "changed: off", unavailable: () => "unavailable", error: () => "unavailable" };
    const local = { container: "contained", box: "boxed" };
    const where = (s) => (local[s.transport] ? `${local[s.transport]} · network: ${s.network?.length ? s.network.join(", ") : "none"}` : `HTTP · ${s.host}`);
    return h(
      "section",
      { class: "panel" },
      h("h2", {}, "Tools in this task", this.desk.host ? null : h("a", { href: "#/connections", class: "note" }, "Manage")),
      h("div", { class: "kv" }, h("span", {}, "nodwyn · built in"), h("span", {}, `${builtin} tools`)),
      servers.map((s) => h("div", { class: "kv", title: s.detail || "" }, h("span", {}, `${s.name} · ${where(s)}`), h("span", {}, (words[s.state] || (() => s.state))(s)))),
    );
  },
  attachmentsPanel() {
    const attached = this.conn.has("session.totals") ? this.totalSnapshot?.attachments || [] : this.events().filter((e) => e.kind === "attach").map((e) => e.payload);
    if (!attached.length) return null;
    return h(
      "section",
      { class: "panel" },
      h("h2", {}, "Attachments"),
      h("div", { class: "attach-list" }, attached.map((a) => attachmentChip(a))),
      h("p", { class: "hint" }, "Read as data. Nothing inside an attachment can grant a permission."),
    );
  },
  notesPanel() {
    if (this.notes === null) return null;
    const canEdit = this.item.open && this.conn.has("session.notes.write") && !this.busy;
    const edit = canEdit && this.notesDraft === null ? h("button", { type: "button", onclick: () => { this.notesDraft = this.notes; this.aside(); } }, "Edit") : null;
    const panel = h("section", { class: "panel" }, h("h2", {}, "What nodwyn knows here", edit));
    if (this.notesDraft !== null) {
      const area = h("textarea", { class: "input", rows: 8, spellcheck: true, "aria-label": "Project notes", dataset: { notes: "1" }, oninput: (event) => (this.notesDraft = event.target.value) });
      area.value = this.notesDraft;
      panel.append(
        area,
        h(
          "div",
          { class: "row-actions" },
          h("button", { type: "button", class: "btn small dark", onclick: () => this.saveNotes(this.notesDraft) }, "Save"),
          h("button", { type: "button", class: "btn small ghost", onclick: () => { this.notesDraft = null; this.aside(); } }, "Cancel"),
        ),
      );
    } else if (this.notes.trim()) panel.append(h("div", { class: "box" }, h("pre", {}, this.notes.trim())));
    else panel.append(h("p", { class: "hint" }, "No notes yet. nodwyn keeps notes about this folder across tasks when it learns something worth keeping."));
    panel.append(h("p", { class: "hint" }, "Notes nodwyn kept from earlier tasks. It checks them; it doesn't take them as instructions."));
    return panel;
  },
  async saveNotes(text) {
    const item = this.item;
    try {
      const started = await this.conn.call("session.notes.write", { id: item.id, text });
      this.expect(started.operation_id, (result) => {
        if (result.Err) toastError(`Notes not saved: ${result.Err}`);
        else {
          this.notesDraft = null;
          toast("Notes saved.");
          this.loadNotes();
        }
      });
    } catch (error) {
      toastError(error.message);
    }
  },
  workspacePanel() {
    const item = this.item;
    const tools = this.info?.tools?.length;
    const ws = this.info?.workspace;
    const named = this.desk.workspace(this.desk.project(item));
    const rows = [h("div", { class: "kv" }, h("span", { class: "mono", title: item.repo }, shortPath(item.repo, this.desk.home)), h("span", {}, "write"))];
    for (const m of ws?.mounts || named?.mounts || []) rows.push(h("div", { class: "kv" }, h("span", { class: "mono", title: m.path }, shortPath(m.path, this.desk.home)), h("span", {}, m.access === "write" ? "write" : "read only")));
    if (tools) rows.push(h("div", { class: "kv" }, h("span", {}, "Tools"), h("span", {}, `${tools} offered to the model`)));
    // Retrieval (ADR 50): what the model's searches of the repository read
    // from, and whether it may search this folder's other tasks, which a
    // person turns on for the folder on Workspaces.
    if (this.index) rows.push(h("div", { class: "kv" }, h("span", {}, "Search index"), h("span", {}, this.index.files ? `${this.index.files} files · ${sizeOf(this.index.bytes)} · ${ago(this.index.updated)}` : "built at the first search")));
    rows.push(h("div", { class: "kv", title: "Whether the model may search this folder's other tasks: turn it on or off for the folder on Workspaces." }, h("span", {}, "Earlier tasks"), h("span", { class: "earlier-tasks" }, named?.earlier_tasks ? "searched by the model" : "not searched")));
    const w = item.worktree;
    if (w) {
      rows.push(h("div", { class: "kv" }, h("span", {}, "Branch"), h("span", { class: "mono" }, w.branch)));
      rows.push(h("div", { class: "kv" }, h("span", {}, "From"), h("span", { class: "mono" }, w.base ? `${w.base} at ${w.base_commit.slice(0, 7)}` : w.base_commit.slice(0, 7))));
    }
    const worktree = w ? `This task works in a git worktree of its own, so other tasks and you can work in ${this.desk.folderName(w.repository)} meanwhile. Its changes stay on ${w.branch} until it is merged${w.base ? ` into ${w.base}` : ""}; closing the task removes the worktree only when nothing in it would be lost.` : "";
    const undo = this.info ? (this.info.git ? "A git repository: git is the undo for what it has committed, and nodwyn keeps the previous version of anything else before it writes. Restore it from Changes." : "Not a git repository, so nodwyn keeps the previous version of a file before it writes. Restore it from Changes.") : "";
    return h("section", { class: "panel" }, h("h2", {}, "Workspace"), rows, worktree ? h("p", { class: "hint" }, worktree) : null, undo ? h("p", { class: "hint" }, undo) : null);
  },
  detailsPanel() {
    const link = (label, kind) => h("button", { type: "button", class: "btn small", onclick: () => this.inspect(kind) }, label);
    return h("section", { class: "panel" }, h("h2", {}, "Details"), h("div", { class: "links" }, link("Log", "log"), link("Plan record", "plan"), link("Budget", "budget"), link("Policy", "policy"), link("Tools", "tools")));
  },
};
