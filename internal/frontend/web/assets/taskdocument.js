// Documents (ADR 70): the PDFs, Word files, spreadsheets and presentations a
// task read, wrote or was given, each opened in the centre in place of the
// conversation. The host draws a PDF's page and reads the rest, so what comes
// here is a picture and strings, never the file: the picture is drawn on a
// canvas from its bytes, and every string is text. Its methods are TaskView's
// (task.js mixes them in).
import { h, icon, basename } from "./dom.js";

const isDocument = (path) => /\.(pdf|docx|xlsx|pptx)$/i.test(path);
// The tools that name a document as the model reads or makes one.
const tools = { "fs-read": ["path"], "doc-export": ["target"], "google-doc-upload": ["path"] };

function argsOf(args) {
  if (typeof args !== "string") return args || {};
  try {
    return JSON.parse(args) || {};
  } catch {
    return {};
  }
}

export const documentMethods = {
  // documents are the paths of the task's documents, the latest first, with
  // what the task did with each. A path is as the log has it: the host says
  // whether it may be shown.
  documents() {
    const found = new Map();
    const add = (path, what, name) => {
      if (typeof path !== "string" || !isDocument(path)) return;
      const before = found.get(path);
      found.delete(path);
      found.set(path, { path, name: name || path, what: before?.what === "wrote" ? "wrote" : what });
    };
    const totals = this.conn.has("session.totals") ? this.totalSnapshot : null;
    for (const p of totals?.changes || []) {
      if (p.path && (p.decision === "allow" || (p.decision === "confirm" && (p.answer === "yes" || p.answer === "turn")))) add(p.path, "wrote");
    }
    for (const f of totals?.files?.files || []) if (f.status !== "D") add(f.path, "wrote");
    for (const a of totals?.attachments || []) add(a.stored, "attached", a.name);
    for (const e of this.events()) {
      if (e.kind === "attach") add(e.payload?.stored, "attached", e.payload?.name);
      if (e.kind !== "tool.call") continue;
      const args = argsOf(e.payload?.args);
      for (const key of tools[e.payload?.name] || []) add(args[key], e.payload.name === "doc-export" ? "wrote" : "read");
    }
    return [...found.values()].reverse();
  },
  documentsPanel() {
    if (!this.conn.has("document.preview")) return null;
    const all = this.documents();
    if (!all.length) return null;
    const rows = all.slice(0, 12).map((d) =>
      h(
        "div",
        { class: "file-row" },
        icon("file", 15),
        h("span", { class: "mono", title: d.path }, d.name),
        h("span", { class: "badge plain" }, d.what),
        h("button", { type: "button", class: "btn small ghost document-open", "aria-label": `Open ${d.name}`, dataset: { keep: `document ${d.path}` }, onclick: () => this.openDocument(d.path) }, "Open"),
      ),
    );
    return h("section", { class: "panel" }, h("h2", {}, "Documents", all.length > 12 ? h("span", { class: "note" }, `${all.length} · latest shown`) : null), rows);
  },
  // openDocument shows a document, at a page of it when it has pages.
  openDocument(path, page = 1) {
    if (!this.el) return;
    if (this.inspecting === "review") this.rememberReview();
    this.inspecting = "document";
    this.el.inspector.classList.remove("review-view");
    this.el.transcript.hidden = true;
    this.el.inspector.hidden = false;
    this.controls();
    this.document = { path, page, answer: null, asked: null };
    this.el.inspector.scrollTop = 0;
    this.loadDocument();
    // On a phone the panel this was opened from is under the conversation.
    this.el.inspector.scrollIntoView({ block: "start" });
    this.el.inspector.querySelector(".document-close")?.focus({ preventScroll: true });
  },
  closeDocument() {
    const path = this.document?.path;
    this.document = null;
    this.closeInspector();
    [...(this.el?.side.querySelectorAll(".document-open") || [])].find((node) => node.dataset.keep === `document ${path}`)?.focus();
  },
  // A reply belongs only to the task, the document and the page that asked.
  async loadDocument() {
    const version = this.version;
    const state = this.document;
    const asked = (state.asked = {});
    this.drawDocument();
    let answer;
    try {
      answer = await this.conn.call("document.preview", { repo: this.item.repo, path: state.path, page: state.page });
      if (answer.jpeg) answer.picture = await picture(answer);
    } catch (error) {
      answer = { error: error.message };
    }
    if (version !== this.version || this.document !== state || state.asked !== asked) return;
    state.asked = null;
    state.answer = answer;
    if (this.inspecting === "document") this.drawDocument();
  },
  turnPage(to) {
    this.document.page = to;
    this.loadDocument();
  },
  drawDocument() {
    const { path, page, answer } = this.document;
    const view = this.el.inspector;
    // The control a page was turned with keeps the focus while the next page
    // is read and when it comes, so holding on to it turns page after page.
    const focused = view.contains(document.activeElement) ? document.activeElement.getAttribute("aria-label") : null;
    const pages = answer?.pages || 0;
    const turn = (label, to, name) => h("button", { type: "button", class: "btn small", "aria-label": label, disabled: to < 1 || to > pages, onclick: () => this.turnPage(to) }, icon(name, 14));
    view.replaceChildren(
      ...[
        h(
          "div",
          { class: "bar document-bar" },
          h("button", { type: "button", class: "btn small document-close", "aria-label": "Back to the conversation", onclick: () => this.closeDocument() }, icon("back", 14), "Conversation"),
          h("h2", { title: path }, basename(path)),
          pages > 1 ? h("div", { class: "document-pages" }, turn("Previous page", page - 1, "back"), h("span", { role: "status" }, answer.page === page ? `Page ${page} of ${pages}` : `Opening page ${page}…`), turn("Next page", page + 1, "right")) : null,
        ),
        answer?.about ? h("p", { class: "hint" }, `${answer.about}. ${answer.type === "pdf" ? "Drawn" : "Read"} by nodwyn on the computer the task runs on.`) : null,
        answer?.error ? h("p", { class: "error", role: "status" }, answer.error) : null,
        // The page before stays until the next one is here.
        answer ? this.documentBody(answer) : null,
        !answer ? h("p", { class: "hint", role: "status" }, "Opening…") : null,
      ].filter(Boolean),
    );
    if (focused) {
      const same = [...view.querySelectorAll("[aria-label]")].find((node) => node.getAttribute("aria-label") === focused);
      (same && !same.disabled ? same : view.querySelector(".document-close"))?.focus({ preventScroll: true });
    }
  },
  documentBody(answer) {
    const more = answer.cut ? h("p", { class: "hint" }, "There is more in the file than is shown here.") : null;
    if (answer.picture) {
      answer.picture.setAttribute("aria-label", `Page ${answer.page} of ${answer.name}`);
      return h("div", { class: "document-page" }, answer.picture);
    }
    if (answer.sheets) {
      return h(
        "div",
        { class: "document-sheets" },
        answer.sheets.map((sheet) => [
          h("h3", {}, sheet.name),
          sheet.rows.length
            ? h("div", { class: "document-table", tabindex: "0", role: "region", "aria-label": `Sheet ${sheet.name}` }, table(sheet.rows))
            : h("p", { class: "hint" }, "Nothing in this sheet."),
        ]),
        more,
      );
    }
    if (answer.error) return null;
    return h("div", {}, h("div", { class: "document-text" }, answer.text || "Nothing to read in this document."), more);
  },
};

// table draws rows with the letters and numbers a spreadsheet shows.
function table(rows) {
  const columns = Math.max(...rows.map((row) => row.cells.length));
  const letters = Array.from({ length: columns }, (_, i) => (i < 26 ? "" : String.fromCharCode(64 + Math.floor(i / 26))) + String.fromCharCode(65 + (i % 26)));
  return h(
    "table",
    {},
    h("thead", {}, h("tr", {}, h("td", {}), letters.map((l) => h("th", { scope: "col" }, l)))),
    h("tbody", {}, rows.map((row) => h("tr", {}, h("th", { scope: "row" }, row.number), letters.map((_, i) => h("td", {}, row.cells[i] || ""))))),
  );
}

// picture decodes a page onto a canvas. The page's CSP loads pictures only
// from the console's own files, and a canvas needs no exception to it: these
// are pixels, whatever the bytes were.
async function picture(answer) {
  const bytes = Uint8Array.from(atob(answer.jpeg), (c) => c.charCodeAt(0));
  const bitmap = await createImageBitmap(new Blob([bytes], { type: "image/jpeg" }));
  const canvas = h("canvas", { role: "img" });
  canvas.width = bitmap.width;
  canvas.height = bitmap.height;
  canvas.getContext("2d").drawImage(bitmap, 0, 0);
  bitmap.close();
  return canvas;
}
