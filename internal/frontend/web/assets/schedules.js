// The Schedules page (ADR 53): every task that starts by itself, with when it runs next, what today's runs came to and how the latest ended,
// in the daemon's words. A schedule is made on Home, in its Schedule dialog,
// with every choice a task has: there is one way to start a task.
import { h, toastError, redrawing } from "./dom.js";
import { nextLine, scheduleActions, manageSchedule } from "./schedule.js";
import { usd } from "./transcript.js";

// newSchedule says Home is to open its Schedule dialog once it is drawn,
// which New schedule asks for on its way there.
let newSchedule = false;
export function takeNewSchedule() {
  const asked = newSchedule;
  newSchedule = false;
  return asked;
}

// todayLine says what today's runs came to, and the day's limit if there is one.
function todayLine(s, dayCost) {
  const limit = dayCost ? ` of ${usd(dayCost)} a day` : "";
  if (!s.today?.runs) return dayCost ? `No run today · up to ${usd(dayCost)} a day` : "No run today";
  return `Today: ${s.today.runs} run${s.today.runs === 1 ? "" : "s"}${s.today.cost || limit ? ` · ${usd(s.today.cost || 0)}${limit}` : ""}`;
}

export function renderSchedules(root, ctx) {
  const { conn, desk, navigate } = ctx;
  const redraw = redrawing(root, "#schedules", () => renderSchedules(root, ctx));
  const items = [...desk.sessions.values()]
    .filter((item) => item.schedule?.definition)
    .sort((a, b) => Number(!!a.archived) - Number(!!b.archived) || (a.title || a.first_message || "").localeCompare(b.title || b.first_message || ""));
  const update = (item) => async (method, params = {}) => {
    try {
      await conn.call(method, { id: item.id, ...params });
      await desk.reload();
    } catch (error) {
      toastError(error.message);
    }
    redraw();
  };
  const row = (item) => {
    const s = item.schedule;
    const d = s.definition;
    const last = s.history?.[0];
    return h(
      "article",
      { class: "schedules-row", dataset: { id: item.id } },
      h(
        "div",
        { class: "schedules-main" },
        h("a", { class: "schedules-name", href: `#/task/${item.id}` }, item.title || item.first_message || "Scheduled task"),
        h("p", { class: "schedules-when" }, s.sentence || d.repeat),
        h("p", { class: s.held ? "hint warn" : "hint", title: s.timezone }, item.archived ? "Archived, so paused" : d.paused ? "Paused" : s.held || nextLine(s)),
        h("p", { class: "hint schedules-today" }, todayLine(s, d.day_cost), last ? ` · Last: ${last.what}` : ""),
      ),
      h(
        "div",
        { class: "row-actions" },
        ...scheduleActions(conn, d, item.archived, update(item)),
        h("button", { type: "button", class: "btn", onclick: () => manageSchedule(conn, item.id, async () => { await desk.reload(); redraw(); }) }, "Schedule…"),
      ),
    );
  };
  const body = h("div", { class: "schedules-list", "aria-label": "Schedules" });
  body.append(...items.map(row));
  if (!body.children.length) body.append(h("p", { class: "empty-note" }, "No schedules yet. One starts from Home, with its task's folder, model and limits."));
  const start = h(
    "div",
    { class: "row-actions" },
    conn.has("schedule.set") ? h("button", { type: "button", class: "btn dark", id: "new-schedule", onclick: () => { newSchedule = true; navigate("#/"); } }, "New schedule") : null,
  );
  root.replaceChildren(
    h(
      "main",
      { class: "page", id: "schedules" },
      h(
        "div",
        { class: "page-col" },
        h("div", { class: "page-head" }, h("h1", {}, "Schedules"), start),
        h("p", { class: "lede" }, "A schedule sends a message or runs a Scheme program in its task when its time comes. Here is when each runs next, what today's runs came to and how the latest ended."),
        body,
      ),
    ),
  );
}
