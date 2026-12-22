// The console's service worker (ADR 52). It makes the console installable as
// an app and shows its notices, which a phone shows no other way: those of an
// open page, and those the daemon pushes while none is. It handles no fetch:
// nothing the console shows is cached, and every request reaches the bridge
// and its checks as before.

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()));

// openTask shows a task, on this computer or on the linked host named host
// (ADR 54): in a console already open, which is asked to open it and then
// brought forward (a worker may focus a window only for a click on its
// notice), or in a new window at its address.
async function openTask(id, host) {
  const task = typeof id === "string" && id !== "" ? id : "";
  const on = typeof host === "string" ? host : "";
  const [open] = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
  if (open) {
    if (task) open.postMessage({ open: task, host: on });
    await open.focus();
    return;
  }
  const where = on ? `host/${encodeURIComponent(on)}/` : "";
  await self.clients.openWindow(task ? `/#/${where}task/${encodeURIComponent(task)}` : "/");
}

// The words of each kind of notice (rpc.PushNotice). They are fixed and kept
// here: a lock screen shows them, so nothing a push message carries is shown.
const words = new Map([
  ["answer", ["nodwyn needs your answer", "Open nodwyn to review what it asks."]],
  ["finished", ["A nodwyn task has finished", "Open nodwyn to see how it ended."]],
  ["keys", ["nodwyn can't run a scheduled task", "Unlock your keys in nodwyn: the model needs one, and scheduled runs wait until you do."]],
]);

// A push arrives with no page open. A browser takes the subscription away
// from a worker that shows nothing for one, so a message that cannot be read
// is shown as the likeliest kind. A task has one notice: a later one takes
// the place of the last, and says so again.
self.addEventListener("push", (event) => {
  let message = null;
  try {
    message = event.data?.json();
  } catch {
    /* not ours to read: shown without a task */
  }
  const kind = words.has(message?.kind) ? message.kind : "answer";
  const id = typeof message?.id === "string" ? message.id : "";
  const [title, body] = words.get(kind);
  event.waitUntil(self.registration.showNotification(title, { body, tag: `nodwyn-${id || kind}`, renotify: true, data: { id } }));
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  event.waitUntil(openTask(event.notification.data?.id, event.notification.data?.host));
});
