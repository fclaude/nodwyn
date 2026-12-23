// The sidebar: new task, then what needs you, then every other task under
// its folder, the folder with the latest activity first, then the tasks a
// person archived (ADR 39), then the places that are not tasks. With a
// linked host (ADR 54), what needs you is every host's, and each host's
// folders are under its name and state.
import { h, icon, ago, minutes, toast, toastError } from "./dom.js";
import { summary } from "./prompts.js";
import { searchURL } from "./search.js";
import { chosenFolder } from "./home.js";
import { hostState } from "./hosts.js";

let filter = "";
let searching = false;
// The hosts whose archived tasks are shown ("" is this computer's).
const showArchived = new Set();
// Folders showing all their tasks, this tab only.
const expanded = new Set();
// Folders folded away, remembered by this browser.
const folded = new Set(readList("nodwyn-folded"));
// Hosts opened, remembered by this browser: a host is folded until it is
// opened, so the sidebar of several computers starts as a short list of them.
const hostsOpen = new Set(readList("nodwyn-hosts-open"));

// perFolder is how many tasks a folder shows before "Show more".
const perFolder = 5;

// The open conversation menu, if one is: a single node held outside the
// sidebar, so redraws of the list do not take it with them. It closes on
// any pointer down outside it, on Escape, and before another one opens.
let openMenu = null;
function closeMenu() {
  openMenu?.remove();
  openMenu = null;
  document.removeEventListener("pointerdown", onOutside, true);
  document.removeEventListener("keydown", onMenuKey, true);
}
function onOutside(event) {
  if (openMenu && !openMenu.contains(event.target)) closeMenu();
}
function onMenuKey(event) {
  if (event.key !== "Escape") return;
  // The list redraws under the open menu, so the row right-clicked may be
  // a newer node by now: focus the one with its address.
  const href = openMenu?.taskHref;
  closeMenu();
  if (href) document.querySelector(`#sidebar .nav-task[href="${CSS.escape(href)}"]`)?.focus();
}
// openTaskMenu is the right-click menu of a conversation in the sidebar:
// Close for an open one, Archive or Unarchive and Delete for a saved one
// (a task that can ask is never put away, as on its page). Each entry is
// offered only when the host's connection allows it, so a link that only
// answers shows nothing to choose.
function openTaskMenu(event, desk, hostConn, anchor, item) {
  event.preventDefault();
  closeMenu();
  const run = async (method, said) => {
    closeMenu();
    try {
      // Close says so first, as the task's button does; Archive says so
      // once the daemon has put it away, and Delete once it is gone.
      if (method === "session.close") toast(said);
      await hostConn.call(method, method === "session.archive" ? { id: item.id, archived: !item.archived } : { id: item.id });
      if (method !== "session.close") toast(said);
      if (method === "session.delete" && location.hash.includes(item.id)) location.hash = "#/";
      await desk.reload();
    } catch (error) {
      toastError(error.message);
    }
  };
  const entry = (label, handler, { danger = false, disabled = false, title = "" } = {}) =>
    h("button", { type: "button", role: "menuitem", class: `menu-item${danger ? " danger" : ""}`, disabled, title: title || undefined, onclick: handler }, label);
  const items = [];
  if (item.open) {
    if (hostConn.has("session.close")) items.push(entry("Close", () => run("session.close", "Closing the task; its conversation is kept."), { title: "Close the task. Its conversation is kept and can be resumed." }));
  } else {
    if (hostConn.has("session.archive"))
      items.push(entry(item.archived ? "Unarchive" : "Archive", () => run("session.archive", item.archived ? "Back in the task list." : "Archived. It waits under Archived in the sidebar.")));
    if (hostConn.has("session.delete"))
      items.push(entry("Delete\u2026", () => {
        menu.replaceChildren(
          h("p", { class: "menu-confirm" }, "Delete this task for good? Its conversation and its log go; the files it changed stay as they are."),
          h("div", { class: "row-actions" },
            entry("Delete", () => run("session.delete", "Deleted the task."), { danger: true }),
            entry("Cancel", () => closeMenu())),
        );
        menu.querySelector(".menu-item.danger")?.focus();
      }, { danger: true }));
  }
  if (!items.length) return;
  const menu = h("div", { class: "side-menu", role: "menu", "aria-label": item.title || item.id }, items);
  menu.taskHref = anchor.getAttribute("href");
  document.body.append(menu);
  const margin = 8;
  menu.style.left = `${Math.max(margin, Math.min(event.clientX, innerWidth - menu.offsetWidth - margin))}px`;
  menu.style.top = `${Math.max(margin, Math.min(event.clientY, innerHeight - menu.offsetHeight - margin))}px`;
  openMenu = menu;
  // The pointer that opened the menu is already down; only later ones
  // close it.
  setTimeout(() => {
    if (openMenu === menu) {
      document.addEventListener("pointerdown", onOutside, true);
      document.addEventListener("keydown", onMenuKey, true);
    }
  }, 0);
  menu.querySelector(".menu-item")?.focus();
}

function readList(key) {
  try {
    const list = JSON.parse(localStorage.getItem(key) || "[]");
    return Array.isArray(list) ? list : [];
  } catch {
    return [];
  }
}
function saveList(key, set) {
  try {
    localStorage.setItem(key, JSON.stringify([...set]));
  } catch {
    /* this browser keeps nothing: folders unfold and hosts fold on the next load */
  }
}
function saveFolded() {
  saveList("nodwyn-folded", folded);
}

// byFolder groups tasks, given newest activity first, by folder; a folder
// comes where its newest task does. Two folders with the same name are told
// apart by the folder each is in.
function byFolder(desk, items) {
  const groups = new Map();
  for (const item of items) {
    // A task in a worktree is listed under its repository (ADR 34).
    const folder = desk.project(item);
    if (!groups.has(folder)) groups.set(folder, []);
    groups.get(folder).push(item);
  }
  const seen = new Map();
  for (const repo of groups.keys()) {
    const name = desk.folderName(repo);
    seen.set(name, (seen.get(name) || 0) + 1);
  }
  return [...groups].map(([repo, tasks]) => {
    const name = desk.folderName(repo);
    const parent = String(repo || "").replace(/\/+$/, "").split("/").slice(-2, -1)[0];
    return { repo, name: seen.get(name) > 1 && parent ? `${parent}/${name}` : name, tasks };
  });
}

export function renderSidebar(nav, { desk, hosts, route, conn, rerender }) {
  const current = ["task", "search", "history"].includes(route.name) ? route.id : "";
  const currentHost = route.host || "";
  const several = !!hosts?.several;
  const matches = (item) => !filter || `${item.title} ${item.repo} ${item.worktree?.branch || ""}`.toLowerCase().includes(filter.toLowerCase());
  const hostConn = (d) => hosts?.get(d.host)?.conn || d.conn || conn;
  // row is a task of the host d shows, linked on that host. A right-click
  // opens its menu of Close, Archive and Delete.
  const row = (d, item, sub, dot) => {
    const node = h(
      "a",
      { class: `nav-task ${dot ? "dotted" : "plain"}`, href: d.href(item.id), "aria-current": item.id === current && d.host === currentHost ? "page" : null, title: item.title || item.id },
      h("span", { class: "title" }, dot ? h("span", { class: `dot ${dot}` }) : null, h("span", {}, item.title || "Untitled task")),
      h("span", { class: "sub" }, sub),
    );
    node.addEventListener("contextmenu", (event) => openTaskMenu(event, d, hostConn(d), node, item));
    return node;
  };
  const group = (label, items, count, cls = "") => (items.length ? h("div", { class: `nav-group${cls ? ` ${cls}` : ""}` }, h("div", { class: "eyebrow" }, label, count ? h("span", { class: "count" }, String(items.length)) : null), items) : null);
  // A folder's heading folds it; a search shows every match whatever is folded.
  const heading = (name, repo, n, open, toggle) =>
    h("button", { type: "button", class: "folder-head", "aria-expanded": String(open), title: repo || name, disabled: !toggle, onclick: toggle || undefined }, icon(open ? "down" : "right", 14), h("span", { class: "name" }, name), h("span", { class: "n" }, String(n)));

  // What needs you is every host's, each saying its host when there are
  // several.
  const waiting = hosts ? hosts.needsYou() : desk.needsYou().map((item) => ({ item, desk }));
  const needs = waiting.filter(({ item }) => matches(item)).map(({ item, desk: d }) => {
    const first = d.pending.get(item.id)?.[0];
    return row(d, item, `${first ? summary(first).title : "Waiting for your answer"} · ${several ? `${d.host || "This computer"} · ` : ""}${d.folderName(d.project(item))}`, "warn");
  });
  const taskRow = (d, item) => {
    const running = item.open && (item.busy || item.run?.status === "running");
    if (!running) return row(d, item, ago(item.last_event), "");
    const run = item.run?.status === "running" ? item.run : null;
    const deadline = run?.deadline && !run.deadline.startsWith("0001-") ? new Date(run.deadline).getTime() : null;
    const left = deadline === null ? null : deadline - Date.now();
    return row(d, item, run ? `${run.unattended ? "Unattended · " : ""}Turn ${run.turns}${run.max_turns > 0 ? ` of ${run.max_turns}` : ""}${left === null ? "" : ` · ${left > 0 ? minutes(left) + " left" : "time up"}`}` : "Working", "run");
  };
  // foldersOf is the folders of the host d shows, each with its tasks. A
  // linked host's folder is folded by its host and path, this computer's by
  // its path, as it always was.
  const foldersOf = (d) => {
    const others = d.all().filter((s) => !s.archived && !(s.open && s.needs_answer) && matches(s));
    return byFolder(d, others).map(({ repo, name, tasks }) => {
      const key = d.host ? `${d.host}\n${repo}` : repo;
      const open = !!filter || !folded.has(key);
      const toggle = () => {
        if (folded.has(key)) folded.delete(key);
        else folded.add(key);
        saveFolded();
        rerender();
      };
      // The task on screen is never hidden behind "Show more".
      const all = !!filter || expanded.has(key) || (d.host === currentHost && tasks.slice(perFolder).some((t) => t.id === current));
      const shown = all ? tasks : tasks.slice(0, perFolder);
      return h(
        "div",
        { class: "nav-group folder" },
        heading(name, repo, tasks.length, open, filter ? null : toggle),
        open ? shown.map((item) => taskRow(d, item)) : null,
        open && shown.length < tasks.length ? h("button", { type: "button", class: "nav-more", onclick: () => { expanded.add(key); rerender(); } }, `Show ${tasks.length - shown.length} more`) : null,
      );
    });
  };
  const archiveOf = (d) => {
    const archived = d.archived().filter(matches);
    if (!archived.length) return null;
    const archiveOpen = showArchived.has(d.host) || !!filter || (d.host === currentHost && archived.some((t) => t.id === current));
    return h(
      "div",
      { class: "nav-group folder archived" },
      heading("Archived", "", archived.length, archiveOpen, filter ? null : () => { if (archiveOpen) showArchived.delete(d.host); else showArchived.add(d.host); rerender(); }),
      archiveOpen ? archived.map((item) => row(d, item, `${d.folderName(d.project(item))} · ${ago(item.last_event)}`, "")) : null,
    );
  };
  // hostSection is a host's heading, with its state, and its folders and
  // archived tasks while it can be read. The heading folds them away, as a
  // folder's does, and its state stays in view; a search shows every match.
  // A host is folded until it is opened, unlike a folder.
  const hostSection = (entry) => {
    const [dot, words, detail] = hostState(entry);
    const live = entry.conn.live;
    const key = entry.name;
    const open = !!filter || hostsOpen.has(key);
    const toggle = () => {
      if (hostsOpen.has(key)) hostsOpen.delete(key);
      else hostsOpen.add(key);
      saveList("nodwyn-hosts-open", hostsOpen);
      rerender();
    };
    const folders = live && open ? foldersOf(entry.desk) : [];
    return h(
      "section",
      { class: "nav-host", "aria-label": entry.label, dataset: { host: entry.name } },
      h(
        "button",
        { type: "button", class: "host-head", "aria-expanded": String(open), title: detail, disabled: !!filter, onclick: toggle },
        icon(open ? "down" : "right", 14),
        icon(entry.name ? "server" : "laptop", 15),
        h("span", { class: "name" }, entry.label),
        h("span", { class: "state" }, h("span", { class: `dot ${dot}` }), words),
      ),
      live ? (folders.length ? h("div", { class: "folders" }, folders) : null) : h("p", { class: "hint host-hint" }, detail || (entry.conn.state === "down" ? "Its tasks show again when it answers." : "Connecting…")),
      live && open ? archiveOf(entry.desk) : null,
    );
  };
  const folders = several ? [] : foldersOf(desk);
  const archive = several ? null : archiveOf(desk);
  const sections = several ? hosts.all().map(hostSection) : [];

  // What was said in the tasks is searched from the same box, anchored on
  // the task on screen, else the newest task in the folder Home starts in,
  // else the newest: the daemon takes the project from the task it is given,
  // on the host the task is on.
  const folder = chosenFolder();
  const all = desk.all().filter((s) => !s.archived);
  const onScreen = current ? hosts?.get(currentHost)?.desk || (currentHost ? null : desk) : null;
  const anchorDesk = onScreen?.sessions.get(current) ? onScreen : desk;
  const anchor = onScreen?.sessions.get(current) || all.find((s) => desk.project(s) === folder) || all[0] || desk.all()[0];
  const searchWords = () => (anchor && filter.trim() ? searchURL(anchor.id, filter.trim(), "project", anchorDesk) : "");
  const search = h("input", {
    class: "input",
    type: "search",
    placeholder: "Search tasks and conversations",
    "aria-label": "Search tasks and conversations",
    value: filter,
    oninput: () => {
      filter = search.value;
      rerender();
    },
    onkeydown: (event) => {
      if (event.key === "Enter" && searchWords()) {
        event.preventDefault();
        location.hash = searchWords();
        return;
      }
      if (event.key !== "Escape") return;
      searching = false;
      filter = "";
      rerender();
      nav.querySelector(".sidebar-top .icon-btn")?.focus();
    },
  });
  // The sidebar is drawn again on every keystroke and every change on the
  // desk. A search being typed keeps its focus and caret through that, or
  // each key would land before the last, and the page drawn after the
  // sidebar would take the focus for its own field.
  const was = searching && document.activeElement?.matches?.("#sidebar input[type=search]") ? document.activeElement : null;
  const typing = was && { start: was.selectionStart, end: was.selectionEnd };
  const link = (href, name, label) => h("a", { class: "nav-link", href, "aria-current": route.name === href.slice(2) ? "page" : null }, icon(name), h("span", {}, label));

  // Only the task list scrolls: the places stay where they are, and the
  // list keeps its place through each redraw. The sidebar names no model:
  // with several hosts the default model of this one says nothing about a
  // task on another, and the offline banner says when the daemon is gone.
  const kept = nav.querySelector(".nav-tasks")?.scrollTop || 0;
  const tasks = h(
    "div",
    { class: "nav-tasks" },
    searchWords() ? h("a", { class: "nav-task search-row", href: searchWords() }, h("span", { class: "title" }, icon("search", 14), h("span", {}, `Search conversations for “${filter.trim()}”`)), h("span", { class: "sub" }, "What was said in this folder's tasks")) : null,
    // ⌥⇧⌘↓ goes to the next of these (app.js), so the group says it is them.
    group("Needs you", needs, true, "needs-you"),
    folders.length ? h("div", { class: "folders" }, folders) : null,
    archive,
    sections,
    !several && !needs.length && !folders.length && !archive ? h("p", { class: "hint", style: "padding: 0 10px" }, filter ? "No task title matches." : "No tasks yet.") : null,
  );
  nav.replaceChildren(
    ...[
    h(
      "div",
      { class: "sidebar-top" },
      h("div", { class: "brand" }, "nodwyn", h("span", {}, ".")),
      h("button", { type: "button", class: "icon-btn", "aria-label": "Search", title: "Search tasks and conversations", "aria-expanded": String(searching), onclick: () => { searching = !searching; if (!searching) filter = ""; rerender(); if (searching) nav.querySelector("input[type=search]")?.focus(); } }, icon("search")),
    ),
    searching ? h("div", { class: "search" }, search) : null,
    h("a", { class: "new-task", href: "#/", onclick: () => setTimeout(() => document.getElementById("task")?.focus(), 0) }, icon("plus"), h("span", {}, "New task"), h("kbd", {}, "⌘N")),
    tasks,
    h("div", { class: "nav-links" }, link("#/connections", "plug", "Connections"), link("#/workspaces", "folder", "Workspaces"), link("#/schedules", "clock", "Schedules"), conn.has("host.list") ? link("#/hosts", "hosts", "Computers") : null, link("#/settings", "sliders", "Settings")),
    ].filter(Boolean),
  );
  tasks.scrollTop = kept;
  if (typing) {
    search.focus();
    search.setSelectionRange(typing.start, typing.end);
  }
}
