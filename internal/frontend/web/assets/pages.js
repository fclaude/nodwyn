// The pages that are not tasks: Connections and Workspaces (Settings is
// settings.js). They show what the daemon reports; where it reports nothing
// yet, they say so.
import { h, icon, repoName, shortPath, ago, toast, sizeOf, tablist, removal, labelBadge, basename, redrawing } from "./dom.js";
import { folderBrowser } from "./folders.js";
import { chooseFolder, forgetFolder } from "./home.js";
import { renderCredentials } from "./credentials.js";
import { choicesOf, carries } from "./modelpicker.js";

// ---------- workspaces ----------
let editing = ""; // the folder whose editor is open
let addingWorkspace = false; // the editor for a folder not on the list yet is open
let removing = ""; // the folder whose forgetting waits for confirmation
let reviewing = ""; // the folder whose startup files are open for review
let revoking = ""; // the folder whose trust waits to be revoked
// What each folder's index and startup files were last read as: the page is
// drawn again at every change of the desk, and its lines stood empty until
// read again, so a redraw shows these first and reads them anew.
const indexRead = new Map();
// hostsRead is the hosts each folder's commands reach without asking, by
// folder, as hosts.project.list last answered (ADR 65).
const hostsRead = new Map();
const trustRead = new Map();
export function renderWorkspaces(root, ctx) {
  const { desk, navigate, conn } = ctx;
  const counts = new Map();
  for (const item of desk.all()) {
    const entry = counts.get(desk.project(item)) || { tasks: 0, last: item.last_event };
    entry.tasks++;
    counts.set(desk.project(item), entry);
  }
  const canEdit = conn.has("workspace.save");
  const canRemove = conn.has("workspace.remove");
  const redraw = redrawing(root, "#workspaces", () => renderWorkspaces(root, ctx));
  // Removing forgets the name and the mounted folders; the folder and its
  // files stay, and tasks there keep their history.
  const remove = async (folder) => {
    const name = desk.folderName(folder);
    try {
      await conn.call("workspace.remove", { path: folder });
      removing = "";
      if (editing === folder) editing = "";
      forgetFolder(folder);
      await desk.refreshWorkspaces();
      toast(`Forgot ${name}. The folder, its files and its tasks are as they were.`);
    } catch (e) {
      toast(e.message);
    }
    redraw();
  };
  const row = (folder, ws) => {
    const count = counts.get(folder);
    const mounts = ws?.mounts || [];
    const asking = removing === folder;
    const actions = [
      asking ? null : h("button", { type: "button", class: "btn small", onclick: () => { chooseFolder(folder, desk); navigate("#/"); } }, "New task here"),
      asking || !canEdit ? null : h("button", { type: "button", class: "btn small ghost", onclick: () => { editing = editing === folder ? "" : folder; addingWorkspace = false; removing = ""; redraw(); } }, ws ? "Edit" : "Name it"),
      canRemove ? removal({ label: "Forget", name: `Forget ${desk.folderName(folder)}`, consequence: `Forget this folder? Its files and tasks stay.${ws?.label ? ` Its label ${ws.label} goes, so new tasks here may ask any model.` : ""}`, asking, ask: () => { removing = folder; redraw(); }, cancel: () => { removing = ""; redraw(); }, run: () => remove(folder) }) : null,
    ];
    const node = h(
      "div",
      { class: "list-row ws-row" },
      icon("folder", 18),
      h(
        "div",
        { class: "main" },
        h("strong", {}, ws ? ws.name : desk.folderName(folder)),
        h("span", { class: "mono", title: folder }, shortPath(folder, desk.home)),
        mounts.length ? h("span", {}, mounts.map((m) => `${shortPath(m.path, desk.home)} (${m.access === "write" ? "read and write" : "read only"})`).join(" · ")) : null,
        ws ? h("span", {}, ws.git ? "A git repository: git is the undo for what it has committed, and nodwyn keeps the rest." : "Not a git repository: nodwyn keeps the previous version of a file before it changes it.") : null,
        labelBadge(desk.labelsOf(folder)),
        ws?.earlier_tasks ? h("span", { class: "ws-earlier" }, "The model may search the earlier tasks here.") : null,
        indexLine(folder),
        hostsLine(folder),
        startupLine(folder),
        h("span", { class: "ws-count" }, count ? `${count.tasks} task${count.tasks === 1 ? "" : "s"} · ${ago(count.last)}` : "No tasks yet"),
      ),
      h("div", { class: "end" }, actions),
    );
    return editing === folder ? [node, editor(folder, ws)] : [node];
  };
  // indexLine says what the folder's repository index holds (ADR 50), read
  // after the row is drawn, with a way to forget it: it is built again at
  // the next search, so forgetting loses nothing but the time to build it.
  const indexLine = (folder) => {
    const line = h("span", { class: "ws-index" });
    if (!conn.has("index.status")) return line;
    const show = (info) => {
      if (!info.bytes) return line.replaceChildren();
      const forget = conn.has("index.forget")
        ? h("button", { type: "button", class: "btn small ghost", onclick: async () => {
            try {
              await conn.call("index.forget", { repo: folder });
              indexRead.delete(folder);
              toast("Forgot the search index. The next search builds it again.");
            } catch (e) {
              toast(e.message);
            }
            redraw();
          } }, "Forget the index")
        : null;
      line.replaceChildren(`Search index: ${info.files} files · ${sizeOf(info.bytes)}${info.updated ? ` · updated ${ago(info.updated)}` : ""}${info.trees > 1 ? ` · ${info.trees} working trees` : ""}`, forget || "");
    };
    if (indexRead.has(folder)) show(indexRead.get(folder));
    conn.call("index.status", { repo: folder }).then((info) => {
      indexRead.set(folder, info);
      show(info);
    }).catch(() => {});
    return line;
  };
  // hostsLine lists the hosts a person allowed the folder's commands to
  // reach from the work box without asking (ADR 65), read after the row is
  // drawn, each with Remove: a task opened later asks about it again. A
  // task open now keeps it until it ends.
  const hostsLine = (folder) => {
    const line = h("span", { class: "ws-hosts" });
    if (!conn.has("hosts.project.list")) return line;
    const show = (hosts) => {
      if (!hosts.length) return line.replaceChildren();
      const parts = ["Hosts its commands reach without asking: "];
      hosts.forEach((host, i) => {
        if (i) parts.push(" · ");
        parts.push(h("span", { class: "mono" }, host));
        if (conn.has("hosts.project.remove")) {
          parts.push(" ", h("button", { type: "button", class: "btn small ghost", "aria-label": `Remove ${host}`, onclick: async () => {
            try {
              await conn.call("hosts.project.remove", { repo: folder, host });
              hostsRead.delete(folder);
              toast(`Removed ${host}. A task opened later asks before reaching it.`);
            } catch (e) {
              toast(e.message);
            }
            redraw();
          } }, "Remove"));
        }
      });
      line.replaceChildren(...parts);
    };
    if (hostsRead.has(folder)) show(hostsRead.get(folder));
    conn.call("hosts.project.list", { repo: folder }).then((hosts) => {
      hostsRead.set(folder, hosts);
      show(hosts);
    }).catch(() => {});
    return line;
  };
  // startupLine says whether the folder's .nodwyn/init.scm and allow.toml are
  // trusted (ADR 45), read after the row is drawn. Their author is whoever
  // can commit to the repository, so the page shows them whole and trusting
  // names the revision shown; only a device signed in with a passkey is
  // offered it, after a touch of the passkey, and this computer's console
  // says where it is done (nodwyn trust).
  const startupLine = (folder) => {
    const line = h("span", { class: "ws-startup" });
    if (!conn.has("trust.read")) return line;
    const show = (state) => {
      if (!state.present) return line.replaceChildren();
      const words = state.trusted ? "Startup files (.nodwyn/init.scm and allow.toml) are trusted." : "Startup files (.nodwyn/init.scm and allow.toml) are not trusted: tasks here start without them.";
      const open = reviewing === folder;
      const parts = [words, " "];
      if (conn.has("trust.set")) parts.push(h("button", { type: "button", class: "btn small ghost", id: "trust-review-open", onclick: () => { reviewing = open ? "" : folder; revoking = ""; redraw(); } }, open ? "Hide" : "Review…"));
      else parts.push(h("span", { class: "hint" }, "Review them with nodwyn trust --repo on the computer nodwyn runs on."));
      line.replaceChildren(...parts);
      if (open && conn.has("trust.set")) line.append(trustPanel(folder, state));
    };
    if (trustRead.has(folder)) show(trustRead.get(folder));
    conn.call("trust.read", { repo: folder }).then((state) => {
      trustRead.set(folder, state);
      show(state);
    }).catch(() => {});
    return line;
  };
  const trustPanel = (folder, state) => {
    const act = async (revision, said) => {
      try {
        await conn.call("trust.set", { repo: folder, revision });
        trustRead.delete(folder);
        toast(said);
      } catch (e) {
        toast(e.message);
      }
      revoking = "";
      redraw();
    };
    const file = (name, text) => h("div", { class: "stack-md" }, h("strong", { class: "mono" }, name), text === null ? h("p", { class: "hint" }, "Absent.") : h("pre", { class: "mono ws-file" }, text));
    return h(
      "div",
      { class: "box ws-review", id: "trust-review" },
      h("p", {}, "Trusting lets this project's Scheme run as you. Read what follows: it is the project's own, written by whoever can commit to it. An old allow.toml grants nothing but is part of the review, so any change to either file needs another; other code these load or run is not covered."),
      state.reviewable
        ? [file(".nodwyn/init.scm", state.init), file(".nodwyn/allow.toml", state.allow)]
        : h("p", { class: "error" }, "These files are too large to read whole here. Review them with nodwyn trust on the computer nodwyn runs on."),
      h("p", { class: "hint" }, "Revision ", h("span", { class: "mono" }, state.revision)),
      h(
        "div",
        { class: "row-actions" },
        state.reviewable && !state.trusted ? h("button", { type: "button", class: "btn accent", id: "trust-accept", onclick: () => act(state.revision, "Trusted. Tasks already open here keep what they loaded: start them again.") }, "Trust this revision") : null,
        state.trusted
          ? removal({ label: "Revoke trust", consequence: "Revoke trust? Tasks started or resumed here then skip these files.", asking: revoking === folder, ask: () => { revoking = folder; redraw(); }, cancel: () => { revoking = ""; redraw(); }, run: () => act("", "Trust revoked. Tasks already open here keep what they loaded: start them again.") })
          : null,
      ),
    );
  };
  // editor names a folder and the folders outside it its tasks may use;
  // with no folder it adds one, and asks for its path first.
  const editor = (folder, ws) => {
    const mounts = (ws?.mounts || []).map((m) => ({ ...m }));
    const name = h("input", { class: "input", id: "ws-name", value: ws?.name || (folder ? desk.folderName(folder) : ""), placeholder: folder ? "" : "for example Receipts 2026", autocomplete: "off" });
    const pathInput = folder ? null : h("input", { class: "input", id: "ws-path", placeholder: "/absolute/path/to/a/folder", spellcheck: false, autocomplete: "off", required: true });
    const setPath = (p) => {
      pathInput.value = p;
      if (!name.value) name.value = p.replace(/\/+$/, "").split("/").pop();
    };
    // A folder opened in the browser names the workspace until a name is typed.
    const browser = !folder && !ctx.pickFolder && conn.has("folder.list") ? folderBrowser(conn, () => pathInput.value.trim(), (p) => {
      if (name.value === basename(pathInput.value)) name.value = "";
      setPath(p);
    }) : null;
    const error = h("p", { class: "error", role: "alert" });
    const list = h("div", { style: "display:flex;flex-direction:column;gap:8px" });
    const drawMounts = () =>
      list.replaceChildren(
        ...mounts.map((m, i) =>
          h(
            "div",
            { class: "row-actions" },
            h("span", { class: "mono", style: "flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis" }, m.path),
            h("select", { class: "input", "aria-label": "Access", onchange: (e) => (m.access = e.target.value) }, h("option", { value: "read", selected: m.access !== "write" }, "read only"), h("option", { value: "write", selected: m.access === "write" }, "read and write")),
            h("button", { type: "button", class: "btn small ghost", onclick: () => { mounts.splice(i, 1); drawMounts(); } }, "Remove"),
          ),
        ),
      );
    drawMounts();
    const mountPath = h("input", { class: "input", placeholder: "/absolute/path or ~/folder", "aria-label": "Folder to mount", spellcheck: false });
    // Searching earlier tasks is the person's choice for each folder, kept
    // with its name on this computer (ADR 50 §9); off unless ticked here.
    const earlier = h("input", { type: "checkbox", id: "ws-earlier", checked: !!ws?.earlier_tasks });
    // A label decides which models the folder's tasks may ask (ADR 71). The
    // hint says what the word typed would do, since a label no model carries
    // stops every task here.
    const words = [...new Set(["local", ...choicesOf(desk).flatMap((c) => c.labels || [])])];
    const label = h("input", { class: "input", id: "ws-label", value: ws?.label || "", list: "ws-labels", placeholder: "none", autocomplete: "off", autocapitalize: "off", spellcheck: false, oninput: () => explain() });
    const meaning = h("p", { class: "hint", id: "ws-label-means" });
    // Which models carry the label is ticked here, so a folder is labelled in
    // one place; Save writes it to the models, as Settings › Models would. A
    // model's address does not say whose machine it is (a gateway at home may
    // pass a request on), so none is ticked for the person.
    const models = h("div", { class: "ws-label-models" });
    const canLabel = conn.has("settings.model.write");
    let ticked = new Map();
    const explain = () => {
      const word = label.value.trim();
      meaning.textContent = !word
        ? "With a label, tasks here ask only the models that carry it. “local” also keeps their commands and tools off the network."
        : word === "local"
          ? "Tick the models that run on your own machines: tasks here ask no other. Their commands and tools reach no network, package downloads included, and nobody is asked."
          : "Tick the models tasks here may ask; they ask no other.";
      ticked = new Map(choicesOf(desk).map((c) => [c.name, carries(c, [word])]));
      models.replaceChildren(
        ...(!word ? [] : choicesOf(desk)).map((c) =>
          h(
            "label",
            { class: "check", dataset: { model: c.name } },
            h("input", { type: "checkbox", checked: ticked.get(c.name), disabled: !canLabel || !c.server, onchange: (e) => ticked.set(c.name, e.target.checked) }),
            `${c.model} · ${c.server || c.host}${c.server ? "" : " (labelled in config.toml)"}`,
          ),
        ),
      );
    };
    // labelModels writes the ticks that changed, and nothing else of the
    // models: efforts that are the provider's own stay its own, and the
    // default's effort is not its entry's, as in Settings › Models.
    const labelModels = async (word) => {
      for (const c of word ? choicesOf(desk) : []) {
        const has = carries(c, [word]);
        if (!c.server || ticked.get(c.name) === has) continue;
        const labels = has ? c.labels.filter((l) => l !== word) : [...(c.labels || []), word];
        desk.settings = await conn.call("settings.model.write", {
          ...(c.default ? {} : { name: c.name, effort: c.effort || "" }),
          server: c.server,
          model: c.model,
          efforts: String(c.published?.efforts || "") === String(c.efforts || "") ? [] : c.efforts,
          labels,
        });
      }
    };
    explain();
    const form = h(
      "form",
      {
        class: "card setup-form",
        style: folder ? "margin: 0 16px 16px" : "",
        onsubmit: async (event) => {
          event.preventDefault();
          const path = folder || pathInput.value.trim().replace(/\/+$/, "");
          if (!path.startsWith("/")) {
            error.textContent = "Give the folder's full path, starting with /.";
            return;
          }
          const existing = folder ? null : desk.workspace(path);
          if (existing) {
            error.textContent = `That folder is already on the list as ${existing.name}: edit it there.`;
            return;
          }
          try {
            const word = label.value.trim();
            if (word && ![...ticked.values()].some(Boolean)) {
              error.textContent = `Tick a model for the label ${word}, or no task here could start.`;
              return;
            }
            await labelModels(word);
            await conn.call("workspace.save", { path, name: name.value.trim(), mounts, earlier_tasks: earlier.checked, label: word });
            editing = "";
            addingWorkspace = false;
            await desk.refreshWorkspaces();
            toast(folder ? "Saved. Tasks you start here from now on use it." : "Added. Start a task there with New task here, or from Home.");
            redraw();
          } catch (e) {
            error.textContent = e.message;
          }
        },
      },
      folder ? null : h("div", { class: "field" }, h("label", { for: "ws-path" }, "Folder"), h("div", { class: "row-actions" }, pathInput, ctx.pickFolder ? h("button", { type: "button", class: "btn", onclick: async () => { try { const p = await ctx.pickFolder(); if (p) setPath(p); } catch (e) { error.textContent = String(e?.message || e); } } }, "Choose…") : null, browser?.button), browser?.box),
      h("div", { class: "field" }, h("label", { for: "ws-name" }, "Name"), name),
      h("div", { class: "field" }, h("label", { for: "ws-label" }, "Label"), label, h("datalist", { id: "ws-labels" }, words.map((w) => h("option", { value: w }))), meaning, models),
      h("div", { class: "field" }, h("label", {}, "Other folders nodwyn may use here"), list, h("div", { class: "row-actions" }, mountPath, ctx.pickFolder ? h("button", { type: "button", class: "btn small", onclick: async () => { const p = await ctx.pickFolder(); if (p) mountPath.value = p; } }, "Choose…") : null, h("button", { type: "button", class: "btn small", onclick: () => { const p = mountPath.value.trim(); if (p) { mounts.push({ path: p, access: "read" }); mountPath.value = ""; drawMounts(); } } }, "Add"))),
      h("div", { class: "field" }, h("label", { class: "check" }, earlier, "Let the model search the earlier tasks here"), h("p", { class: "hint" }, "Off, a task sees only its own conversation. On, the model can search this folder's other tasks and read back what was asked in them, its replies and what its tools returned, from the logs on this computer.")),
      h("p", { class: "hint" }, "Kept on this computer with the workspace's name, not in the folder. A read-only folder can be read but never changed."),
      error,
      h(
        "div",
        { class: "row-actions" },
        h("button", { type: "submit", class: "btn dark" }, folder ? "Save" : "Add this folder"),
        h("button", { type: "button", class: "btn ghost", onclick: () => { editing = ""; addingWorkspace = false; redraw(); } }, "Cancel"),
      ),
    );
    return form;
  };
  const named = desk.workspaces.flatMap((ws) => row(ws.path, ws));
  const others = desk.folders().filter((f) => !desk.workspace(f)).flatMap((f) => row(f, null));
  const adder = addingWorkspace && canEdit ? editor("", null) : null;
  root.replaceChildren(
    h(
      "main",
      { class: "page", id: "workspaces" },
      h(
        "div",
        { class: "page-col" },
        h("h1", {}, "Workspaces"),
        h("p", { class: "lede" }, "The folders nodwyn works in. A task is pinned to its folder and the folders mounted there: it reads and writes inside them and nowhere else."),
        canEdit && !adder ? h("div", { class: "row-actions" }, h("button", { type: "button", class: "btn", onclick: () => { addingWorkspace = true; editing = ""; removing = ""; redraw(); document.getElementById("ws-path")?.focus(); } }, icon("plus", 15), "Add a workspace")) : null,
        adder,
        named.length ? h("div", { class: "list" }, named) : null,
        others.length ? h("h2", { class: "section-title" }, named.length ? "Other folders tasks used" : "Folders tasks used") : null,
        others.length ? h("div", { class: "list" }, others) : null,
        !named.length && !others.length && !adder ? h("div", { class: "callout plain" }, canEdit ? "No workspaces yet. Add the folders you want nodwyn to work in." : "No folders yet. On Home, choose Add a folder.") : null,
      ),
    ),
  );
}

// ---------- connections ----------
let selectedServer = "";
let disconnecting = ""; // the server whose Disconnect waits for its confirm
let adding = false;
const inspections = new Map(); // server name -> { tools, manifest, approved, changed } or { error }

const connectionsTabs = [
  { id: "tools", label: "Tools" },
  { id: "credentials", label: "Credentials" },
];
// Workspaces and Models were tabs that only listed what their own pages
// manage: their addresses go to those pages.
const connectionsMoved = { workspaces: "#/workspaces", models: "#/settings/models" };

// connectionsDraws counts the page's draws: the page follows the desk, so a
// draw can start while another still waits for its lists, and only the latest
// is shown.
let connectionsDraws = 0;

export async function renderConnections(root, ctx) {
  const { conn } = ctx;
  if (connectionsMoved[ctx.tab]) {
    location.replace(connectionsMoved[ctx.tab]);
    return;
  }
  const tab = connectionsTabs.some((t) => t.id === ctx.tab) ? ctx.tab : "tools";
  const body = h("div", { style: "display:flex;flex-direction:column;gap:24px" });
  // The page is drawn again at every change of the desk. Such a redraw of the
  // tab on screen keeps it there until the new one has read its lists and is
  // swapped in, so the page never stands empty under its tabs while they are
  // read (on a slow machine it did, between any two changes). A first draw,
  // and one asked for by what the person did on the page (own), shows the
  // new page at once, its lists following: the old one, left clickable while
  // they were read, could take a confirm twice.
  const draw = ++connectionsDraws;
  const shown = ctx.own ? null : root.querySelector(`:scope > main.connections-page[data-tab="${tab}"]`);
  const current = () => draw === connectionsDraws && (shown ? root.contains(shown) : body.isConnected);
  const page = h(
    "main",
    { class: "page connections-page", dataset: { tab } },
    h(
      "div",
      { class: "page-col" },
      h("h1", {}, "Connections"),
      h("p", { class: "lede" }, "What nodwyn can reach and what it may do there: MCP servers, whose tools cross the same guard as the built-in ones, and the credentials it may send. Models are under ", h("a", { href: "#/settings/models" }, "Settings › Models"), ", folders under ", h("a", { href: "#/workspaces" }, "Workspaces"), "."),
      tablist({ label: "Connections", prefix: "connections", tabs: connectionsTabs, current: tab, href: (id) => `#/connections/${id}` }),
      body,
    ),
  );
  if (!shown) root.replaceChildren(page);
  const redraw = redrawing(root, ".connections-page", () => renderConnections(root, { ...ctx, own: true }));
  if (tab === "credentials") {
    if (conn.has("credentials.list")) await renderCredentials(body, { ...ctx, current }, redraw);
    else body.append(h("div", { class: "callout plain" }, "Credentials are listed by the computer nodwyn runs on."));
  } else await tools(body, ctx, redraw);
  // What was typed into the page on screen while the new one was read would
  // go with it: the desk's redraw is dropped then, as app.js drops one that
  // starts while a field is being edited (a key typed in meanwhile was lost,
  // and its Replace sent nothing).
  if (shown && current() && !typedInto(shown)) root.replaceChildren(page);
}

// typedInto says whether a field of node has the focus or holds something
// typed, as app.js's editing does.
function typedInto(node) {
  if (node.contains(document.activeElement) && document.activeElement.matches("input, textarea, select")) return true;
  return [...node.querySelectorAll("input, textarea")].some((el) => (el.type === "checkbox" || el.type === "radio" ? el.checked !== el.defaultChecked : el.value !== el.defaultValue));
}

async function tools(body, ctx, redraw) {
  const { conn } = ctx;
  let servers = [];
  if (conn.has("mcp.list")) {
    try {
      servers = await conn.call("mcp.list");
    } catch (error) {
      body.append(h("p", { class: "error" }, error.message));
    }
  }
  const canEdit = conn.has("mcp.save");
  // Whether contained servers can run here, and whose image is present.
  let runtime = null;
  if (servers.some(contained) && conn.has("mcp.runtime")) {
    try {
      runtime = await conn.call("mcp.runtime");
    } catch (error) {
      runtime = { runtime: "", detail: error.message, images: {} };
    }
  }
  const serverRow = (server) => {
    const on = Object.values(server.tools || {}).filter((t) => t.on).length;
    const inspection = inspections.get(server.name);
    const missing = contained(server) && runtime?.images?.[server.name] === "missing";
    const state =
      contained(server) && runtime && !runtime.runtime
        ? ["bad", "no runtime"]
        : missing
          ? ["warn", "needs pull"]
          : !server.manifest
            ? ["warn", "not reviewed"]
            : inspection?.changed
              ? ["warn", "changed"]
              : inspection?.error
                ? ["bad", local(server) ? "does not start" : "unreachable"]
                : ["ok", "pinned"];
    const where = contained(server)
      ? `Contained · ${imageName(server.image)} · network: ${networkWords(server)}`
      : boxed(server)
        ? `Boxed · ${server.command} · network: ${networkWords(server)}`
        : `HTTP · ${host(server.url)}`;
    return h(
      "button",
      { type: "button", class: `list-row server-row${selectedServer === server.name ? " selected" : ""}`, onclick: () => { selectedServer = selectedServer === server.name ? "" : server.name; adding = false; redraw(); } },
      icon(local(server) ? "box" : "plug", 18),
      h("div", { class: "main" }, h("strong", {}, server.name), h("span", {}, `${where} · ${on} tool${on === 1 ? "" : "s"} on`)),
      h("div", { class: "end" }, h("span", { class: `dot ${state[0]}` }), state[1]),
    );
  };
  body.append(
    ...[
    h("h2", { class: "section-title" }, "Built in"),
    // Which tools a task has depends on its folder and its approvals, so the
    // count is the task's own (Details); this row does not guess one from
    // whichever task happened to move last.
    h("div", { class: "list" }, h("div", { class: "list-row" }, icon("terminal", 18), h("div", { class: "main" }, h("strong", {}, "nodwyn"), h("span", {}, "Files, search, notes and commands, and the ones a folder defines. A task's Details lists the tools it has.")))),
    h("h2", { class: "section-title" }, "MCP servers"),
    servers.length ? h("div", { class: "list" }, servers.map(serverRow)) : h("p", { class: "hint" }, "No MCP servers yet. A server's tools stay off until you review them and choose which to offer."),
    canEdit ? h("div", { class: "row-actions" }, h("button", { type: "button", class: "btn", onclick: () => { adding = !adding; selectedServer = ""; redraw(); } }, icon("plus", 15), "Add a server")) : null,
    ].filter(Boolean),
  );
  if (adding && canEdit) body.append(addServer(ctx, redraw));
  const server = servers.find((s) => s.name === selectedServer);
  if (server) body.append(await serverDetail(server, ctx, redraw, runtime));
  body.append(h("div", { class: "callout plain" }, "An undeclared tool is treated as sending out and irreversible: every call asks you, and anything its credential isn't allowed to reach is refused."));
}

function host(u) {
  try {
    return new URL(u).host;
  } catch {
    return u;
  }
}

// A contained server runs here, in a container (ADR 23 W3b); a boxed one
// here too, in a work box of its own (ADR 23, amended 2026-12-19).
const contained = (server) => server.transport === "container";
const boxed = (server) => server.transport === "box";
const local = (server) => contained(server) || boxed(server);

// imageName is an image reference short enough for a row: its last path
// part and the start of its digest.
function imageName(ref = "") {
  const [name, digest = ""] = ref.split("@");
  return `${name.split("/").pop()}@${digest.slice(0, 19)}…`;
}

function networkWords(server) {
  return server.network?.length ? server.network.join(", ") : "none";
}

// words splits a field into its entries: commas, spaces or new lines.
const words = (text) => text.split(/[\s,]+/).filter(Boolean);

function addServer(ctx, redraw) {
  const { conn, desk } = ctx;
  const name = h("input", { class: "input", id: "mcp-name", placeholder: "for example linear", required: true, pattern: "[a-z][a-z0-9\\-]{0,31}" });
  const url = h("input", { class: "input", id: "mcp-url", placeholder: "https://mcp.example.com/mcp", required: true, spellcheck: false });
  const image = h("input", { class: "input", id: "mcp-image", placeholder: "ghcr.io/example/mcp-notes@sha256:…", spellcheck: false });
  const network = h("input", { class: "input", id: "mcp-network", placeholder: "none; or api.example.com, uploads.example.com:8443", spellcheck: false });
  const mounts = h("input", { class: "input", id: "mcp-mounts", placeholder: "none; or docs, out:write", spellcheck: false });
  const command = h("input", { class: "input", id: "mcp-command", placeholder: "the image's own", spellcheck: false });
  const args = h("textarea", { class: "input", id: "mcp-args", rows: 2, placeholder: "one per line; the image's own if empty", spellcheck: false });
  const commandHint = h("p", { class: "hint" });
  const mountsHint = h("p", { class: "hint" });
  const envName = h("input", { class: "input", id: "mcp-env", placeholder: "for example NOTION_TOKEN", spellcheck: false });
  const key = h("input", { class: "input", id: "mcp-key", type: "password", autocomplete: "off", placeholder: "only if the server needs one" });
  const keyHint = h("p", { class: "hint" });
  const error = h("p", { class: "error", role: "alert" });
  const folders = desk.folders();
  const chosen = new Set();
  let kind = "http";
  const remoteFields = h("div", { class: "fields" }, h("div", { class: "field" }, h("label", { for: "mcp-url" }, "Server address"), url, h("p", { class: "hint" }, "A remote server over HTTPS. nodwyn runs nothing of it on this computer.")));
  const imageField = h("div", { class: "field" }, h("label", { for: "mcp-image" }, "Image"), image, h("p", { class: "hint" }, "Pinned by its digest, never a tag: the server cannot change under you. Pull it from the server's page once added; a task never downloads one."));
  // The fields of a server nodwyn runs here: in a container, from an image,
  // or in a work box of its own, a program of this computer.
  const localFields = h(
    "div",
    { class: "fields", hidden: true },
    imageField,
    h("div", { class: "field" }, h("label", { for: "mcp-command" }, "Command"), command, args, commandHint),
    h("div", { class: "field" }, h("label", { for: "mcp-network" }, "Hosts it may reach"), network, h("p", { class: "hint" }, "Through nodwyn's proxy, which lets through these hosts alone (ports 443 and 80, or the one you write) and records every attempt. Empty: no network at all.")),
    h("div", { class: "field" }, h("label", { for: "mcp-mounts" }, "Folders it sees"), mounts, mountsHint),
    h("div", { class: "field" }, h("label", { for: "mcp-env" }, "Key variable"), envName, h("p", { class: "hint" }, "The environment variable the server reads its key from, if it needs one.")),
  );
  const describe = () => {
    keyHint.textContent =
      kind === "http"
        ? "Kept in the keychain and sent only to this server's address, as a bearer Authorization header."
        : "Kept in the keychain and given to the server when it starts, as the variable above, only if it is allowed for every host it may reach.";
    commandHint.textContent =
      kind === "box"
        ? "The program to run, by its full path or a name on your PATH, and its arguments, one per line; no shell. It reads the system and your toolchains, not the rest of your home folder. To run npx or uvx, list their registry among the hosts."
        : "Only to replace what the image runs; no shell.";
    command.placeholder = kind === "box" ? "for example npx, or /opt/notes/bin/notes-mcp" : "the image's own";
    args.placeholder = kind === "box" ? "one per line, such as -y and @example/mcp-notes" : "one per line; the image's own if empty";
    mountsHint.textContent = `Folders of the workspace, read-only unless you write :write; it sees them ${kind === "box" ? "where they are" : "under /workspace"}. Empty: none of your files.`;
  };
  describe();
  const choose = (value) => (e) => {
    kind = value;
    for (const b of e.target.parentElement.children) b.setAttribute("aria-pressed", String(b === e.target));
    remoteFields.hidden = kind !== "http";
    localFields.hidden = kind === "http";
    imageField.hidden = kind !== "container";
    url.required = kind === "http";
    image.required = kind === "container";
    command.required = kind === "box";
    describe();
  };
  return h(
    "form",
    {
      class: "card setup-form",
      onsubmit: async (event) => {
        event.preventDefault();
        error.textContent = "";
        const server = { name: name.value.trim(), workspaces: [...chosen], tools: {} };
        if (kind !== "http") {
          Object.assign(server, { transport: kind, network: words(network.value), mounts: words(mounts.value), args: args.value.split("\n").map((a) => a.trim()).filter(Boolean) });
          if (kind === "container") server.image = image.value.trim();
          if (command.value.trim()) server.command = command.value.trim();
          if (key.value) server.position = `env:${envName.value.trim()}`;
        } else server.url = url.value.trim();
        const params = { server };
        if (key.value) params.api_key = key.value;
        key.value = "";
        try {
          await conn.call("mcp.save", params);
          adding = false;
          selectedServer = params.server.name;
          redraw();
        } catch (e) {
          error.textContent = e.message;
        }
      },
    },
    h("div", { class: "field" }, h("label", { for: "mcp-name" }, "Name"), name, h("p", { class: "hint" }, "Lower-case letters, digits and dashes. Its tools appear as name/tool.")),
    h(
      "div",
      { class: "field" },
      h("label", {}, "Where it runs"),
      h(
        "div",
        { class: "row-actions" },
        h("button", { type: "button", class: "chip", "aria-pressed": "true", onclick: choose("http") }, "Remote, over HTTPS"),
        h("button", { type: "button", class: "chip", "aria-pressed": "false", onclick: choose("box") }, "In a box, on this computer"),
        h("button", { type: "button", class: "chip", "aria-pressed": "false", onclick: choose("container") }, "Contained, on this computer"),
      ),
    ),
    remoteFields,
    localFields,
    h("div", { class: "field" }, h("label", { for: "mcp-key" }, "API key"), key, keyHint),
    h("div", { class: "field" }, h("label", {}, "Offer it in"), h("div", { class: "row-actions" }, folders.map((f) => h("button", { type: "button", class: "chip", "aria-pressed": "false", onclick: (e) => { const on = e.target.getAttribute("aria-pressed") !== "true"; e.target.setAttribute("aria-pressed", String(on)); if (on) chosen.add(f); else chosen.delete(f); } }, desk.folderName(f))))),
    error,
    h("div", { class: "row-actions" }, h("button", { type: "submit", class: "btn dark" }, "Add and review its tools"), h("button", { type: "button", class: "btn ghost", onclick: () => { adding = false; redraw(); } }, "Cancel")),
  );
}

// localWords says what a local server can reach, for its page.
function localWords(server, runtime) {
  const mounts = (server.mounts || []).map((m) => (m.endsWith(":write") ? `${m.slice(0, -6)} (may write)` : `${m.replace(/:read$/, "")} (read-only)`));
  const reach = server.network?.length ? `no way out but nodwyn's proxy, to ${server.network.join(", ")}` : "no network at all";
  const folders = mounts.length ? `the workspace folders ${mounts.join(", ")}` : "none of your files";
  if (boxed(server)) return `A boxed server: nodwyn runs this program on this computer, in a work box of its own, with ${reach}, and ${folders}. It reads the system and your toolchains, not the rest of your home folder, nodwyn's or the task's. It gets the arguments of the calls you allow, and is stopped when the task ends.`;
  const how = runtime?.runtime ? ` with ${runtime.runtime}` : "";
  return `A contained server: nodwyn runs it on this computer${how}, in a container from this image, with ${reach}, and ${folders}. It gets the arguments of the calls you allow, and is removed when the task ends.`;
}

// commandLine is how a boxed server's program is shown: its command and
// arguments.
const commandLine = (server) => [server.command, ...(server.args || [])].join(" ");

async function serverDetail(server, ctx, redraw, runtime) {
  const { conn, desk } = ctx;
  const canEdit = conn.has("mcp.save");
  const isContained = contained(server);
  const isLocal = local(server);
  const starting = isContained ? "Starting it in a container to read its tools…" : boxed(server) ? "Starting it in its box to read its tools…" : `Connecting to ${host(server.url)} to read its tools…`;
  const panel = h("section", { class: "card server-detail" }, h("p", { class: "hint" }, starting));
  // A contained server whose image is not here, or with no runtime to run
  // it, is not started: the page says what is missing instead.
  const missing = isContained && runtime?.images?.[server.name] === "missing";
  const noRuntime = isContained && runtime && !runtime.runtime;
  let inspection = inspections.get(server.name);
  if (!inspection && (missing || noRuntime)) inspection = { error: noRuntime ? runtime.detail : "its image is not on this computer" };
  if (!inspection && conn.has("mcp.inspect")) {
    try {
      inspection = await conn.call("mcp.inspect", { name: server.name });
    } catch (error) {
      inspection = { error: error.message };
    }
    inspections.set(server.name, inspection);
  }
  const draft = JSON.parse(JSON.stringify(server));
  draft.tools ||= {};
  draft.workspaces ||= [];
  const liveNames = (inspection?.tools || []).map((t) => t.name);
  const names = [...new Set([...liveNames, ...Object.keys(draft.tools)])].sort();
  const effectSelect = (name) =>
    h(
      "select",
      { class: "input", "aria-label": `What ${name} does`, disabled: !canEdit, onchange: (e) => { draft.tools[name] = { ...(draft.tools[name] || {}), effect: e.target.value }; } },
      h("option", { value: "", selected: !draft.tools[name]?.effect }, "not declared: asks every call"),
      h("option", { value: "read", selected: draft.tools[name]?.effect === "read" }, "reads"),
      h("option", { value: "write", selected: draft.tools[name]?.effect === "write" }, "changes things"),
    );
  const offered = (name) => {
    const box = h("input", { type: "checkbox", "aria-label": `Offer ${name}`, checked: !!draft.tools[name]?.on, disabled: !canEdit || !liveNames.includes(name), onchange: (e) => { draft.tools[name] = { ...(draft.tools[name] || {}), on: e.target.checked }; } });
    return box;
  };
  const rows = names.map((name) => {
    const live = inspection?.tools?.find((t) => t.name === name);
    return h(
      "tr",
      {},
      h("td", {}, h("span", { class: "mono" }, name), live?.description ? h("div", { class: "hint", style: "max-width:360px" }, live.description.slice(0, 180)) : h("div", { class: "hint" }, liveNames.length ? "no longer offered by the server" : "")),
      h("td", {}, effectSelect(name)),
      h("td", {}, offered(name)),
    );
  });
  const pull = async (e) => {
    e.target.disabled = true;
    e.target.textContent = "Pulling…";
    try {
      // The daemon gives a pull thirty minutes, and the bridge a little more.
      await conn.call("mcp.pull", { name: server.name }, 32 * 60 * 1000);
      inspections.delete(server.name);
      toast("Pulled. Review its tools before nodwyn offers any.");
      redraw();
    } catch (err) {
      toast(err.message);
      e.target.disabled = false;
      e.target.textContent = "Pull the image";
    }
  };
  const banner = missing
    ? h(
        "div",
        { class: "callout" },
        h("div", {}, h("strong", {}, "Its image is not on this computer. "), "Pulling downloads it from its registry, by its digest; nothing else in nodwyn downloads a server, and a task never does."),
        canEdit && conn.has("mcp.pull") ? h("button", { type: "button", class: "btn dark", style: "margin-left:auto", onclick: pull }, "Pull the image") : null,
      )
    : noRuntime
      ? h("div", { class: "callout" }, `It cannot run here: ${runtime.detail}. Remote servers still work.`)
      : inspection?.error
    ? h("div", { class: "callout" }, isLocal ? `It did not start: ${inspection.error}` : `Could not reach it: ${inspection.error}`)
    : !server.manifest
      ? h("div", { class: "callout" }, h("div", {}, h("strong", {}, "Review these tools before nodwyn offers any. "), "Approving pins this exact tool list: if the server changes a name, description or schema, its tools stop until you review again."))
      : inspection?.changed
        ? h("div", { class: "callout" }, h("div", {}, h("strong", {}, "Its tool list changed since you approved it. "), "Its tools are off in new tasks until you review and approve the new list. ", h("span", { class: "mono" }, `${(inspection.approved || "").slice(0, 8)}… → ${(inspection.manifest || "").slice(0, 8)}…`)))
        : null;
  const approve = canEdit && inspection?.manifest && (inspection.changed || !server.manifest)
    ? h(
        "button",
        {
          type: "button",
          class: "btn dark",
          onclick: async () => {
            try {
              await conn.call("mcp.save", { server: draft });
              await conn.call("mcp.approve", { name: server.name, manifest: inspection.manifest });
              inspections.delete(server.name);
              toast("Approved. New tasks in its workspaces offer the tools you turned on.");
              redraw();
            } catch (e) {
              toast(e.message);
            }
          },
        },
        "Approve this tool list",
      )
    : null;
  const workspaceChips = h(
    "div",
    { class: "row-actions" },
    desk.folders().map((f) => h("button", { type: "button", class: "chip", "aria-pressed": String(draft.workspaces.includes(f)), disabled: !canEdit, onclick: (e) => { const on = !draft.workspaces.includes(f); draft.workspaces = on ? [...draft.workspaces, f] : draft.workspaces.filter((x) => x !== f); e.target.setAttribute("aria-pressed", String(on)); } }, desk.folderName(f))),
  );
  panel.replaceChildren(
    ...[
    h(
      "div",
      { class: "card-head" },
      h("div", { style: "display:flex;flex-direction:column;gap:2px" }, h("strong", { style: "font-size:17px" }, server.name), h("span", { class: "hint mono" }, isContained ? server.image : boxed(server) ? commandLine(server) : server.url)),
      canEdit
        ? h(
            "div",
            { class: "row-actions", style: "margin-left:auto" },
            removal({
              label: "Disconnect",
              consequence: `Disconnect ${server.name}? Its approved tool list and the folders it is offered in are dropped: adding it again means a new review.`,
              asking: disconnecting === server.name,
              ask: () => ((disconnecting = server.name), redraw()),
              cancel: () => ((disconnecting = ""), redraw()),
              run: async () => {
                disconnecting = "";
                try {
                  await conn.call("mcp.remove", { name: server.name });
                  selectedServer = "";
                  inspections.delete(server.name);
                } catch (e) {
                  toast(e.message);
                }
                redraw();
              },
            }),
          )
        : null,
    ),
    h("p", { class: "hint" }, isLocal ? localWords(server, runtime) : "A remote server: nodwyn sends it the arguments of the calls you allow, and runs nothing of it on this computer."),
    banner,
    h("div", { class: "field" }, h("label", {}, "Offered in"), workspaceChips),
    names.length ? h("table", { class: "table" }, h("thead", {}, h("tr", {}, h("th", {}, "Tool"), h("th", {}, "What it does to the world"), h("th", {}, "Offered"))), h("tbody", {}, rows)) : null,
    server.credential
      ? h(
          "div",
          { class: "file-row" },
          icon("key", 15),
          h(
            "div",
            {},
            h("span", { class: "mono" }, server.credential),
            " in the keychain. ",
            h(
              "span",
              { class: "hint" },
              isLocal
                ? `Given to the server when it starts, as the ${server.position.replace(/^env:/, "")} variable, only if it is allowed for every host it may reach (${networkWords(server)}). It stays valid as long as the token does; the model never sees the value.`
                : `Only for ${host(server.url)} · POST · as ${server.position}. nodwyn adds it at the last step; the model never sees the value.`,
            ),
          ),
        )
      : h("p", { class: "hint" }, isLocal ? "No credential: the server starts with no key." : "No credential: requests go without one."),
    canEdit
      ? h(
          "div",
          { class: "row-actions" },
          h("button", { type: "button", class: "btn", onclick: async () => { try { await conn.call("mcp.save", { server: draft }); toast("Saved. New tasks use it."); inspections.delete(server.name); redraw(); } catch (e) { toast(e.message); } } }, "Save"),
          approve,
          h("button", { type: "button", class: "btn ghost", onclick: () => { inspections.delete(server.name); redraw(); } }, "Check again"),
        )
      : null,
    ].filter(Boolean),
  );
  return panel;
}
