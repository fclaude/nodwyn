// Notices while nodwyn is closed (ADR 52, amended 2026-12-21), on a paired
// device over a secure page (desk.localhost stands in for https): turning
// notifications on subscribes the browser and gives the daemon the
// subscription; a finished task is a separate choice; both hold across a
// reload, and turning them off ends both. The page says what it shows and
// whether it is in front. A task that asks while it is hidden has the daemon
// go to the browser's push service, which is a proxy of this check's that
// lets nothing out, and the page says nothing beside it. What arrives is
// shown by the worker in its own fixed words.
const assert = require("assert");
const crypto = require("crypto");
const fs = require("fs");
const net = require("net");
const { execFileSync } = require("child_process");
const { out, start, line, tempDir, runtimeDir, freePort, launch, watch, expectError, requests, shows, until, step, ready, check } = require("../lib");

check(async () => {
  const root = fs.realpathSync(tempDir("nodwyn-push-"));
  for (const d of ["config/nodwyn", "data", "work"]) fs.mkdirSync(`${root}/${d}`, { recursive: true, mode: 0o700 });
  fs.writeFileSync(`${root}/work/app.js`, 'function sessionRow(session) {\n  const row = node("button", "", "session");\n  row.append(node("span", session.first, "title"));\n  row.append(node("span", session.repo, "meta"));\n  return row;\n}\n');
  // The daemon reaches the outside through this proxy alone, which writes
  // down where it was asked to go and hangs up.
  const wanted = [];
  const proxy = net.createServer((socket) => {
    socket.on("error", () => {});
    socket.once("data", (d) => {
      wanted.push(d.toString().split("\r\n")[0]);
      socket.destroy();
    });
  });
  const proxyPort = await freePort();
  await new Promise((resolve) => proxy.listen(proxyPort, "127.0.0.1", resolve));
  const env = { ...process.env, XDG_CONFIG_HOME: `${root}/config`, XDG_DATA_HOME: `${root}/data`, XDG_RUNTIME_DIR: runtimeDir(), NODWYN_BOX: "off", HTTPS_PROXY: `http://127.0.0.1:${proxyPort}`, NO_PROXY: "" };
  delete env.https_proxy;
  delete env.no_proxy;
  const model = start(process.env.DEMO, ["-model-only", "-pace=0"]);
  const [modelURL] = await line(model, /MODEL (\S+)/);
  fs.writeFileSync(`${root}/config/nodwyn/config.toml`, `[control]\nurl = "${modelURL}"\nmodel = "demo"\n`);
  const daemon = start(process.env.NODWYN, ["daemon", "--no-keychain"], { env });
  await line(daemon, /(listening)/, "stderr");
  let port, ui;
  for (let attempt = 1; !ui; attempt++) {
    port = await freePort();
    const started = start(process.env.NODWYN, ["ui", "--no-open", "--listen", `127.0.0.1:${port}`, "--name", `desk.localhost:${port}`], { env });
    try {
      await line(started, /(Browser view)/, "stderr");
      ui = started;
    } catch (e) {
      if (attempt === 3 || !/address already in use/.test(started.stderrText)) throw e;
    }
  }
  const [, code] = /Invitation: (\S+)/.exec(execFileSync(process.env.NODWYN, ["devices", "invite", "--tasks-only"], { env }).toString());
  const toml = () => fs.readFileSync(`${root}/config/nodwyn/devices.toml`, "utf8");

  // A headless browser has no push service and refuses notifications: the
  // page gets both, the subscription kept in its storage as a browser keeps
  // one across a reload. Whether the page is hidden is the check's to say.
  const keys = crypto.createECDH("prime256v1");
  const subscription = { endpoint: "https://web.push.apple.com/check-only", keys: { p256dh: keys.generateKeys("base64url"), auth: crypto.randomBytes(16).toString("base64url") } };
  const browser = await launch();
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  await ctx.addInitScript((made) => {
    let permission = localStorage.getItem("check-permission") || "default";
    Object.defineProperty(Notification, "permission", { configurable: true, get: () => permission });
    Notification.requestPermission = async () => {
      localStorage.setItem("check-permission", "granted");
      return (permission = "granted");
    };
    window.hiddenForCheck = false;
    Object.defineProperty(Document.prototype, "hidden", { configurable: true, get: () => window.hiddenForCheck });
    Object.defineProperty(Document.prototype, "visibilityState", { configurable: true, get: () => (window.hiddenForCheck ? "hidden" : "visible") });
    window.shownForCheck = [];
    ServiceWorkerRegistration.prototype.showNotification = async (title) => void window.shownForCheck.push(title);
    // What the worker shows, as the page finds it: the check puts it there.
    window.workersForCheck = [];
    ServiceWorkerRegistration.prototype.getNotifications = async () =>
      window.workersForCheck.map((n) => ({ ...n, close: () => (window.workersForCheck = window.workersForCheck.filter((x) => x !== n)) }));
    const held = () => {
      const key = localStorage.getItem("check-subscription");
      return key && { options: { applicationServerKey: Uint8Array.from(atob(key), (c) => c.charCodeAt(0)).buffer }, toJSON: () => made, unsubscribe: async () => (localStorage.removeItem("check-subscription"), true) };
    };
    PushManager.prototype.getSubscription = async () => held() || null;
    PushManager.prototype.subscribe = async ({ userVisibleOnly, applicationServerKey }) => {
      if (!userVisibleOnly || applicationServerKey.length !== 65 || applicationServerKey[0] !== 4) throw new Error("not a VAPID key");
      if (permission !== "granted") throw new Error("not allowed");
      localStorage.setItem("check-subscription", btoa(String.fromCharCode(...applicationServerKey)));
      return held();
    };
  }, subscription);
  const page = watch(await ctx.newPage());
  const sent = requests(page);
  expectError(/^WebSocket connection to 'ws:\/\/desk\.localhost:\d+\/socket' failed: .*403$/);
  await page.goto(`http://desk.localhost:${port}/#invite=${code}`);
  await page.waitForSelector("#pair-invite");
  await page.fill("#pair-device", "phone");
  await page.click("text=/^Connect( without a passkey)?$/");
  await ready(page);

  // ---------- turned on ----------
  const settings = async () => {
    await page.evaluate(() => (location.hash = "#/settings/browser"));
    await page.waitForSelector("#section-browser");
  };
  await settings();
  assert.strictEqual(sent.of("push.key").length + sent.of("push.subscribe").length, 0, "a browser nobody asked was subscribed");
  assert.ok(!(await page.innerText("#section-browser")).includes("While nodwyn is closed"), "the choices of notices are offered while they are off");
  await page.click("#notify-toggle");
  await until("the subscription in devices.toml", () => toml().includes(subscription.endpoint));
  assert.deepStrictEqual(sent.of("push.subscribe"), [{ endpoint: subscription.endpoint, p256dh: subscription.keys.p256dh, auth: subscription.keys.auth, finished: false }]);
  const pressed = (id) => page.getAttribute(id, "aria-pressed");
  await until("the choices shown", async () => (await pressed("#push-finished-off")) === "true");
  await shows(page, "#section-browser", "While nodwyn is closed", "When a task needs you", "never what");
  step("turning notifications on subscribes the browser, for questions alone");

  await page.click("#push-finished-on");
  await until("finished tasks chosen", () => /finished = true/.test(toml()));
  assert.strictEqual(sent.of("push.subscribe").at(-1).finished, true);
  await until("the choice shown", async () => (await pressed("#push-finished-on")) === "true");
  assert.strictEqual(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "Settings overflows a phone");
  await page.locator("#push-finished-on").scrollIntoViewIfNeeded();
  await page.screenshot({ path: `${out}/push-settings.png` });
  const before = sent.of("push.subscribe").length;
  await page.reload();
  await ready(page);
  await settings();
  await until("the subscription given again", () => sent.of("push.subscribe").length > before);
  assert.strictEqual(sent.of("push.subscribe").at(-1).finished, true, "the choice did not survive a reload");
  await until("the choice after a reload", async () => (await pressed("#push-finished-on")) === "true");
  step("finished tasks chosen too, and both kept across a reload");

  // ---------- what the worker shows ----------
  const [worker] = ctx.serviceWorkers();
  const shown = await worker.evaluate(async () => {
    const got = [];
    self.registration.showNotification = async (title, options) => void got.push({ title, ...options });
    const push = (data) => self.dispatchEvent(new PushEvent("push", { data }));
    push(JSON.stringify({ kind: "answer", id: "t1", title: "Rotate the key", body: "secret" }));
    push(JSON.stringify({ kind: "finished", id: "t1" }));
    push(JSON.stringify({ kind: "keys" }));
    push("not JSON");
    push(JSON.stringify({ kind: "constructor", id: 7 }));
    return got;
  });
  const answer = { title: "nodwyn needs your answer", body: "Open nodwyn to review what it asks.", renotify: true };
  assert.deepStrictEqual(shown, [
    { ...answer, tag: "nodwyn-t1", data: { id: "t1" } },
    { title: "A nodwyn task has finished", body: "Open nodwyn to see how it ended.", tag: "nodwyn-t1", renotify: true, data: { id: "t1" } },
    { title: "nodwyn can't run a scheduled task", body: "Unlock your keys in nodwyn: the model needs one, and scheduled runs wait until you do.", tag: "nodwyn-keys", renotify: true, data: { id: "" } },
    { ...answer, tag: "nodwyn-answer", data: { id: "" } },
    { ...answer, tag: "nodwyn-answer", data: { id: "" } },
  ]);
  step("the worker shows what is pushed in its own fixed words");

  // ---------- a task asks while the page is hidden ----------
  const hide = (hidden) =>
    page.evaluate((h) => {
      window.hiddenForCheck = h;
      document.dispatchEvent(new Event("visibilitychange"));
    }, hidden);
  await page.evaluate(() => (location.hash = "#/"));
  await page.waitForSelector("#task");
  assert.deepStrictEqual(sent.of("session.showing").at(-1), { id: "", visible: true });
  await page.click("text=Add a folder");
  await page.fill("#add-path", `${root}/work`);
  await page.click("button:has-text('Use this folder')");
  await page.waitForSelector("#work-in button[aria-pressed=true]:has-text('work')");
  await hide(true);
  await until("the daemon told the page is hidden", () => sent.settled("session.showing") && sent.of("session.showing").at(-1).visible === false);
  assert.deepStrictEqual(wanted, [], "the daemon went out before anything happened");
  await page.fill("#task", "The session list shows each session's first message. Make them easy to tell apart.");
  await page.click("button[aria-label='Start the task']");
  await page.waitForSelector(".ask-card .btn.accent", { timeout: 20000 });
  await until("the daemon at the push service", () => wanted.length > 0);
  assert.ok(wanted.every((w) => w === "CONNECT web.push.apple.com:443 HTTP/1.1"), `the daemon went to ${wanted}`);
  assert.deepStrictEqual(await page.evaluate(() => window.shownForCheck), [], "the page gave a notice of its own beside the pushed one");
  const id = await page.evaluate(() => decodeURIComponent(location.hash.split("#/task/")[1]));
  await page.evaluate((id) => (window.workersForCheck = [{ data: { id } }, { data: { id: "answered-elsewhere" } }, { data: { id: "" } }]), id);
  await hide(false);
  await until("the notices of what no longer waits taken back", () => page.evaluate((id) => window.workersForCheck.length === 1 && window.workersForCheck[0].data.id === id, id), () => page.evaluate(() => window.workersForCheck));
  await until("the daemon told the task is shown", () => {
    const last = sent.of("session.showing").at(-1);
    return last.visible && last.id === id;
  });
  step("a task that asks while the page is hidden goes to the push service, and the page is told of as it changes");

  // ---------- turned off ----------
  await settings();
  await page.click("#notify-toggle");
  await until("the subscription gone from devices.toml", () => !toml().includes("web.push.apple.com"));
  assert.deepStrictEqual(sent.of("push.unsubscribe"), [{}]);
  await until("the browser's subscription ended", () => page.evaluate(() => localStorage.getItem("check-subscription") === null));
  await until("the switch off", async () => (await page.textContent("#notify-toggle")) === "Turn on");
  step("turning notifications off ends the subscription in nodwyn and in the browser");

  // A browser that had notices on before there was push is asked first.
  await page.evaluate(() => {
    localStorage.setItem("nodwyn-notify", "on");
    localStorage.removeItem("nodwyn-push");
  });
  const asked = sent.of("push.subscribe").length;
  await page.reload();
  await ready(page);
  await settings();
  await page.waitForSelector("#push-on");
  await shows(page, "#section-browser", "told only while nodwyn is open");
  assert.strictEqual(sent.of("push.subscribe").length, asked, "a browser that never chose push was subscribed");
  await page.click("#push-on");
  await until("subscribed once chosen", () => toml().includes(subscription.endpoint));
  step("a browser with the older notices is subscribed only once it is asked to be");
  proxy.close();
});
