// The offer to be told when a task waits (ADR 52): made once, on the first
// thing that waits, since that is when a person learns that they would have
// wanted it. Notices were off until found under Settings › This browser.
import { h, toast, toastError } from "./dom.js";
import { canPush, turnOnPush, turnOffPush } from "./push.js";

// What a browser is told belongs to this computer's console, whichever
// host's task waits.
let own = null; // { conn, notifier }
export const offerNotices = (conn, notifier) => (own = { conn, notifier });

// turnNotices turns them on, or off, with the ones that come while nodwyn is
// closed where this browser can be sent them. One that cannot be set up now
// leaves the page's own, and is the error thrown.
export async function turnNotices(conn, notifier) {
  if (!(await notifier.toggle())) await turnOffPush(conn, notifier);
  else if (canPush(conn, notifier)) await turnOnPush(conn, notifier);
}

// noticeOffer is the offer beside what waits, or null: once either answer was
// given, in the app, whose notices are on, and where the browser shows none.
export function noticeOffer() {
  const notifier = own?.notifier;
  if (!notifier?.available || notifier.native || notifier.choice !== null || Notification.permission === "denied") return null;
  // The same offer may be on the page twice, with two tasks waiting.
  const gone = () => document.querySelectorAll(".notice-offer").forEach((el) => el.remove());
  return h(
    "div",
    { class: "notice-offer" },
    h("span", {}, "Going to be elsewhere? A notice can say that a task needs you, never what it asks."),
    h("button", { type: "button", class: "btn small", onclick: async (event) => {
      event.target.disabled = true;
      try {
        await turnNotices(own.conn, notifier);
        toast(notifier.enabled ? "You'll be told when a task needs you." : "The browser did not allow notices. Settings › This browser turns them on later.");
      } catch (error) {
        toastError(`Notices while nodwyn is closed could not be set up: ${error.message}`);
      }
      gone();
    } }, "Tell me when a task needs me"),
    h("button", { type: "button", class: "btn small ghost", onclick: () => {
      notifier.choose("off");
      gone();
    } }, "No thanks"),
  );
}
