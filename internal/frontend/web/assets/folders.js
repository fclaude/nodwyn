// The folder chooser of a console in a browser (folder.list): a window of
// nodwyn's own opens the system's instead, and a device that may not add
// folders types a path. It names folders one at a time, and what is open in it
// is what is chosen.
import { h, icon } from "./dom.js";

// folderBrowser is a Browse button and the list it opens. pick is told each
// folder opened that a task may work in; from is where the list starts.
export function folderBrowser(conn, from, pick) {
  const box = h("div", { class: "folder-browser", hidden: true, role: "group", "aria-label": "Choose a folder" });
  // Only the latest folder asked for is drawn: a slow disk may answer after
  // the person went elsewhere.
  let asked = 0;
  const open = async (path) => {
    const mine = ++asked;
    let at;
    try {
      at = await conn.call("folder.list", path ? { path } : {});
    } catch (error) {
      if (mine !== asked) return;
      box.querySelector("[role=alert]")?.remove();
      box.prepend(h("p", { class: "error", role: "alert" }, error.message));
      return;
    }
    if (mine !== asked) return;
    if (!at.refused) pick(at.path);
    const inside = (name) => `${at.path === "/" ? "" : at.path}/${name}`;
    const up = h("button", { type: "button", class: "btn small ghost", "aria-label": "Up one folder", disabled: !at.parent, onclick: () => open(at.parent) }, icon("up", 14), "Up");
    const list = h("ul", { class: "folder-list" }, at.folders.map((name) => h("li", {}, h("button", { type: "button", class: "btn small ghost", onclick: () => open(inside(name)) }, icon("folder", 14), name))));
    box.replaceChildren(
      h("div", { class: "row-actions" }, up, h("span", { class: "mono", title: at.path }, at.path), at.git ? h("span", { class: "badge plain" }, "git") : null),
      at.folders.length ? list : h("p", { class: "hint" }, "No folders in here."),
      h("p", { class: "hint" }, at.refused ? "Open the folder to work in." : "This folder is chosen. Open one in it to choose that instead.", at.omitted ? ` ${at.omitted} more are not listed: type the path.` : ""),
    );
    (list.querySelector("button") || up).focus();
  };
  const button = h("button", { type: "button", class: "btn", "aria-expanded": "false", onclick: () => {
    box.hidden = !box.hidden;
    button.setAttribute("aria-expanded", String(!box.hidden));
    if (!box.hidden) open(from());
  } }, "Browse…");
  return { button, box };
}
