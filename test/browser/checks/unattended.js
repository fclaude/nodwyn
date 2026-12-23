// A run nobody answers, started from the console (ADR 18 §5): New task's Run
// unattended sends the task with session.run, and it goes on turn after turn
// until the model says it is done, its questions answered no. The page that
// shows it follows it from the chat it was to the run and back, without being
// told that the task closed. A reply can start one too, which stops by itself
// when a turn changes nothing. Afterwards the task is a chat: its questions
// are asked again. A device that only answers is offered none of it.
const assert = require("assert");
const fs = require("fs");
const { execFileSync } = require("child_process");
const { out, desk, requests, until, step, ready, shows, start, line, tempDir, runtimeDir, freePort, launch, watch, expectError, check } = require("../lib");

check(async () => {
  const hold = `${tempDir("nodwyn-hold-")}/seen`;
  const { url, repo, page } = await desk({ args: ["-pace=0", `-hold=${hold}`] });
  const sent = requests(page);
  const pill = () => page.textContent(".task-head .pill");
  const transcript = () => page.textContent(".transcript");
  const read = (file) => fs.readFileSync(`${repo}/${file}`, "utf8");

  // Home is drawn again as the daemon says that the run started: the Options
  // drawn open then was told so after the start had closed it, and was open
  // over the folders the next time Home was shown.
  await page.addInitScript(() => {
    const Socket = WebSocket;
    window.WebSocket = class extends Socket {
      constructor(...args) {
        super(...args);
        this.addEventListener("message", (message) => {
          if (JSON.parse(message.data).id === this.starting) dispatchEvent(new HashChangeEvent("hashchange"));
        });
      }
      send(data) {
        const frame = JSON.parse(data);
        if (frame.method === "session.run" && location.hash.length < 3) this.starting = frame.id;
        super.send(data);
      }
    };
  });
  await page.goto(url);
  await ready(page);
  await page.click("text=Add a folder");
  await page.fill("#add-path", repo);
  await page.fill("#add-name", "console");
  await page.click("button:has-text('Add this folder')");
  await page.waitForSelector(`#work-in button.chip[title="${repo}"][aria-pressed=true]`);
  // Home drawn again right after the click, before the browser has said that
  // Options opened, closed it: on a slow machine a list went as it was opened.
  await page.evaluate(() => {
    document.querySelector("#new-task-options > summary").click();
    dispatchEvent(new HashChangeEvent("hashchange"));
  });
  assert.ok(await page.$eval("#new-task-options", (el) => el.open), "Options closed as Home was drawn again");
  assert.strictEqual(await page.isChecked("#new-task-unattended"), false, "a task runs unattended without being asked to");
  await page.check("#new-task-unattended");
  await shows(page, ".options-pop", "Any question is answered no.");
  // In the folder itself, so that the check can read what it did.
  const worktree = page.locator(".options-pop label:has-text('In a worktree') input");
  if ((await worktree.count()) && (await worktree.isEnabled()) && (await worktree.isChecked())) await worktree.uncheck();
  await page.screenshot({ path: `${out}/home.png` });
  await page.fill("#task", "Grow the README by two lines.");
  await page.click("button[aria-label='Start the task']");
  await page.waitForSelector(".task[data-loaded]", { timeout: 20000 });
  await until("the heading to say it runs unattended", async () => (await pill()).startsWith("Unattended run"), pill);
  assert.ok(await page.isDisabled(".reply button[type=submit]"), "a message can be sent into a run");
  assert.ok(!(await page.isVisible("#reply-unattended")), "a run is offered inside a run");
  await page.screenshot({ path: `${out}/running.png` });
  fs.writeFileSync(hold, ""); // the last turn answers only now
  await until("the run to finish", async () => (await transcript()).includes("Unattended run finished: the model says the work is done"), transcript);
  await until("the task to be idle", async () => (await pill()) === "Idle", pill);
  const id = await page.evaluate(() => decodeURIComponent(location.hash.split("#/task/")[1]));
  assert.deepStrictEqual(sent.of("session.run"), [{ id, text: "Grow the README by two lines." }], "what started the run");
  assert.strictEqual(sent.of("session.send").length, 0, "the task was sent as a message too");
  assert.match(read("README.md"), /demo\.\nLine 2\.\nLine 1\.\n/, "the run's two turns did not both change the file");
  assert.ok(!fs.existsSync(`${repo}/notes/grown.md`), "a command that asks ran with nobody to answer");
  const story = await transcript();
  for (const words of ["Unattended run started: questions are answered no", "Went on by itself: turn 1 changed the files", "Went on by itself: turn 2 changed the files", "declined: nobody to ask", "Both lines are there."]) assert.ok(story.includes(words), `the conversation does not say "${words}":\n${story}`);
  assert.ok(!story.includes("NODWYN_RUN_COMPLETE"), "the page shows the run's own marker");
  assert.strictEqual(await page.locator(".toast").count(), 0, `the page was told something as the task changed hands: ${await page.locator(".toast").allTextContents()}`);
  assert.deepStrictEqual(await page.locator(".you-text").allTextContents(), ["Grow the README by two lines."], "the task is not said once, in the person's words");
  assert.ok(!story.includes("Resumed"), "the page says the task was resumed, which nobody did");
  assert.ok(!story.includes("Run task:"), "the page shows what the harness tells the model");
  await page.screenshot({ path: `${out}/finished.png` });
  step("New task's Run unattended goes on by itself until it is done");

  // ---------- from the reply box ----------
  assert.strictEqual(await page.isChecked("#reply-unattended input"), false);
  await page.check("#reply-unattended input");
  await page.screenshot({ path: `${out}/reply.png` });
  await page.fill("#reply", "Look for anything else.");
  await page.keyboard.press("Enter");
  await until("the run that changed nothing to stop", async () => (await transcript()).includes("Stopped by itself: turn 1 changed nothing"), transcript);
  await until("the task to be idle again", async () => (await pill()) === "Idle", pill);
  assert.deepStrictEqual(sent.of("session.run").at(-1), { id, text: "Look for anything else." });
  await until("the box to be emptied", async () => (await page.inputValue("#reply")) === "");
  await until("the box to be unticked", async () => (await page.isVisible("#reply-unattended")) && !(await page.isChecked("#reply-unattended input")));
  await shows(page, ".task-head", "Grow the README by two lines");
  step("a reply starts one, which stops when a turn changes nothing");

  await page.evaluate(() => (location.hash = "#/"));
  await page.waitForSelector("#new-task-options");
  assert.ok(!(await page.$eval("#new-task-options", (el) => el.open)), "Options is open for the next task, over what is under it");
  await page.evaluate((task) => (location.hash = `#/task/${task}`), id);
  await page.waitForSelector(".task[data-loaded]");

  // ---------- a chat again ----------
  await page.fill("#reply", "Hold this.");
  await page.keyboard.press("Enter");
  await page.waitForSelector(".ask-card .btn.accent", { timeout: 20000 });
  assert.deepStrictEqual(sent.of("session.send"), [{ id, text: "Hold this." }], "the message after the runs");
  await page.click(".ask-card .btn.accent");
  await until("the answer to be used", async () => (await transcript()).includes("Held, then released."), transcript);
  await page.setViewportSize({ width: 390, height: 844 });
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the task goes sideways at phone width");
  await page.waitForTimeout(400); // the drawer slides away
  await page.screenshot({ path: `${out}/phone.png` });
  step("the next message is a chat's, and its question is asked");

  // ---------- a device that only answers ----------
  const root = tempDir("nodwyn-unattended-");
  for (const d of ["config/nodwyn", "data", "work"]) fs.mkdirSync(`${root}/${d}`, { recursive: true, mode: 0o700 });
  const env = { ...process.env, XDG_CONFIG_HOME: `${root}/config`, XDG_DATA_HOME: `${root}/data`, XDG_RUNTIME_DIR: runtimeDir(), NODWYN_BOX: "off" };
  const model = start(process.env.DEMO, ["-model-only", "-pace=0"]);
  const [modelURL] = await line(model, /MODEL (\S+)/);
  fs.writeFileSync(`${root}/config/nodwyn/config.toml`, `[control]\nurl = "${modelURL}"\nmodel = "demo"\n`);
  const daemon = start(process.env.NODWYN, ["daemon", "--no-keychain"], { env });
  await line(daemon, /(listening)/, "stderr");
  const port = await freePort();
  const ui = start(process.env.NODWYN, ["ui", "--no-open", "--listen", `127.0.0.1:${port}`], { env });
  await line(ui, /(Browser view)/, "stderr");
  const invite = /Invitation: (\S+)/.exec(execFileSync(process.env.NODWYN, ["devices", "invite"], { env }).toString())[1];
  const guest = watch(await (await (await launch()).newContext({ viewport: { width: 390, height: 844 } })).newPage());
  expectError(/^WebSocket connection to 'ws:\/\/127\.0\.0\.1:\d+\/socket' failed: .*403$/); // before it is paired
  await guest.goto(`http://127.0.0.1:${port}/`);
  await guest.fill("#pair-invite", invite);
  await guest.fill("#pair-device", "guest");
  await guest.click("button[type=submit]");
  await ready(guest);
  await guest.click("text=Add a folder");
  await guest.fill("#add-path", `${root}/work`);
  await guest.click("button:has-text('Use this folder')");
  await guest.waitForSelector("#work-in button[aria-pressed=true]:has-text('work')");
  assert.strictEqual(await guest.locator("#new-task-unattended").count(), 0, "a device that only answers is offered an unattended task");
  await guest.fill("#task", "Say hello");
  await guest.click("button[aria-label='Start the task']");
  await guest.waitForSelector(".task[data-loaded]", { timeout: 20000 });
  await until("its task to be idle", async () => (await guest.textContent(".task-head .pill")) === "Idle");
  assert.ok(!(await guest.isVisible("#reply-unattended")), "a device that only answers is offered an unattended reply");
  step("a device that only answers is offered neither");
});
