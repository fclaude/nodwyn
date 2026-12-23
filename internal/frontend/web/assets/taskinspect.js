// The inspectors under Details › Records (U3): fixed snapshots of the log, the plan
// record, the budget, the policy (with its editor) and the tools, drawn in
// the centre in place of the conversation. Its methods are TaskView's
// (task.js mixes them in).
import { h, icon, toast, toastError } from "./dom.js";
import { renderInspector } from "./inspectors.js";
import { policyChoices, renderPolicyEditor } from "./policy.js";

export const inspectorMethods = {
  async inspect(kind, reread = false) {
    if (this.inspecting === "review") this.rememberReview();
    this.el.inspector.classList.remove("review-view");
    const version = this.version;
    this.inspecting = kind;
    const view = this.el.inspector;
    this.el.transcript.hidden = true;
    view.hidden = false;
    this.controls();
    const title = { log: "Log", plan: "Plan record", budget: "Budget", policy: "Policy", tools: "Tools" }[kind];
    const back = h("button", { type: "button", class: "btn small", onclick: () => this.closeInspector() }, icon("back", 14), "Conversation");
    const refresh = h("button", { type: "button", class: "btn small", onclick: () => this.inspect(kind, true) }, "Refresh view");
    const content = h("div");
    const filter = h("input", { class: "input", placeholder: "kind prefix, e.g. guard.", "aria-label": "Kind prefix" });
    const count = h("input", { class: "input", type: "number", min: 1, max: 1000, value: "50", "aria-label": "Maximum records", style: "width:110px" });
    const form = kind === "log" ? h("form", { onsubmit: (e) => { e.preventDefault(); draw(); } }, filter, count, h("button", { class: "btn small", type: "submit" }, "Filter")) : null;
    view.replaceChildren(...[h("div", { class: "bar" }, back, h("h2", {}, title), refresh), this.historyCursor > 1 ? h("p", { class: "hint" }, "Records from the latest run and its inherited setup. Open earlier runs in Conversation to read their records.") : null, form, content].filter(Boolean));
    if (kind === "policy" && this.policy && !reread) return this.showPolicy(content);
    const snapshot = { events: this.events(), info: null, infoError: "This task is not open. Resume it to see its current configuration.", truncated: this.truncated };
    if (this.item.open && ["budget", "policy", "tools"].includes(kind)) {
      try {
        snapshot.info = await this.conn.call("session.info", { id: this.item.id });
      } catch (error) {
        snapshot.infoError = error.message;
      }
    }
    if (version !== this.version || this.inspecting !== kind) return;
    const draw = () => {
      renderInspector(content, kind, snapshot, filter.value, Number(count.value));
      if (kind === "policy" && this.item.open && this.conn.has("session.policy.read") && this.conn.has("session.policy.write"))
        policyChoices(content, (name) => this.policyOperation(name, false, content));
    };
    draw();
  },
  // keepPolicy leaves the policy editor's state for a save waiting on its
  // confirm, which is drawn in the conversation (policyOperation).
  closeInspector(keepPolicy = false) {
    const review = this.inspecting === "review";
    if (review) this.rememberReview();
    this.inspecting = null;
    if (!keepPolicy) this.policy = null;
    this.el.inspector.hidden = true;
    this.el.transcript.hidden = false;
    this.el.inspector.classList.remove("review-view");
    this.controls();
    if (review) {
      this.aside();
      this.el.side.querySelector(".review-open")?.focus({ preventScroll: true });
    }
  },
  showPolicy(content) {
    renderPolicyEditor(
      content,
      this.policy,
      (name) => this.policyOperation(name, false, content),
      () => this.policyOperation(this.policy.name, true, content),
      () => {
        this.policy = null;
        this.inspect("policy", true);
      },
    );
  },
  async policyOperation(name, write, content) {
    if (!this.item.open || this.busy) return toast("Policy files can be edited in an open, idle task.");
    const previous = this.policy;
    const request = { name, doc: write ? previous.doc : null, draft: write ? previous.draft : "", error: "", saved: false };
    this.policy = request;
    this.showPolicy(content);
    const params = { id: this.item.id, name };
    if (write) Object.assign(params, { revision: request.doc.Revision, content: request.draft });
    try {
      const started = await this.conn.call(write ? "session.policy.write" : "session.policy.read", params);
      // A save asks for a diff confirmation, drawn in the conversation,
      // which the editor hid: it is shown, and the editor, its draft kept,
      // comes back with what the save came to. Going back to the
      // conversation to answer used to drop the editor's state, and with it
      // the result and, on a refusal, the draft.
      if (write && this.inspecting === "policy") {
        this.closeInspector(true);
        toast("Review the change in the conversation to save it.");
      }
      this.expect(started.operation_id, (result) => {
        if (this.policy !== request) return;
        request.error = result.Err;
        request.saved = result.Saved;
        if (!result.Err && !result.Saved) {
          request.doc = result;
          request.draft = result.Content;
        }
        if (write) {
          if (result.Err) toastError(`Policy not saved: ${result.Err}`);
          else toast("Policy saved.");
          if (this.inspecting !== "policy") return this.inspect("policy");
        }
        if (this.inspecting === "policy") this.showPolicy(content);
      });
    } catch (error) {
      request.error = error.message;
      this.showPolicy(content);
    }
  },
};
