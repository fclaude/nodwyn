// The task view's composer: the reply box and its drafts, sending, queueing
// and steering, and what the next message is answered with (the model, the
// judge, Don't ask). Its methods are TaskView's (task.js mixes them in), so
// `this` is the view; the state it keeps is listed in TaskView's constructor.
import { h, toast, toastError } from "./dom.js";
import { choiceNamed, effortLabel } from "./modelpicker.js";

export const drafts = new Map(); // per task, this tab only
export const views = new Set(); // every view not disposed, for keepDraft

// fitReply sizes the reply box to what it holds, or to its placeholder when
// empty, up to 240px: a box of one row showed a scrollbar for a placeholder
// that wraps, and kept a draft's height after it was sent or replaced.
export function fitReply(reply) {
  // A hidden box measures nothing: it keeps its rows until it is drawn.
  if (!reply.getClientRects().length) return void (reply.style.height = "");
  reply.style.height = "auto";
  const full = reply.scrollHeight;
  reply.style.height = Math.min(240, full) + "px";
  reply.style.overflowY = full > 240 ? "auto" : "hidden";
}

// keepDraft puts a message that was not sent into task id's reply box: at
// once in a view that has the task, else when one opens it.
export function keepDraft(id, text) {
  drafts.set(id, text);
  for (const view of views) {
    if (view.item?.id !== id || !view.el) continue;
    view.el.reply.value = text;
    view.controls();
  }
}

export const composerMethods = {
  controls() {
    if (!this.el) return;
    const open = !!this.item?.open;
    const prompt = !!this.activePrompt();
    // On a phone the card that asks gets the screen: the reply box, which
    // would only say to answer it first, is out of the way (style.css).
    this.root.classList.toggle("asking", prompt);
    const lost = open && this.info?.model?.unavailable;
    const delegates = this.info?.delegates || [];
    this.el.helpers.hidden = !open || !delegates.length;
    this.el.helpers.textContent = delegates.length ? `May hand work to: ${delegates.join(", ")}` : "";
    // A saved task can be answered: sending resumes it first.
    const resumable = !open && this.conn.has("session.resume") && !this.desk.keysLocked;
    const canSend = this.conn.live && this.conn.has("session.send") && (open || resumable) && !this.loading && !this.acting && !this.uploading && !lost;
    this.el.form.hidden = !this.conn.has("session.send") || !!this.inspecting;
    // While a message or an answer is on its way the reply box is read-only,
    // not disabled: disabling the field being typed in drops the focus to the
    // page, so the next message needed a click, and a bare y or n typed
    // meanwhile answered the next request card.
    const busyHere = this.acting || this.uploading;
    this.el.reply.disabled = !canSend && !busyHere;
    this.el.reply.readOnly = busyHere;
    this.el.reply.placeholder = this.failed
      ? "The conversation did not load: use Retry."
      : !open
      ? this.desk.keysLocked
        ? "Unlock your keys above to continue this task."
        : "This task is saved. Reply to resume it and carry on."
      : lost
        ? "Choose a model below to continue."
      : prompt
        ? "Answer the request above first."
        : this.busy
          ? "Working… send after current tools, or queue for later."
          : "Steer it, or answer in words…";
    fitReply(this.el.reply);
    // A run owns its turns; ordinary responses can be steered by Send or
    // Enter. Pending requests still need their own answer first.
    const running = this.item?.run?.status === "running";
    const later = this.busy && !running;
    this.el.send.disabled = !canSend || this.queuing || running || prompt || !this.el.reply.value.trim();
    this.el.send.title = later ? "Correct the next model request without stopping work" : "Send message";
    this.el.later.hidden = !later;
    this.el.interrupt.disabled = this.el.queue.disabled = !later || this.el.send.disabled;
    for (const b of this.el.form.querySelectorAll("[aria-label='Attach a file']")) b.disabled = !canSend || !open || this.busy || prompt;
    for (const control of this.el.transcript.querySelectorAll(".ask-card button, .ask-card input")) control.disabled = this.acting || !this.conn.live;
    // A run that answers its own confirms has no questions to stop asking,
    // and a task Settings does not offer the switch to shows it only while
    // it is still on, so it can be turned off.
    const run = this.item?.run;
    const box = this.el.dontAsk;
    // This computer turns it on only once Settings offers it; a paired device
    // (whose hello lacks the methods that are this computer's) turns it off,
    // so it shows the box only while it is on.
    const onComputer = this.conn.has("session.model.set");
    const offered = onComputer ? !!(this.info?.approve_all_offered || this.info?.approve_all) : !!this.info?.approve_all;
    box.hidden = !this.conn.has("session.approve_all") || !open || !offered || !!(running && (run.auto_approve || run.unattended || run.judge));
    const alone = this.el.unattended;
    alone.hidden = !this.conn.has("session.run") || !open || this.busy || running || prompt;
    if (alone.hidden && !this.acting) alone.querySelector("input").checked = false;
    alone.classList.toggle("on", alone.querySelector("input").checked);
    const check = box.querySelector("input");
    const approveAll = this.switching ? this.approveAllPending : !!this.info?.approve_all;
    check.checked = !!approveAll;
    check.disabled = !this.info || this.switching || !this.conn.live;
    box.classList.toggle("on", check.checked);
    this.drawModel();
  },
  // noteModel keeps what the log says the conversation talks to, which is all
  // a task that is not open has to show.
  noteModel(kind, p) {
    if (kind === "session.model") this.logModel = { model: p.model, effort: p.effort || "", queued: !!p.queued };
    else if (!this.logModel || (kind === "session.resume" && this.logModel.model !== p.model)) this.logModel = { model: p.model, effort: "" };
  },
  // drawModel shows the conversation's model and effort, and what a change
  // will do: it takes effect from the next message, and one chosen while a
  // response runs waits for the response to end, which the lines under the
  // picker say.
  drawModel() {
    const picker = this.picker;
    if (!picker || !this.item) return;
    const m = this.info?.model;
    const shown = !!this.item.open && !!m && !!this.desk.settings?.choices && !this.failed;
    picker.el.hidden = !shown;
    if (!shown) return;
    const words = (s) => `${s.model}${s.effort ? ` · ${effortLabel(s.effort)} effort` : ""}`;
    // A choice that is queued is the one the person made last, so it is the one shown.
    const chosen = m.queued || m;
    const selection = m.unavailable ? null : { name: chosen.name || "", server: chosen.server || "", model: chosen.model, effort: chosen.effort || "" };
    const listed = choiceNamed(this.desk, chosen.name);
    const extra = listed ? null : { model: chosen.model, efforts: m.efforts || [], effort: "" };
    const running = this.item.run?.status === "running";
    const canChoose = this.conn.has("session.model.set");
    const notes = [];
    if (m.queued) notes.push({ text: `Chosen while a response is running: ${words(m.queued)} takes effect from your next message. The response now running keeps ${words(m)}.` });
    else if (this.modelChanged) notes.push({ text: `Takes effect from your next message: ${words(m)}.` });
    if (m.notice) notes.push({ kind: "error", text: `The model chosen while the response ran could not be applied: ${m.notice}. The conversation keeps ${words(m)}.` });
    if (m.unavailable) notes.push({ kind: "error", text: `This conversation's model is not available (${m.unavailable}). Nothing is sent until you choose one.` });
    if (!canChoose && this.desk.host) notes.push({ text: `This computer only answers on ${this.desk.host}, so it cannot choose the model of ${this.desk.host}'s tasks.`, fix: `${this.desk.host}'s Settings say how to change that`, href: this.desk.at("settings") });
    else if (!canChoose) notes.push({ text: "The model is chosen on the computer nodwyn runs on." });
    else if (running) notes.push({ text: "Stop the run to change the model." });
    // The judge the task asks (ADR 47) is chosen beside its model, on this
    // computer, between turns: the daemon refuses a change while a response
    // runs, so the select waits for it.
    const judge = this.info?.judge;
    const canJudge = this.conn.has("session.judge.set");
    picker.update({
      desk: this.desk,
      labels: this.info?.labels || [],
      selection,
      extra,
      unavailable: !!m.unavailable,
      disabled: !canChoose || this.changing || this.uploading || running,
      notes,
      onPick: (sel, reset) => this.chooseModel(sel, reset),
      ...(judge && !this.info?.labels?.length
        ? {
            judge: judge.server || "",
            judgeDisabled: !canJudge || this.judging || this.busy,
            judgeHint: !canJudge ? "This computer cannot choose this task's judge." : this.busy ? "The judge can be changed once this response is done." : "",
            onJudge: (name) => this.chooseJudge(name),
          }
        : {}),
    });
  },
  // chooseJudge makes name the task's judge, or none with "", from its next
  // question. Nothing is retried; the picker is drawn again from what the
  // daemon says.
  async chooseJudge(name) {
    const item = this.item,
      version = this.version;
    if (!item || this.judging) return;
    this.judging = true;
    this.controls();
    try {
      const state = await this.conn.call("session.judge.set", { id: item.id, judge: name });
      if (version === this.version && this.info) this.info.judge = state;
      toast(name ? `${name} judges this task from its next question.` : "This task has no judge now: its Scheme cannot ask one.");
    } catch (error) {
      toastError(`${error.message} Nothing was retried; the task keeps the judge it had.`);
    } finally {
      this.judging = false;
      if (version === this.version) {
        await this.loadInfo();
        this.controls();
      }
    }
  },
  // chooseModel moves the conversation to a model and effort for its next
  // message. The daemon refuses what the model does not take, and queues the
  // choice when a response is running; nothing is retried, and the picker is
  // drawn again from what the daemon says.
  async chooseModel(sel, reset) {
    const item = this.item,
      version = this.version;
    if (!item || this.changing) return;
    this.changing = true;
    this.controls();
    try {
      const params = { id: item.id };
      if (sel.name) params.name = sel.name;
      else Object.assign(params, { server: sel.server, model: sel.model });
      if (sel.effort) params.effort = sel.effort;
      const state = await this.conn.call("session.model.set", params);
      if (version === this.version && this.info) {
        this.info.model = state;
        this.modelChanged = !state.queued;
      }
      if (reset) toast("That model takes other efforts: its own default is chosen.");
    } catch (error) {
      toastError(`${error.message} Nothing was retried; the conversation keeps the model it had.`);
    } finally {
      this.changing = false;
      if (version === this.version) {
        await this.loadInfo();
        this.controls();
      }
    }
  },
  async setApproveAll(on) {
    const id = this.item?.id;
    if (!id || this.switching) return;
    const version = this.version;
    this.switching = true;
    this.approveAllPending = on;
    this.controls();
    try {
      await this.conn.call("session.approve_all", { id, on });
    } catch (error) {
      toastError(error.message);
    } finally {
      if (version !== this.version) return;
      // Keep the clicked state drawn until the latest authoritative details
      // arrive; a concurrent approval.change read cannot replace that result.
      await this.loadInfo();
      this.approveAllPending = null;
      this.switching = false;
      this.controls();
    }
  },
  // sendLater sends the reply to a task that is working: "queue" runs it when
  // the response ends, "correct" waits for the next model request,
  // "steer" stops the response and runs it next. The task
  // is busy already, so unlike send() it leaves acting and busy alone, and Stop
  // stays usable. The message is listed before the call, since a steer's
  // user.msg can arrive before the call returns; a failure unlists it and
  // keeps the draft.
  async sendLater(mode) {
    if ((mode === "queue" ? this.el.queue : this.el.send).disabled) return;
    const item = this.item,
      text = this.el.reply.value,
      version = this.version;
    this.queuing = true;
    this.held.push(text);
    this.drawHeld();
    this.controls();
    try {
      await this.conn.call("session.send", { id: item.id, text, mode });
      if (drafts.get(item.id) === text) drafts.delete(item.id);
      if (version === this.version && this.el.reply.value === text) {
        this.el.reply.value = "";
        fitReply(this.el.reply);
      }
    } catch (error) {
      if (version === this.version) this.releaseHeld(text);
      toastError(error.message);
    } finally {
      if (version === this.version) {
        this.queuing = false;
        this.controls();
      }
    }
  },
  // takeQueue shows the daemon's queue: the messages waiting behind the
  // running response, the next first, whichever client queued them (a
  // phone's as well as this page's). A snapshot and an event can arrive in
  // either order, so the highest revision wins.
  takeQueue(queue) {
    const revision = queue.revision || 0;
    if (revision < this.queueRevision) return;
    this.queueRevision = revision;
    this.held = [...(queue.messages || [])];
    this.drawHeld();
  },
  // releaseHeld drops one listed message: it has started, or was refused.
  releaseHeld(text) {
    const at = this.held.indexOf(text);
    if (at >= 0) this.held.splice(at, 1);
    this.drawHeld();
  },
  drawHeld() {
    if (!this.el) return;
    this.el.held.replaceChildren(...this.held.map((text) => h("div", { class: "queued-item" }, h("span", { class: "who" }, "Queued"), h("span", { class: "you-text" }, text))));
    this.el.held.hidden = !this.held.length;
  },
  async send() {
    if (this.el.send.disabled) return;
    if (this.busy) return this.sendLater("correct");
    const item = this.item,
      text = this.el.reply.value,
      version = this.version;
    if (!item.open) {
      // A saved task is resumed, and the message goes once it is open again:
      // the text stays in the box if resuming fails.
      drafts.set(item.id, text);
      if (!(await this.resume()) || this.item?.id !== item.id) return;
      return this.send();
    }
    this.acting = true;
    this.busy = true;
    this.controls();
    try {
      if (this.files.files.length) {
        // An image waits for its own confirm, answered on this page: the
        // upload holds the composer, not the request card.
        this.acting = false;
        this.uploading = true;
        this.controls();
        try {
          await this.files.upload(item.id, this.desk.host);
        } finally {
          this.uploading = false;
          this.acting = true;
        }
      }
      if (this.el.unattended.querySelector("input").checked) {
        await this.conn.call("session.run", { id: item.id, text });
        // The message went: the list is read beside it, and failing to read
        // it is not a failure to send.
        this.desk.reload();
      } else await this.conn.call("session.send", { id: item.id, text });
      if (drafts.get(item.id) === text) drafts.delete(item.id);
      if (version === this.version && this.el.reply.value === text) {
        this.el.reply.value = "";
        fitReply(this.el.reply);
      }
    } catch (error) {
      // A failed reply is not evidence of failed delivery: reload first.
      toastError(`${error.message} Nothing was retried; check the conversation before sending again.`);
      if (version === this.version && this.conn.live) this.open(item.id);
    } finally {
      this.acting = false;
      this.refreshAll();
    }
  },
};
