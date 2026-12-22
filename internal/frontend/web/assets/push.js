// Notices while no page is open (ADR 52, amended 2026-12-21): the browser's
// push service wakes the service worker (sw.js), which shows them. The daemon
// sends them to the subscription this browser made and gave it. Only a paired
// device has one, for the tasks of the computer it is paired with; the bridge
// offers the methods to no other page.

// What the person chose here: "on" once they turned notices on where push
// works, "off" once they turned them off, and whether finished tasks are told
// too. A browser that had notices on before there was push has chosen neither
// and is asked, since a push service is then told that something happened.
const pushKey = "nodwyn-push";
const finishedKey = "nodwyn-push-finished";
const stored = (key) => {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
};
const store = (key, value) => {
  try {
    localStorage.setItem(key, value);
  } catch {
    /* a browser that refuses storage keeps no choice, and no subscription either */
  }
};

// canPush says whether this browser and this daemon can do it. A daemon that
// is not told what windows show (session.showing) sends nothing.
export const canPush = (conn, notifier) => conn.has("push.subscribe") && conn.has("session.showing") && !!notifier.worker?.pushManager;

export const wantsFinished = () => stored(finishedKey) === "on";

const bytes = (base64url) => Uint8Array.from(atob(base64url.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
const same = (a, b) => !!a && a.byteLength === b.length && new Uint8Array(a).every((x, i) => x === b[i]);

// subscribe makes the subscription, or finds the one this browser has, and
// gives it to the daemon with the choice about finished tasks.
async function subscribe(conn, notifier) {
  const key = bytes((await conn.call("push.key")).key);
  const manager = notifier.worker.pushManager;
  let sub = await manager.getSubscription();
  // One made for another key (nodwyn's was made anew) is sent nothing.
  if (sub && !same(sub.options?.applicationServerKey, key)) {
    await sub.unsubscribe();
    sub = null;
  }
  sub ??= await manager.subscribe({ userVisibleOnly: true, applicationServerKey: key });
  const { endpoint, keys } = sub.toJSON();
  await conn.call("push.subscribe", { endpoint, p256dh: keys.p256dh, auth: keys.auth, finished: wantsFinished() });
  notifier.pushed = true;
  notifier.pushFailed = "";
}

// keepPush gives the daemon this browser's subscription again at each
// connection: the browser may have replaced it, and the daemon forgets it
// when its push service does or when the device signs in anew. A failure is
// said in Settings, where it can be tried again; the page gives its own
// notices meanwhile. It resolves to whether there was one to give.
export async function keepPush(conn, notifier) {
  notifier.pushed = false;
  if (stored(pushKey) !== "on" || !conn.live || !notifier.enabled || !canPush(conn, notifier)) return false;
  try {
    await subscribe(conn, notifier);
  } catch (error) {
    notifier.pushFailed = error.message;
  }
  return true;
}

// turnOnPush is the person's choice, made where notices are allowed.
export async function turnOnPush(conn, notifier) {
  await subscribe(conn, notifier);
  store(pushKey, "on");
}

export async function turnOffPush(conn, notifier) {
  store(pushKey, "off");
  notifier.pushed = false;
  notifier.pushFailed = "";
  if (!canPush(conn, notifier)) return;
  // The daemon first: it then sends nothing, whatever the browser does.
  await conn.call("push.unsubscribe");
  await (await notifier.worker.pushManager.getSubscription())?.unsubscribe();
}

export async function tellFinished(conn, notifier, on) {
  const before = wantsFinished();
  store(finishedKey, on ? "on" : "off");
  try {
    await subscribe(conn, notifier);
  } catch (error) {
    store(finishedKey, before ? "on" : "off");
    throw error;
  }
}
