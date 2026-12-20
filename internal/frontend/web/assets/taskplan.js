// The plan pinned under the conversation: the latest ask's steps and the
// model's marks on them. Its methods are TaskView's (task.js mixes them in).

import { h } from "./dom.js";
import { planSteps, stepTitle } from "./transcript.js";

const openSteps = new Map(); // per task, the plan steps the reader unfolded, this tab only

export const planMethods = {
  // placePlan pins the latest ask's plan under the conversation, where the
  // work is, and above a request card: the steps, the model's marks, and the
  // step being worked on while a response runs. It is drawn again only when
  // the plan, a mark or the running state changes, since the conversation is
  // read aloud as it grows (aria-live) and a redraw would do so each time.
  placePlan() {
    if (this.loading || !this.el) return;
    const view = this.el.transcript;
    const current = view.querySelector(":scope > .plan-card");
    const plan = this.latestPlan();
    if (!plan) return void current?.remove();
    const key = JSON.stringify([plan.seq, [...plan.marks.values()], this.busy]);
    if (current?.dataset.key === key) return void view.append(current);
    const card = this.planCard(plan);
    card.dataset.key = key;
    current?.remove();
    view.append(card);
  },
  // latestPlan is the plan the last ask recorded (gate.plan) with the
  // model's marks on it, the latest per step: those a carried plan brings
  // from the run's earlier turns, then those since (plan.step). A mark is
  // the model's word; the transcript holds what shows it. An ask that
  // needed no plan has none to show.
  latestPlan() {
    const turn = this.lastTurn();
    const at = turn ? turn.tail.findLastIndex((e) => e.kind === "gate.plan") : -1;
    if (at < 0) return null;
    const event = turn.tail[at];
    const p = event.payload;
    const steps = planSteps(p.plan);
    if (p.noul === "proceed" || (!steps.length && !p.reason)) return null;
    const marks = new Map();
    for (const m of p.marks || []) marks.set(m.step, m);
    for (const e of turn.tail.slice(at + 1)) if (e.kind === "plan.step") marks.set(e.payload.step, e.payload);
    return { seq: event.seq, p, steps, marks };
  },
  planCard({ p, steps, marks }) {
    // Where the plan came from matters only when the judge said something
    // about it; "drafted", "not needed" and "judge unavailable" are the
    // plan gate's own codes and told a reader nothing.
    const judged =
      p.noul === "plan" && p.score
        ? `scored ${Number(p.score).toFixed(2)} by the judge`
        : p.noul === "required"
          ? p.score
            ? `required, scored ${Number(p.score).toFixed(2)}`
            : "required for this run"
          : p.noul === "carried"
            ? "carried over from an earlier turn"
            : p.noul === "model"
              ? "written by the model"
              : "";
    const done = [...marks.values()].filter((m) => m.state === "done").length;
    const note = steps.length && marks.size ? `${done} of ${steps.length} done${judged ? ` · ${judged}` : ""}` : judged;
    // While a response runs the step being worked on spins (style.css);
    // between responses it is only the next one.
    const card = h(
      "section",
      { class: ["plan-card", this.busy && "running"].filter(Boolean).join(" "), "aria-label": "Plan", dataset: { pinned: "" } },
      h("h2", {}, "Plan", h("span", { class: "note" }, note)),
    );
    if (!steps.length) {
      card.append(h("p", { class: "hint" }, p.reason));
      return card;
    }
    const next = steps.findIndex((_, i) => !marks.has(i + 1));
    // The card is drawn again as marks arrive, so a step the reader opened
    // would fold again at the next one; the fold lives here, per task.
    const opened = openSteps.get(this.item?.id) || new Set();
    openSteps.set(this.item?.id ?? "", opened);
    const items = steps.map((s, i) => {
      const m = marks.get(i + 1);
      const state = m ? m.state : i === next ? "next" : "";
      const said = m ? (m.state === "done" ? "Marked done" : "Skipped") + (m.note ? `: ${m.note}` : "") : undefined;
      // A step with more to say than its title — a detail, or the note
      // the model marked it with — folds: the title stands, and clicking
      // the step shows the whole of it and the note. By default neither
      // shows, so the plan reads at a glance.
      const title = stepTitle(s);
      if (title === s && !m?.note)
        return h("li", { class: state || undefined, title: said }, h("span", {}, h("span", { class: "text" }, s)));
      const alt = title !== s;
      const open = opened.has(s);
      const li = h(
        "li",
        {
          class: [state, "fold", alt && "alt", open && "open"].filter(Boolean).join(" "),
          title: said,
          onclick: () => {
            // Read the set, not the open the render captured: a click
            // that lands after a redraw would act on a stale boolean.
            opened.has(s) ? opened.delete(s) : opened.add(s);
            li.classList.toggle("open");
          },
        },
        h("span", {}, h("span", { class: "text" }, title), alt ? h("span", { class: "more" }, s) : null, m?.note ? h("small", {}, m.note) : null)
      );
      return li;
    });
    card.append(h("ol", { class: "plan" }, items));
    return card;
  },
};
