// Several hosts in one window (ADR 54): a laptop's console links to an
// always-on host, workshop, with an invitation made there, and then shows both
// hosts' tasks. Runs on starts a task on workshop, in a folder of workshop's and on
// workshop's model, with a file sent there; Needs you holds what both hosts ask,
// and Allow once answers workshop's task over workshop's socket, which workshop
// records as the laptop's answer. A notice of workshop's task names its host,
// and opening it opens that task on workshop. workshop revoking the laptop says so
// in the sidebar and on Computers, and Unlink forgets the link.
const assert = require("assert");
const fs = require("fs");
const { execFileSync } = require("child_process");
const { out, start, line, tempDir, runtimeDir, freePort, launch, watch, requests, expectError, shows, until, step, ready, check } = require("../lib");

check(async () => {
  // Two worlds, each with its own config, data, folder and scripted model.
  const world = async (name) => {
    const root = fs.realpathSync(tempDir(`nodwyn-${name}-`));
    for (const d of ["config/nodwyn", "data", "work"]) fs.mkdirSync(`${root}/${d}`, { recursive: true, mode: 0o700 });
    // The check reads a command's question, which a command in the work box
    // (ADR 65) never asks: its daemons run with the box off, as the demo does.
    const env = { ...process.env, XDG_CONFIG_HOME: `${root}/config`, XDG_DATA_HOME: `${root}/data`, XDG_RUNTIME_DIR: runtimeDir(), NODWYN_BOX: "off" };
    const model = start(process.env.DEMO, ["-model-only", "-pace=0"]);
    const [modelURL] = await line(model, /MODEL (\S+)/);
    fs.writeFileSync(`${root}/config/nodwyn/config.toml`, `[control]\nurl = "${modelURL}"\nmodel = "demo"\n`);
    return { root, env, modelHost: new URL(modelURL).host };
  };
  const workshop = await world("workshop");
  // A second model on workshop's server, for a link to choose as its default.
  const remoteConfigFile = `${workshop.root}/config/nodwyn/config.toml`;
  fs.appendFileSync(remoteConfigFile, `\n[models.second]\nurl = "${/url = "([^"]+)"/.exec(fs.readFileSync(remoteConfigFile, "utf8"))[1]}"\nmodel = "second"\n`);
  // And a provider, as a link may put models only on one already there.
  fs.appendFileSync(remoteConfigFile, `\n[servers.shelf]\nprovider = "openai"\nurl = "${/url = "([^"]+)"/.exec(fs.readFileSync(remoteConfigFile, "utf8"))[1]}"\n`);
  const laptop = await world("laptop");

  // workshop: a daemon and a console other machines reach, at its address and
  // at a localhost name, where a browser makes passkeys.
  const remoteDaemon = start(process.env.NODWYN, ["daemon", "--no-keychain"], { env: workshop.env });
  await line(remoteDaemon, /(listening)/, "stderr");
  let port, remoteUI;
  const remoteConsole = (...more) => start(process.env.NODWYN, ["ui", "--listen", `127.0.0.1:${port}`, "--name", `localhost:${port}`, "--no-open", ...more], { env: workshop.env });
  for (let attempt = 1; !remoteUI; attempt++) {
    port = await freePort();
    const started = remoteConsole();
    try {
      await line(started, /(Browser view)/, "stderr");
      remoteUI = started;
    } catch (e) {
      if (attempt === 3 || !/address already in use/.test(started.stderrText)) throw e;
    }
  }
  const remoteAddress = `http://127.0.0.1:${port}`;

  // The laptop: a keychain that opens by itself, a daemon, and this
  // computer's console.
  execFileSync(process.env.NODWYN, ["keychain", "init", "--no-passphrase"], { env: laptop.env });
  const laptopDaemon = start(process.env.NODWYN, ["daemon"], { env: laptop.env });
  await line(laptopDaemon, /(listening)/, "stderr");
  const laptopUI = start(process.env.NODWYN, ["ui", "--no-open"], { env: laptop.env });
  const [url] = await line(laptopUI, /Browser view: (\S+)/, "stderr");
  const [code] = await line(laptopUI, /Pairing code[^:]*: (\S+)/, "stderr");

  const browser = await launch();
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
  // As in the install check: a headless browser shows no notice, so the
  // page gets a permission granted and the switch on, the worker's notices
  // are kept where the check reads them, and the check says whether the
  // page is hidden.
  await context.addInitScript(() => {
    Object.defineProperty(Notification, "permission", { configurable: true, get: () => "granted" });
    localStorage.setItem("nodwyn-notify", "on");
    window.hiddenForCheck = false;
    Object.defineProperty(Document.prototype, "hidden", { configurable: true, get: () => window.hiddenForCheck });
    window.shownForCheck = [];
    ServiceWorkerRegistration.prototype.showNotification = async (title, options) => void window.shownForCheck.push({ title, ...options, closed: false });
    ServiceWorkerRegistration.prototype.getNotifications = async ({ tag } = {}) =>
      window.shownForCheck.filter((n) => !n.closed && (!tag || n.tag === tag)).map((n) => ({ close: () => (n.closed = true) }));
  });
  const page = watch(await context.newPage(), "laptop");
  // What each socket sent: this computer's, and workshop's through it.
  const sent = { local: [], workshop: [] };
  page.on("websocket", (socket) => {
    const to = new URL(socket.url()).searchParams.get("host") === "workshop" ? sent.workshop : socket.url().endsWith("/socket") ? sent.local : null;
    socket.on("framesent", ({ payload }) => {
      try {
        const frame = JSON.parse(payload);
        if (frame.method && to) to.push({ method: frame.method, params: frame.params });
      } catch {
        /* not JSON-RPC */
      }
    });
  });
  const answers = requests(page);
  const of = (list, method) => list.filter((r) => r.method === method).map((r) => r.params);
  const uploads = [];
  page.on("request", (request) => {
    if (new URL(request.url()).pathname === "/attach") uploads.push(new URL(request.url()).search);
  });
  // The page asks before it is paired.
  expectError(/^WebSocket connection to 'ws:\/\/127\.0\.0\.1:\d+\/socket' failed: .*403$/);
  await page.goto(url);
  await page.fill("#pair-code", code);
  await page.click("button[type=submit]");
  await ready(page);
  // With no link the sidebar is as it was: no host headings.
  assert.strictEqual(await page.locator(".nav-host").count(), 0, "a window with no link shows host headings");
  assert.strictEqual(await page.locator("#runs-on").count(), 0, "a window with no link offers Runs on");
  step("the laptop's console, with no link");

  // Add a computer, with an invitation from workshop's terminal.
  await page.click(".nav-link[href='#/hosts']:has-text('Computers')");
  await page.waitForSelector("#hosts .host-card");
  await page.click("#add-host");
  assert.strictEqual(await page.locator("#host-as").isVisible(), false, "names should be optional");
  const autoInvite = /Invitation: (\S+)/.exec(execFileSync(process.env.NODWYN, ["devices", "invite"], { env: workshop.env }).toString())[1];
  await page.fill("#host-address", remoteAddress);
  await page.fill("#host-invite", autoInvite);
  await page.click("#add-host-form button[type=submit]");
  await page.waitForSelector("#hosts .host-card[data-host='host'] .host-state:has-text('ready')", { timeout: 20000 });
  await shows(page, "#hosts .host-card[data-host='host']", "Owner access");
  const automatic = of(sent.local, "host.link")[0];
  assert.strictEqual(automatic.name, "host");
  assert.match(automatic.as, /^[a-z0-9][a-z0-9._-]*-[0-9a-f]{8}$/);
  assert.match(fs.readFileSync(`${workshop.root}/config/nodwyn/devices.toml`, "utf8"), new RegExp(`name = "${automatic.as}"`));
  await page.click("#add-host");
  const secondInvite = /Invitation: (\S+)/.exec(execFileSync(process.env.NODWYN, ["devices", "invite"], { env: workshop.env }).toString())[1];
  await page.fill("#host-address", remoteAddress);
  await page.fill("#host-invite", secondInvite);
  await page.click("#add-host-form button[type=submit]");
  await page.waitForSelector("#hosts .host-card[data-host='host-2'] .host-state:has-text('ready')", { timeout: 20000 });
  const secondAutomatic = of(sent.local, "host.link")[1];
  assert.notStrictEqual(secondAutomatic.as, automatic.as, "automatic device names collide");
  for (const linked of ["host", "host-2"]) {
    await page.click(`#unlink-${linked}`);
    await page.click(`#unlink-${linked}-confirm`);
    await until(`${linked} unlinked`, async () => (await page.locator(`#hosts .host-card[data-host='${linked}']`).count()) === 0);
  }
  const beforeManual = of(sent.local, "host.link").length;
  await page.click("#add-host");
  await page.click("#add-host-form summary");
  const invite = /Invitation: (\S+)/.exec(execFileSync(process.env.NODWYN, ["devices", "invite", "--tasks-only"], { env: workshop.env }).toString())[1];
  await page.fill("#host-address", remoteAddress);
  await page.fill("#host-as", "laptop");
  await page.fill("#host-name", "workshop");
  await page.fill("#host-invite", invite);
  await page.fill("#host-as", "my@desktop");
  await page.click("#add-host-form button[type=submit]");
  await shows(page, "#add-host-form [role=alert]", "Name this computer", "my-desktop");
  assert.strictEqual(of(sent.local, "host.link").length, beforeManual, "an invalid device name was sent");
  await page.fill("#host-as", "laptop");
  await page.fill("#host-name", "bad@host");
  await page.click("#add-host-form button[type=submit]");
  await shows(page, "#add-host-form [role=alert]", "Name the other computer");
  assert.strictEqual(of(sent.local, "host.link").length, beforeManual, "an invalid host name was sent");
  await page.fill("#host-name", "workshop");
  await page.screenshot({ path: `${out}/add-host.png` });
  await page.click("#add-host-form button[type=submit]");
  await page.waitForSelector("#hosts .host-card[data-host='workshop'] .host-state:has-text('ready')", { timeout: 20000 });
  assert.deepStrictEqual(of(sent.local, "host.link").slice(beforeManual), [{ name: "workshop", address: remoteAddress, as: "laptop", invite }], "Link sent");
  await shows(page, "#hosts .host-card[data-host='workshop']", "workshop", remoteAddress, "Linked as laptop", "Tasks only");
  const remoteDevices = fs.readFileSync(`${workshop.root}/config/nodwyn/devices.toml`, "utf8");
  assert.match(remoteDevices, /name = "laptop"[^[]*host = true/, "workshop's devices.toml has the laptop as another nodwyn");
  const hostsFile = () => (fs.existsSync(`${laptop.root}/config/nodwyn/hosts.toml`) ? fs.readFileSync(`${laptop.root}/config/nodwyn/hosts.toml`, "utf8") : "");
  assert.match(hostsFile(), /name = "workshop"/, "hosts.toml names workshop");
  assert.doesNotMatch(hostsFile(), /nodwyn_device/, "hosts.toml holds the token");
  assert.match(fs.readFileSync(`${laptop.root}/config/nodwyn/bindings.toml`, "utf8"), /class = "nodwyn-host-workshop"/, "the token is not bound to workshop");
  await page.screenshot({ path: `${out}/hosts.png` });
  step("workshop is linked, as a device that answers, with its token in the laptop's keychain");

  // The sidebar groups tasks by host.
  await page.waitForSelector(".nav-host[data-host=''] .host-head:has-text('This computer')");
  await page.waitForSelector(".nav-host[data-host='workshop'] .host-head:has-text('ready')");

  // Runs on workshop: workshop's model and workshop's folder, a file sent there, and
  // the task opened over workshop's socket.
  await page.click("a.new-task");
  await page.waitForSelector("#runs-on");
  await page.selectOption("#runs-on", "workshop");
  assert.strictEqual(await page.isVisible("#daemon-identity"), false, "Home has the bar of a linked host's pages");
  await shows(page, "#runs-on", `${require("os").userInfo().username}@${require("os").hostname()}`);
  // Runs on is a native select drawn like the model picker: no native arrow, a CSS chevron.
  const look = await page.$eval("#runs-on", (el) => ({
    tag: el.tagName,
    appearance: getComputedStyle(el).appearance,
    chevron: getComputedStyle(el.parentElement, "::after").content,
    value: el.value,
  }));
  assert.deepStrictEqual(look, { tag: "SELECT", appearance: "none", chevron: '""', value: "workshop" }, "Runs on looks like the model picker");
  assert.strictEqual(await page.evaluate(() => localStorage.getItem("nodwyn-runs-on")), null, "Runs on was kept in this browser alone, not by the daemon");
  const newTaskFile = `${laptop.root}/config/nodwyn/new-task.toml`;
  await until("the daemon to keep Runs on", () => fs.existsSync(newTaskFile) && /runs_on = "workshop"/.test(fs.readFileSync(newTaskFile, "utf8")));
  await page.waitForSelector(".work-in-host:has-text('Folders on workshop')");
  await shows(page, ".ask-setup .where", workshop.modelHost);
  // A device that answers on workshop chooses no model there, as a paired phone does not.
  assert.strictEqual(await page.locator("#new-task-model-model").count(), 0, "the laptop is offered workshop's model picker");
  // It says why, and the link opens workshop's Settings, which say how to change it.
  await page.click("#host-model-why");
  await page.waitForFunction(() => location.hash === "#/host/workshop/settings");
  await page.waitForSelector("#host-settings-refused");
  await shows(page, "#host-settings-refused", "Authorise owner access to choose models and change settings");
  await page.click("a.new-task");
  await page.waitForSelector(".work-in-host:has-text('Folders on workshop')");
  await page.click("text=Add a folder");
  await page.fill("#add-path", `${workshop.root}/work`);
  await page.click("button:has-text('Use this folder')");
  await page.waitForSelector("#work-in button[aria-pressed=true]:has-text('work')");
  assert.strictEqual(of(sent.workshop, "workspace.save").length, 0, "the laptop saved a workspace on workshop");
  fs.writeFileSync(`${out}/notes.md`, "# Notes\nfor workshop\n");
  await page.setInputFiles(".ask-bar input[type=file]", `${out}/notes.md`);
  await page.fill("#task", "Hold the line on workshop");
  await page.evaluate(() => (window.hiddenForCheck = true));
  await page.keyboard.press("Enter");
  await page.waitForFunction(() => /^#\/host\/workshop\/task\//.test(location.hash), null, { timeout: 20000 });
  await shows(page, "#daemon-identity", `Runs on ${require("os").userInfo().username}@${require("os").hostname()} (workshop)`);
  const remoteTask = decodeURIComponent((await page.evaluate(() => location.hash)).replace(/^#\/host\/workshop\/task\//, ""));
  assert.deepStrictEqual(of(sent.workshop, "session.open"), [{ repo: `${workshop.root}/work` }], "the task opened on workshop, in its folder");
  assert.strictEqual(of(sent.local, "session.open").length, 0, "the task opened on the laptop");
  assert.ok(uploads.some((q) => /[?&]host=workshop(&|$)/.test(q)), `the file went to workshop: ${uploads}`);
  await until("the file in workshop's folder", () => {
    const dir = `${workshop.root}/work/.nodwyn/attachments`;
    return fs.existsSync(dir) && fs.readdirSync(dir).some((d) => fs.existsSync(`${dir}/${d}/notes.md`));
  });
  await page.waitForSelector(".task-meta .host-chip:has-text('workshop')");
  // Its model cannot be changed from here either, and the picker says why.
  await page.waitForSelector("#task-model .mp-note:has-text('This computer only answers on workshop, so it cannot choose the model')");
  assert.strictEqual(await page.getAttribute("#task-model .mp-note a:has-text(\"workshop's Settings\")", "href"), "#/host/workshop/settings", "the task's note does not link workshop's Settings");
  await page.waitForSelector(".ask-card .btn.accent", { timeout: 20000 });
  await page.screenshot({ path: `${out}/workshop-task.png` });
  step("a task started on workshop, in workshop's folder and on its model, with a file sent there, asks on its page");
  const [notice] = await until("a notice of workshop's task", () => page.evaluate(() => window.shownForCheck.length && window.shownForCheck));
  assert.deepStrictEqual(
    { title: notice.title, tag: notice.tag, data: notice.data },
    { title: "nodwyn needs your answer", tag: `nodwyn-workshop-${remoteTask}`, data: { id: remoteTask, host: "workshop" } },
  );
  await page.evaluate(() => (window.hiddenForCheck = false));
  step("workshop's task asking while the page is hidden shows the fixed notice, naming its host as data");

  // And one here, on this computer. The next task starts on workshop, the host
  // chosen last.
  await page.click("a.new-task");
  await page.waitForSelector("#runs-on");
  assert.strictEqual(await page.inputValue("#runs-on"), "workshop", "the next task does not start on the host chosen last");
  await page.selectOption("#runs-on", "");
  await page.waitForSelector(".work-in-host:has-text('Folders on this computer')");
  await page.click("text=Add a folder");
  await page.fill("#add-path", `${laptop.root}/work`);
  await page.fill("#add-name", "work");
  await page.click("button:has-text('Add this folder')");
  await page.waitForSelector("#work-in button[aria-pressed=true]:has-text('work')");
  await page.fill("#task", "Hold the line here");
  await page.keyboard.press("Enter");
  await page.waitForFunction(() => /^#\/task\//.test(location.hash), null, { timeout: 20000 });
  assert.deepStrictEqual(of(sent.local, "session.open"), [{ repo: `${laptop.root}/work` }], "the task opened on the laptop");
  await page.waitForSelector(".ask-card .btn.accent", { timeout: 20000 });
  step("a task started on this computer asks too");

  // Needs you is every host's; Allow once answers workshop's over workshop's socket.
  await page.click("a.new-task");
  await until("both hosts' questions on Home", async () => (await page.locator(".home-needs article.card").count()) === 2, () => page.innerText(".home-needs"));
  await shows(page, ".home-needs", "workshop", "This computer", "Hold the line on workshop", "Hold the line here");
  await shows(page, ".nav-group:has(.eyebrow:has-text('Needs you'))", "workshop", "This computer");
  await page.screenshot({ path: `${out}/home.png` });
  const answeredBefore = of(sent.local, "session.answer").length;
  await page.click(".home-needs article.card:has(.host-chip:has-text('workshop')) button:has-text('Allow once')");
  await until("workshop's answer sent", () => of(sent.workshop, "session.answer").length === 1);
  assert.strictEqual(of(sent.local, "session.answer").length, answeredBefore, "workshop's answer went to the laptop");
  const remoteLogs = () => fs.readdirSync(`${workshop.root}/data/nodwyn/sessions`).filter((f) => f.endsWith(".jsonl")).map((f) => fs.readFileSync(`${workshop.root}/data/nodwyn/sessions/${f}`, "utf8")).join("");
  await until("workshop records the laptop's answer", () => /"actor":"unix:uid=\d+,gid=\d+,pid=\d+ via web:laptop"/.test(remoteLogs()));
  await until("workshop's question gone from Home", async () => (await page.locator(".home-needs article.card").count()) === 1);
  await until("workshop's notice closed once answered", () => page.evaluate(() => window.shownForCheck[0].closed));
  step("Needs you holds both hosts' questions, and workshop's answer goes to workshop, recorded as the laptop's");

  // The worker opening workshop's task brings the console to it, on workshop.
  const [worker] = context.serviceWorkers();
  await worker.evaluate((task) => openTask(task, "workshop").catch(() => {}), remoteTask);
  await until("the console on workshop's task", () => page.evaluate((task) => location.hash === `#/host/workshop/task/${task}`, remoteTask));
  await page.waitForSelector(".task-meta .host-chip:has-text('workshop')");
  assert.strictEqual(context.pages().length, 1, "the worker opened a second window beside the console");
  await page.click("a.new-task");
  step("opening the notice opens workshop's task");

  // Home drawn before workshop's details arrive, with the message box
  // focused, is drawn again when they come, the message kept: kept as it
  // was, it showed none of workshop's folders until the person chose
  // another host and back.
  await page.selectOption("#runs-on", "workshop");
  await page.waitForSelector(".work-in-host:has-text('Folders on workshop')");
  // It is a page of its own, closed after the step. A routed page's socket
  // still says it is open for a moment after the server has closed the real
  // one behind it, so a request sent then makes Chromium log "WebSocket is
  // already in CLOSING or CLOSED state.", which a page's own socket never
  // does; the steps below close workshop's (GitHub's run 45214577737).
  const slow = watch(await context.newPage(), "laptop, workshop slow");
  let holding = true;
  await slow.routeWebSocket(/[?&]host=workshop/, (ws) => {
    const server = ws.connectToServer();
    server.onMessage((message) => setTimeout(() => ws.send(message), holding ? 1500 : 0));
  });
  await slow.goto(page.url());
  await slow.waitForFunction(() => document.activeElement?.id === "task");
  await slow.keyboard.type("half a thought");
  await slow.waitForSelector(".nav-host[data-host='workshop'] .host-head:has-text('ready')", { timeout: 20000 });
  holding = false;
  await slow.waitForSelector("#work-in button.chip:has-text('work')");
  await shows(slow, ".ask-setup .where", workshop.modelHost);
  assert.deepStrictEqual(await slow.evaluate(() => [document.activeElement?.id, document.querySelector("#task").value]), ["task", "half a thought"], "the message box lost the focus or the message when workshop answered");
  await slow.close();
  await page.waitForSelector("#work-in button.chip:has-text('work')");
  await shows(page, ".ask-setup .where", workshop.modelHost);
  // Runs on and the model are one strip, in the same place and of the same
  // height whichever host is chosen, and Send ends the row under it.
  const strip = () =>
    page.evaluate(() => {
      const box = (el) => el.getBoundingClientRect();
      const s = box(document.querySelector(".ask-setup"));
      const runs = box(document.querySelector(".ask-setup .runs-on"));
      const model = box(document.querySelector(".ask-setup .mp-controls"));
      const send = box(document.querySelector(".ask-bar .send-round"));
      const attach = box(document.querySelector(".ask-bar .btn"));
      return { top: s.top, left: s.left, width: s.width, runs: runs.height, model: model.height, oneRow: Math.abs(runs.top - model.top) < 1, sendBelow: send.top >= s.bottom, sendBesideAttach: Math.abs(send.top + send.height / 2 - (attach.top + attach.height / 2)) < 2 };
    });
  const there = await strip();
  await page.screenshot({ path: `${out}/home-workshop.png` });
  step("Home drawn before workshop answers shows workshop's folders and model once it does, the message kept");
  await page.selectOption("#runs-on", "");
  await page.waitForSelector(".work-in-host:has-text('Folders on this computer')");
  await page.waitForSelector("#new-task-model .mp-controls");
  const here = await strip();
  await page.screenshot({ path: `${out}/home-here.png` });
  assert.deepStrictEqual(here, there, "the composer changes shape between workshop and this computer");
  // Where the model is chosen the judge's field is under Options, however
  // many judges there are.
  await page.click("#new-task-options > summary");
  assert.strictEqual(await page.locator("#new-task-options #new-task-model-judge").isVisible(), true, "the judge's field is not under Options");
  await page.keyboard.press("Escape");
  assert.ok(here.oneRow && here.runs === here.model && here.sendBelow && here.sendBesideAttach, `the composer's rows are out of place: ${JSON.stringify(here)}`);
  step("the composer keeps one shape on either host");

  // A host starts folded, its folders away and its state in view; its
  // heading opens it, and this browser remembers it across a reload. This
  // computer's is separate.
  const workshopFolders = ".nav-host[data-host='workshop'] .folder-head";
  const workshopHead = ".nav-host[data-host='workshop'] button.host-head";
  const localFolders = ".nav-host[data-host=''] .folder-head";
  const localHead = ".nav-host[data-host=''] button.host-head";
  assert.strictEqual(await page.getAttribute(workshopHead, "aria-expanded"), "false", "workshop starts open");
  assert.strictEqual(await page.getAttribute(localHead, "aria-expanded"), "false", "this computer starts open");
  assert.strictEqual(await page.locator(workshopFolders).count(), 0, "a folded host shows its folders");
  assert.strictEqual(await page.locator(localFolders).count(), 0, "a folded this computer shows its folders");
  await shows(page, ".nav-host[data-host='workshop'] .host-head", "workshop");
  await page.click(workshopHead);
  await until("workshop opened", async () => (await page.locator(workshopFolders).count()) > 0);
  assert.strictEqual(await page.getAttribute(workshopHead, "aria-expanded"), "true", "an opened host says it is folded");
  assert.strictEqual(await page.locator(localFolders).count(), 0, "opening workshop opened this computer");
  await page.reload();
  await ready(page);
  await page.waitForSelector(workshopHead);
  // The heading is drawn open from what this browser remembers; its folders
  // come once workshop's socket is up again, which the heading does not wait for.
  assert.strictEqual(await page.getAttribute(workshopHead, "aria-expanded"), "true", "workshop folded again on reload");
  await until("workshop's folders after the reload", async () => (await page.locator(workshopFolders).count()) > 0);
  assert.strictEqual(await page.locator(localFolders).count(), 0, "this computer opened on reload");
  await page.click(workshopHead);
  await until("workshop folded", async () => (await page.locator(workshopFolders).count()) === 0);
  assert.strictEqual(await page.getAttribute(workshopHead, "aria-expanded"), "false", "a folded host says it is open");
  step("a host starts folded, its heading opens it, and the choice is remembered");

  // At a phone's width the hosts and Runs on fit, and the drawer holds the
  // hosts with their tasks.
  await page.setViewportSize({ width: 390, height: 844 });
  const drawer = (shown) => page.waitForFunction((shown) => (document.getElementById("sidebar").getBoundingClientRect().left >= 0) === shown, shown);
  await drawer(false);
  assert.strictEqual(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "Home overflows a phone");
  await page.screenshot({ path: `${out}/phone-home.png` });
  await page.click("#menu");
  await drawer(true);
  await shows(page, "#sidebar", "This computer", "workshop");
  await page.screenshot({ path: `${out}/phone-drawer.png` });
  await page.click("#scrim", { position: { x: 380, y: 100 } });
  await drawer(false);
  await page.evaluate(() => (location.hash = "#/hosts"));
  await page.waitForSelector("#hosts .host-card[data-host='workshop']");
  await drawer(false);
  assert.strictEqual(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "Hosts overflows a phone");
  await page.screenshot({ path: `${out}/phone-hosts.png` });
  await page.setViewportSize({ width: 1440, height: 1000 });
  step("nothing sideways at a phone's width");

  // workshop's Settings open in this window, over workshop's socket (ADR 54,
  // amended 2026-10-23). This link only answers there, so the page says why
  // it changes nothing, and shows no control.
  await page.click("#host-settings-workshop");
  await page.waitForFunction(() => location.hash === "#/host/workshop/settings");
  await shows(page, "main.settings-page h1", "workshop's settings");
  // The link was made at an IP address over plain http, where no browser
  // uses a passkey, so the page says that is what to change.
  await shows(page, "#host-settings-refused", "Owner access required", "Keys & devices", "Authorise on workshop");
  await shows(page, "#settings-hosts", "This computer", "workshop");
  assert.strictEqual(await page.locator("main.settings-page [role=tablist], main.settings-page .settings-panel input, main.settings-page .settings-panel button").count(), 0, "workshop's Settings show controls to a link that answers");
  assert.ok(of(sent.workshop, "settings.read").length > 0, "workshop's settings were not read over workshop's socket");
  await page.screenshot({ path: `${out}/workshop-settings-answers.png` });
  // This computer's are a click away, with their controls.
  await page.click("#settings-hosts a[data-host='']");
  await page.waitForFunction(() => location.hash === "#/settings");
  await page.waitForSelector("main.settings-page [role=tablist]");
  assert.strictEqual(await page.locator("#host-settings-refused").count(), 0, "this computer's Settings say workshop's refusal");
  assert.strictEqual((await page.innerText("main.settings-page h1")).trim(), "Settings", "this computer's Settings are named for workshop");
  await page.evaluate(() => (location.hash = "#/hosts"));
  await page.waitForSelector("#hosts .host-card[data-host='workshop']");
  step("workshop's Settings, from Hosts, say that a link that answers changes none of them");

  // workshop revokes the laptop: the window says so, and stops trying.
  execFileSync(process.env.NODWYN, ["devices", "revoke", "laptop"], { env: workshop.env });
  await page.waitForSelector("#hosts .host-card[data-host='workshop'] .host-state:has-text('refused')", { timeout: 20000 });
  await page.waitForSelector(".nav-host[data-host='workshop'] .host-head:has-text('refused')");
  step("workshop's revocation shows as refused");

  // Unlink asks first, then forgets the link.
  await page.click("#unlink-workshop");
  await shows(page, "#hosts .host-card[data-host='workshop']", "Unlink workshop?");
  assert.strictEqual(of(sent.local, "host.unlink").length, 2, "Unlink unlinked before it was confirmed");
  await page.click("#unlink-workshop-confirm");
  await until("workshop gone from Hosts", async () => (await page.locator("#hosts .host-card[data-host='workshop']").count()) === 0);
  assert.deepStrictEqual(of(sent.local, "host.unlink").slice(2), [{ name: "workshop" }], "Unlink sent");
  assert.doesNotMatch(hostsFile(), /workshop/, "hosts.toml still names workshop");
  assert.doesNotMatch(fs.readFileSync(`${laptop.root}/config/nodwyn/bindings.toml`, "utf8"), /nodwyn-host-workshop/, "the token is still bound");
  assert.strictEqual(await page.locator(".nav-host").count(), 0, "the sidebar still groups by host with no link");
  step("Unlink forgets the link, and the window is as it was");

  // A link vouched for by the person's passkey changes workshop's settings
  // here (ADR 54, amended 2026-10-23). workshop's phone, signed in at the
  // localhost name with a passkey made by Chromium's virtual authenticator,
  // makes the invitation.
  const phoneContext = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  const phone = watch(await phoneContext.newPage(), "workshop's phone");
  const phoneRequests = requests(phone);
  const cdp = await phoneContext.newCDPSession(phone);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", { options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true } });
  const first = /Invitation: (\S+)/.exec(execFileSync(process.env.NODWYN, ["devices", "invite"], { env: workshop.env }).toString())[1];
  expectError(/^WebSocket connection to 'ws:\/\/localhost:\d+\/socket' failed: .*403$/);
  await phone.goto(`http://localhost:${port}/#invite=${first}`);
  await phone.waitForSelector("#pair-invite");
  await phone.fill("#pair-device", "phone");
  await phone.click("button[type=submit]:has-text('Connect and make a passkey')");
  await ready(phone);
  await phone.evaluate(() => (location.hash = "#/settings/keys"));
  await phone.click("#devices-invite");
  // An invitation that may make a passkey waits for a touch, unless the one
  // just made still counts.
  await phone.waitForSelector("#invitation, #touch-confirm");
  if (await phone.locator("#touch-confirm").count()) await phone.click("#touch-confirm");
  await phone.waitForSelector("#invitation");
  const vouched = (await phone.textContent("#invitation strong")).trim();
  // A restricted invitation deliberately creates tasks-only access.
  const plainInvite = /Invitation: (\S+)/.exec(execFileSync(process.env.NODWYN, ["devices", "invite", "--tasks-only"], { env: workshop.env }).toString())[1];
  await page.click("#add-host");
  await page.click("#add-host-form summary");
  await page.fill("#host-address", `http://localhost:${port}`);
  await page.fill("#host-as", "phone");
  await page.fill("#host-name", "workshop");
  await page.fill("#host-invite", plainInvite);
  await page.click("#add-host-form button[type=submit]");
  await shows(page, "#add-host-form [role=alert]", "a device named phone is paired already");
  await page.fill("#host-as", "laptop");
  await page.click("#add-host-form button[type=submit]");
  await page.waitForSelector("#hosts .host-card[data-host='workshop'] .host-state:has-text('ready')", { timeout: 20000 });
  await shows(page, "#hosts .host-card[data-host='workshop']", "Tasks only");
  await page.click("#host-settings-workshop");
  await page.waitForSelector("#host-settings-refused");
  await shows(page, "#host-settings-refused", "Owner access required", "Authorise on workshop");
  await page.click("#host-authorise-terminal summary");
  await shows(page, "#host-authorise-terminal", "nodwyn devices authorise laptop");
  await page.click("#host-authorise-terminal summary");
  const greetingsBeforeCheck = of(sent.workshop, "hello").length;
  await page.click("#host-access-check");
  await until("Check access reconnected", () => of(sent.workshop, "hello").length > greetingsBeforeCheck);
  await page.waitForSelector("#host-settings-refused");
  assert.strictEqual(await page.locator("#save-rule").count(), 0, "tasks-only Settings explain a save that cannot happen");
  assert.doesNotMatch(await page.innerText("#host-settings-refused"), /unlink|add it again/i);
  await page.waitForSelector("#toast", { state: "hidden" });
  await page.screenshot({ path: `${out}/workshop-settings-tasks-only.png` });
  for (const theme of ["dark", "light"]) {
    await page.evaluate((mode) => { document.documentElement.dataset.theme = mode; }, theme);
    await page.screenshot({ path: `${out}/host-settings-tasks-only-${theme}.png` });
  }
  await page.evaluate(() => { document.documentElement.dataset.theme = "dark"; });
  const devicesFile = `${workshop.root}/config/nodwyn/devices.toml`;
  const laptopRecord = () => fs.readFileSync(devicesFile, "utf8").split("[[device]]").find((record) => /name = "laptop"/.test(record));
  const originalHash = /token_sha256 = "([^"]+)"/.exec(laptopRecord())[1];
  const originalHosts = hostsFile();
  const linkCalls = of(sent.local, "host.link").length;
  const unlinkCalls = of(sent.local, "host.unlink").length;
  const target = await page.getAttribute("#host-authorise", "href");
  assert.strictEqual(target, `http://localhost:${port}/#/settings/keys`);
  await phone.goto(target);
  await phone.reload();
  await ready(phone);
  await phone.waitForSelector("#authorise-laptop");
  await phone.click("#authorise-laptop");
  await shows(phone, "#devices", "Allow laptop to choose models and change task settings?");
  assert.doesNotMatch(laptopRecord(), /passkey = "phone"/, "owner access was granted before confirmation");
  await phone.click("[data-device='laptop'] button:has-text('Cancel')");
  assert.strictEqual(phoneRequests.of("devices.authorise").length, 0, "cancelling authorisation sent a grant");
  await phone.click("#authorise-laptop");
  await phone.click("#authorise-laptop-confirm");
  await until("owner authorisation answered", () => phoneRequests.settled("devices.authorise"));
  await until("existing link authorised", () => /passkey = "phone"/.test(laptopRecord()));
  await page.waitForSelector("main.settings-page [role=tablist]", { timeout: 20000 });
  assert.strictEqual(/token_sha256 = "([^"]+)"/.exec(laptopRecord())[1], originalHash, "authorisation replaced the token");
  assert.strictEqual(hostsFile(), originalHosts, "authorisation rewrote the local link");
  assert.strictEqual(of(sent.local, "host.link").length, linkCalls, "authorisation linked again");
  assert.strictEqual(of(sent.local, "host.unlink").length, unlinkCalls, "authorisation unlinked");
  assert.deepStrictEqual(phoneRequests.of("devices.authorise").at(-1), { name: "laptop" });
  await phoneContext.close();
  await page.screenshot({ path: `${out}/workshop-settings-authorised.png` });
  step("the person authorises an existing link, which reconnects with its token and host entry kept");
  await page.evaluate(() => (location.hash = "#/hosts"));
  await page.click("#unlink-workshop");
  await page.click("#unlink-workshop-confirm");
  await until("workshop unlinked again", async () => (await page.locator("#hosts .host-card[data-host='workshop']").count()) === 0);

  await page.click("#add-host");
  await page.click("#add-host-form summary");
  await page.fill("#host-address", `http://localhost:${port}`);
  await page.fill("#host-as", "laptop");
  await page.fill("#host-name", "workshop");
  await page.fill("#host-invite", vouched);
  await page.click("#add-host-form button[type=submit]");
  await page.waitForSelector("#hosts .host-card[data-host='workshop'] .host-state:has-text('ready')", { timeout: 20000 });
  await shows(page, "#hosts .host-card[data-host='workshop']", "Owner access");
  assert.match(fs.readFileSync(`${workshop.root}/config/nodwyn/devices.toml`, "utf8"), /name = "laptop"[^[]*passkey = "phone"[^[]*host = true/, "workshop's devices.toml has the laptop vouched for by the phone's passkey");
  await page.click("#host-settings-workshop");
  await page.waitForSelector("main.settings-page [role=tablist]");
  await shows(page, "main.settings-page h1", "workshop's settings");
  assert.strictEqual(await page.locator("#host-settings-refused").count(), 0, "workshop's Settings refuse the vouched link");
  assert.deepStrictEqual(await page.$$eval("main.settings-page [role=tab]", (tabs) => tabs.map((t) => t.textContent.trim())), ["General", "Models", "Judge"], "workshop's Settings tabs");
  // The approvals and the answer to an upload to Google Docs are the link's
  // to choose, and this window asks once more before it sends one that lets
  // a task do more unasked.
  assert.strictEqual(await page.locator("[id='set-approval.writes-ask']").isDisabled(), false, "a link cannot choose how workshop asks before writes");
  assert.strictEqual(await page.locator("[id='set-docs.google_upload-allow']").isDisabled(), false, "a link cannot allow uploads to Google Docs at workshop");
  // Where workshop's commands and browser reach widens what its tasks may
  // do, as the policy does: changed in its own console.
  assert.strictEqual(await page.locator("[id='set-box.hosts']").isDisabled(), true, "a link can change the hosts workshop's commands reach");
  assert.strictEqual(await page.locator("[id='set-browser.sites']").isDisabled(), true, "a link can change the sites workshop's browser may use");
  await page.click("[id='set-approval.dont_ask-true']");
  await page.click("[id='set-docs.google_upload-allow']");
  await page.click(".save-bar .btn.accent");
  await shows(page, ".save-bar", "Let tasks on workshop offer Don't ask in every task, and upload to Google Docs without asking?");
  assert.strictEqual(of(sent.workshop, "settings.write").length + of(sent.workshop, "settings.docs.write").length, 0, "a loosening was sent before it was confirmed");
  await page.click(".save-bar .btn.accent");
  await until("workshop's approval to be saved", () => of(sent.workshop, "settings.write").length === 1);
  assert.deepStrictEqual(of(sent.workshop, "settings.write")[0], { set: { "approval.dont_ask": true } }, "the approval went to workshop");
  assert.deepStrictEqual(of(sent.workshop, "settings.docs.write"), [{ google_upload: "allow" }], "the upload answer went to workshop");
  assert.strictEqual(of(sent.local, "settings.write").length + of(sent.local, "settings.docs.write").length, 0, "workshop's approvals went to the laptop");
  await until("the save bar gone", async () => await page.locator(".save-bar").isHidden());
  const configOf = (w) => fs.readFileSync(`${w.root}/config/nodwyn/config.toml`, "utf8");
  assert.match(configOf(workshop), /\[docs\][^[]*google_upload = "allow"/, "workshop's config.toml does not upload without asking");
  assert.doesNotMatch(configOf(laptop), /google_upload/, "workshop's upload answer changed the laptop's config.toml");
  await page.waitForSelector("[id='set-docs.google_upload-allow'][aria-pressed=true]");
  const laptopConfig = configOf(laptop);
  await page.click("#advanced > summary");
  await page.fill("[id='set-loop.shell_timeout']", "3m");
  await page.waitForSelector(".save-bar:not([hidden]) .btn.accent");
  await page.screenshot({ path: `${out}/workshop-settings.png` });
  await page.click(".save-bar .btn.accent");
  await until("workshop's config.toml to wait 3 minutes for a command", () => /\[loop\][^[]*shell_timeout = "3m"/.test(configOf(workshop)));
  assert.deepStrictEqual(of(sent.workshop, "settings.write")[1], { set: { "loop.shell_timeout": "3m" } }, "the setting went to workshop");
  assert.strictEqual(of(sent.local, "settings.write").length, 0, "workshop's setting went to the laptop");
  assert.strictEqual(configOf(laptop), laptopConfig, "workshop's setting changed the laptop's config.toml");
  await until("the save bar gone", async () => await page.locator(".save-bar").isHidden());
  assert.strictEqual(await page.inputValue("[id='set-loop.shell_timeout']"), "3m", "workshop's Settings do not show the saved value");
  await page.click("main.settings-page [role=tab]:has-text('Models')");
  await page.waitForSelector("#settings-panel-models");
  assert.strictEqual(await page.locator("#add-provider").count(), 0, "a link can add a provider at workshop");
  // The default model is chosen among workshop's providers, as a task's model
  // is, and saved there with the save bar.
  assert.strictEqual(await page.isDisabled("#default-model-model"), false, "a link cannot choose workshop's default model");
  const current = await page.inputValue("#default-model-model");
  const other = (await page.$$eval("#default-model-model option", (os) => os.map((o) => o.value))).find((v) => v && v !== current);
  assert.ok(other, "workshop offers no other model to choose as its default");
  const remoteBefore = configOf(workshop);
  await page.selectOption("#default-model-model", other);
  await shows(page, ".save-bar", "1 unsaved change");
  await page.click(".save-bar .btn.accent");
  await until("workshop's default model to be saved", () => of(sent.workshop, "settings.control.write").length === 1);
  assert.strictEqual(of(sent.workshop, "settings.control.write")[0].name, other, "workshop's default went to another model");
  assert.strictEqual(of(sent.local, "settings.control.write").length, 0, "workshop's default model went to the laptop");
  await until("workshop's config.toml to change its [control]", () => configOf(workshop) !== remoteBefore);
  assert.strictEqual(configOf(laptop), laptopConfig, "workshop's default model changed the laptop's config.toml");
  // The default judge is chosen among workshop's own, as the model is; what
  // the judge sees and how long it may take widen, and wait for the touch.
  await page.click("main.settings-page [role=tab]:has-text('Judge')");
  await page.waitForSelector("#settings-panel-judge");
  assert.strictEqual(await page.locator("[id='set-judge.server-default']").isDisabled(), false, "a link cannot choose workshop's default judge");
  assert.strictEqual(await page.locator("[id='set-judge.content-full']").isDisabled(), true, "a link can choose what workshop's judge sees");
  await page.click("#judge-tuning > summary");
  assert.strictEqual(await page.locator("[id='set-judge.timeout']").isDisabled(), true, "a link can change how long workshop's judge may take");
  await page.click("main.settings-page [role=tab]:has-text('Models')");
  await page.waitForSelector("#settings-panel-models");
  step("a link vouched for by the person's passkey changes workshop's settings and default model from this window, and not the laptop's, and its approvals after a second click");

  // The models of workshop's list are the link's to add, change and remove,
  // among the providers workshop has; the providers themselves are not.
  assert.strictEqual(await page.locator("#provider-shelf .provider-actions button:text-is('Edit'), #provider-shelf .provider-actions button:text-is('Remove')").count(), 0, "a link can change or remove a provider at workshop");
  await page.click("#add-model-shelf");
  assert.strictEqual(await page.inputValue("#model-provider"), "shelf", "Add a model on workshop's provider did not choose it");
  await page.fill("#model-id", "extra");
  await page.click("#model-save");
  await page.waitForSelector("[data-model='shelf-extra']");
  assert.deepStrictEqual(of(sent.workshop, "settings.model.write"), [{ server: "shelf", model: "extra", efforts: [] }], "the model went to workshop");
  assert.strictEqual(of(sent.local, "settings.model.write").length, 0, "workshop's model went to the laptop");
  await until("workshop's config.toml to list the model", () => /\[models\.shelf-extra\]\s*server = "shelf"\s*model = "extra"/.test(configOf(workshop)));
  assert.strictEqual(configOf(laptop), laptopConfig, "workshop's model changed the laptop's config.toml");
  await page.click("[data-model='shelf-extra'] button:text-is('Edit')");
  await page.click("#efforts-lmh");
  await page.click("#model-save");
  await until("workshop's model to be changed", () => of(sent.workshop, "settings.model.write").length === 2);
  assert.strictEqual(of(sent.workshop, "settings.model.write")[1].name, "shelf-extra", "the change named another model");
  assert.deepStrictEqual(of(sent.workshop, "settings.model.write")[1].efforts, ["low", "medium", "high"], "the change did not send the efforts");
  assert.strictEqual(of(sent.local, "settings.model.write").length, 0, "a change to workshop's model went to the laptop");
  await page.waitForFunction(() => document.querySelector("[data-model='shelf-extra']")?.textContent.includes("effort: Low"));
  await shows(page, "[data-model='shelf-extra']", "effort: Low · Medium · High");
  // The default model has no Remove, a link's or not.
  await page.click("#add-model-shelf");
  await page.fill("#model-id", "kept");
  await page.click("#model-save");
  await page.waitForSelector("[data-model='shelf-kept']");
  await page.selectOption("#default-model-model", "shelf-kept");
  await page.click(".save-bar .btn.accent");
  await until("workshop's default to be the new model", () => of(sent.workshop, "settings.control.write").length === 2);
  // The default is kept under [control], so its row is the default's.
  await page.waitForFunction(() => document.querySelector("[data-model='control']")?.textContent.includes("kept"));
  await page.waitForSelector("[data-model='control'] .default-badge");
  assert.strictEqual(await page.locator("[data-model='control'] button:text-is('Remove')").count(), 0, "a link can remove workshop's default model");
  const beforeRemoval = configOf(workshop);
  await page.click("[data-model='shelf-extra'] button:text-is('Remove')");
  assert.strictEqual(of(sent.workshop, "settings.model.remove").length, 0, "Remove removed before it was confirmed");
  await page.click("[data-model='shelf-extra'] button:text-is('Remove')");
  await page.waitForSelector("[data-model='shelf-extra']", { state: "detached" });
  assert.deepStrictEqual(of(sent.workshop, "settings.model.remove"), [{ name: "shelf-extra" }], "the removal went to workshop");
  assert.strictEqual(of(sent.local, "settings.model.remove").length, 0, "workshop's removal went to the laptop");
  await until("workshop's config.toml to drop the model", () => configOf(workshop) !== beforeRemoval && !configOf(workshop).includes("shelf-extra"));
  assert.ok(configOf(workshop).includes('model = "kept"'), "the removal took the default model");
  assert.strictEqual(configOf(laptop), laptopConfig, "workshop's removal changed the laptop's config.toml");
  assert.strictEqual(await page.locator("#add-provider").count(), 0, "a link can add a provider at workshop");
  await page.screenshot({ path: `${out}/workshop-models.png` });
  step("the link adds, changes and removes models among workshop's providers, from this window and on workshop, and not its default model or its providers");

  // workshop's console started with --no-link-settings refuses it: its
  // Settings say so once the link is back, and show no control.
  remoteUI.kill("SIGTERM");
  await remoteUI.exited;
  // While workshop's console is down, Runs on and the line under the
  // composer say why, in the words the link closed with, and not
  // "identity unavailable (not reachable)" alone.
  const onSettings = await page.evaluate(() => location.hash);
  await page.evaluate(() => (location.hash = "#/"));
  await page.waitForSelector("#runs-on");
  await page.selectOption("#runs-on", "workshop");
  await page.waitForSelector("#host-away-why:has-text('workshop cannot be reached')", { timeout: 30000 });
  const awayOption = await page.$eval("#runs-on option[value='workshop']", (o) => ({ text: o.textContent, title: o.title }));
  assert.match(awayOption.text, /^workshop · not reachable — workshop cannot be reached: /, "Runs on does not say why workshop is not reachable");
  assert.match(awayOption.title, /^workshop cannot be reached: /, "Runs on's option has no reason in its title");
  assert.ok(!awayOption.text.includes("identity unavailable"), "Runs on names an identity it cannot read");
  assert.ok(await page.locator("button.send-round[disabled]").count(), "a task can be started on a host that is not reachable");
  // Its model's field says it is not reachable, in the strip's place: the
  // picker workshop's desk last held, with its warnings, is not offered.
  await shows(page, ".ask-setup .where", "Not reachable");
  assert.strictEqual(await page.locator("#new-task-model-model").count(), 0, "a host that is not reachable offers the model it last had");
  await page.screenshot({ path: `${out}/runs-on-away.png` });
  await page.selectOption("#runs-on", "");
  await page.evaluate((hash) => (location.hash = hash), onSettings);
  step("Runs on and the composer say why workshop is not reachable");
  remoteUI = remoteConsole("--no-link-settings");
  await line(remoteUI, /(Browser view)/, "stderr");
  await page.waitForSelector("#host-settings-refused:has-text('workshop does not let other nodwyns change its settings')", { timeout: 30000 });
  assert.strictEqual(await page.locator("main.settings-page [role=tablist], main.settings-page .settings-panel input, main.settings-page .settings-panel button").count(), 0, "workshop's Settings show controls it refuses");
  assert.strictEqual(of(sent.workshop, "settings.write").length, 2, "a refused link sent workshop a setting");
  await page.screenshot({ path: `${out}/workshop-settings-refused.png` });
  step("workshop started with --no-link-settings refuses the link its settings, and Settings say so");

  // ---------- this computer's locked keys are said whatever Runs on names ----------
  // A link's token is one of this computer's keys (ADR 54 §2), so a locked
  // keychain is why a linked host cannot be reached at all. Home hiding its
  // unlock form because Runs on names that host leaves no way back.
  await page.evaluate(() => (location.hash = "#/"));
  await page.waitForSelector("#runs-on");
  await page.selectOption("#runs-on", "workshop");
  await page.waitForSelector(".work-in-host:has-text('Folders on workshop')");
  await page.evaluate(() => (location.hash = "#/settings/keys"));
  await page.waitForSelector("#section-keys");
  await page.fill("#keychain-new", "laptop passphrase");
  await page.fill("#keychain-new-again", "laptop passphrase");
  await page.click("button:has-text('Set the passphrase')");
  // Answered, not only sent: a daemon stopped before it read the request keeps
  // a keychain with no passphrase, which the next one opens by itself.
  await until("the laptop's keychain has a passphrase", () => of(sent.local, "keychain.passphrase").length === 1 && answers.settled("keychain.passphrase"));
  // Started again, the daemon's keychain is locked, as it is when the app
  // starts, and Runs on is still workshop.
  laptopDaemon.kill("SIGTERM");
  await laptopDaemon.exited;
  const daemonAgain = start(process.env.NODWYN, ["daemon"], { env: laptop.env });
  await line(daemonAgain, /(listening)/, "stderr");
  await page.evaluate(() => (location.hash = "#/"));
  await page.waitForSelector("#runs-on", { timeout: 30000 });
  await until("Runs on kept workshop across the restart", async () => (await page.$eval("#runs-on", (s) => s.value)) === "workshop", 30000);
  // The passphrase block is still there, and it is this computer's keys it
  // unlocks: the linked host cannot be reached until they are open.
  await page.waitForSelector("#keychain-pass", { timeout: 15000 });
  await shows(page, ".home-col .callout summary", "This computer's keys are locked");
  await page.screenshot({ path: `${out}/hosts-locked-keys-on-remote-host.png` });
  await until("Runs on says the keychain holds workshop back", async () => {
    const o = await page.$eval("#runs-on option[value='workshop']", (e) => ({ text: e.textContent, title: e.title }));
    return /keys locked|not reachable/.test(o.text) && /the keychain is locked/.test(o.title) ? o : null;
  }, 30000, async () => page.$eval("#runs-on option[value='workshop']", (e) => [e.textContent, e.title]));
  step("Home says this computer's keys are locked with Runs on on the linked host, and Runs on says why that host is out of reach");
  // Unlocking them from there brings workshop back, with Runs on untouched.
  await page.fill("#keychain-pass", "laptop passphrase");
  await page.click(".home-col .callout button[type=submit]");
  await until("the unlock request", () => of(sent.local, "keychain.unlock").length === 1);
  assert.deepStrictEqual(of(sent.local, "keychain.unlock"), [{ passphrase: "laptop passphrase" }], "the unlock went to another computer");
  await until("workshop is reachable again", async () => !/keys locked|not reachable/.test(await page.$eval("#runs-on option[value='workshop']", (o) => o.textContent)), 30000, async () => page.$eval("#runs-on option[value='workshop']", (o) => o.textContent));
  await page.waitForSelector("#keychain-pass", { state: "detached" });
  // Runs on was never touched: workshop's folders are offered again on their own.
  await page.waitForSelector(".work-in-host:has-text('Folders on workshop')", { timeout: 30000 });
  await page.waitForSelector("#work-in button.chip:has-text('work')", { timeout: 30000 });
  await page.screenshot({ path: `${out}/hosts-unlocked-remote-host.png` });
  step("unlocking this computer's keys from Home brings workshop back without touching Runs on");
});
