// The task list (ADR 39): tasks under their folders, the folder last active
// first; a task renamed, archived and brought back, and deleted, each kept
// across a reload, which reads the list from the daemon again.
const assert = require("assert");
const fs = require("fs");
const path = require("path");
const { out, screenshot, requests, openOptions, taskMenu, until, step, ready, desk, openDetails, check } = require("../lib");

check(async () => {
  const { url, repo: consoleRepo, ctx, page } = await desk();
  const repos = { console: consoleRepo, receipts: consoleRepo.replace(/\/console$/, "/receipts") };
  // With endsHeld a list, the messages from a turn's end on are kept in it,
  // as a slow connection keeps them: an operation's result has come and the
  // turn that made it has not ended.
  let endsHeld = null;
  let toPage = null;
  await page.routeWebSocket("**/socket", (ws) => {
    const server = ws.connectToServer();
    toPage = (message) => ws.send(message);
    ws.onMessage((message) => server.send(message));
    server.onMessage((message) => {
      const frame = JSON.parse(message);
      if (endsHeld && (endsHeld.length || frame.params?.kind === "turn.end")) endsHeld.push(message);
      else ws.send(message);
    });
  });
  const sent = requests(page);
  const fail = (why) => {
    throw new Error(why);
  };
  // What the sidebar shows: the tasks waiting for an answer, each folder with
  // its tasks in order, and the archive.
  const sidebar = () =>
    page.evaluate(() => {
      const titles = (el) => [...el.querySelectorAll(".nav-task .title span:last-child")].map((s) => s.textContent);
      const needs = [...document.querySelectorAll(".sidebar .nav-tasks > .nav-group:not(.folder)")].flatMap(titles);
      const folders = [...document.querySelectorAll(".folders .folder")].map((g) => ({
        name: g.querySelector(".folder-head .name").textContent,
        open: g.querySelector(".folder-head").getAttribute("aria-expanded") === "true",
        tasks: titles(g),
        more: g.querySelector(".nav-more")?.textContent || "",
      }));
      const a = document.querySelector(".nav-group.archived");
      return { needs, folders, archived: a ? { n: a.querySelector(".folder-head .n").textContent, tasks: titles(a) } : null };
    });
  // settled waits until the sidebar shows what ok wants, and returns it.
  const settled = async (what, ok) => {
    let last;
    await until(what, async () => ok((last = await sidebar())), () => last);
    return last;
  };
  const folder = (s, name) => s.folders.find((f) => f.name === name);
  const idle = () => page.waitForFunction(() => document.querySelector(".task-head .pill")?.textContent === "Idle", null, { timeout: 15000 });
  const start = async (where, text) => {
    await page.evaluate(() => (location.hash = "#/"));
    await page.click(`button.chip[title="${repos[where]}"]`);
    await page.fill("#task", text);
    await page.press("#task", "Control+Enter");
    await page.waitForFunction(() => location.hash.startsWith("#/task/"));
    await page.waitForSelector(".task-head h1");
    await idle();
  };
  const openTask = async (title) => {
    const row = `.sidebar .nav-task:has(.title span:text-is("${title}"))`;
    // Each Show more redraws the sidebar, so each is found again.
    while (!(await page.$(row)) && (await page.$(".nav-more"))) await page.click(".nav-more");
    await page.click(row);
    await page.waitForFunction((t) => document.querySelector(".task-head h1")?.textContent === t, title);
  };
  const locationID = (url) => decodeURIComponent(url.split("#/task/")[1]);
  const button = (label) => (label === "Resume" ? page.click(`.task-actions button:text-is("${label}")`) : taskMenu(page, label));

  await page.goto(url);
  await ready(page);
  // A refresh of the list that a newer one overtakes waits for it: whoever
  // awaited the older finds what the newer list holds. A task just started
  // was otherwise "No such task" now and then. Drawn with the console's own
  // Desk, on a connection whose first list comes back after the second was
  // asked for.
  const overtaken = await page.evaluate(async () => {
    const { Desk } = await import("/desk.js");
    const lists = [];
    const conn = { has: () => false, onEvent: () => {}, onResult: () => {}, call: (method) => (method === "session.list" ? new Promise((resolve) => lists.push(resolve)) : Promise.resolve([])) };
    const desk = new Desk(conn);
    const older = desk.refresh();
    desk.refresh();
    let seen = null;
    older.then(() => (seen = desk.sessions.has("new")));
    lists[0]([]);
    await new Promise((r) => setTimeout(r, 0));
    const before = seen;
    lists[1]([{ id: "new" }]);
    await older;
    return { before, seen };
  });
  // Nothing before the newer list came back; then the new task.
  assert.deepStrictEqual(overtaken, { before: null, seen: true }, "an overtaken refresh did not wait for the newer list");
  let s = await settled("the seeded tasks", (s) => s.needs.length === 1 && folder(s, "receipts")?.tasks.length === 1);
  step(`seeded: ${JSON.stringify(s)}`);

  // Five more tasks in receipts, then one in console: console's folder, the
  // latest active, comes first, and receipts shows five of its six.
  for (let i = 1; i <= 5; i++) await start("receipts", `Receipt question ${i}`);
  await start("console", "Hello from the console");
  s = await settled("folders by activity", (s) => s.folders.map((f) => f.name).join() === "console,receipts" && folder(s, "receipts").tasks.length === 5);
  if (folder(s, "receipts").more !== "Show 1 more" || folder(s, "receipts").tasks[0] !== "Receipt question 5") await fail(`receipts: ${JSON.stringify(folder(s, "receipts"))}`);
  await screenshot(page, { path: `${out}/tasks-grouped.png` });
  await page.click('.folder:has(.name:text-is("receipts")) .nav-more');
  await settled("show more", (s) => folder(s, "receipts").tasks.length === 6 && !folder(s, "receipts").more);
  // A message in an older task makes its folder the latest active again.
  await openTask("Summarize what is in this folder");
  // The reply box keeps the focus while the message is on its way, so the
  // next message is typed straight in and no key lands on the page, where a
  // bare y or n answered the next request card. The page holds the message
  // back 400 ms, as a daemon further away would: the demo answers within a
  // frame, before the browser moves the focus off a disabled field.
  await page.evaluate(() => {
    const send = WebSocket.prototype.send;
    WebSocket.prototype.send = function (data) {
      if (typeof data === "string" && data.includes('"session.send"')) {
        WebSocket.prototype.send = send;
        setTimeout(() => send.call(this, data), 400);
        return;
      }
      return send.call(this, data);
    };
  });
  await page.fill("#reply", "Thanks");
  await page.keyboard.press("Enter");
  await page.waitForTimeout(200);
  assert.strictEqual(await page.evaluate(() => document.activeElement?.id || document.activeElement?.tagName), "reply", "the reply box lost the focus while the message was on its way");
  await idle();
  s = await settled("receipts first after a message", (s) => s.folders.map((f) => f.name).join() === "receipts,console" && folder(s, "receipts").tasks[0] === "Summarize what is in this folder");
  step("ordered by last activity");
  // Totals are requested through the real bridge after the reply and survive
  // reopening. The turn count also proves this is the indexed response.
  await openDetails(page);
  const totalsTurns = () => page.locator('[data-totals] .kv').filter({ has: page.locator('span:text-is("Turns")') }).textContent();
  await until("indexed totals after the reply", async () => (await totalsTurns()) === "Turns2");
  assert.ok(sent.of("session.totals").some((p) => p.id === locationID(page.url())), "the console never requested session.totals");
  const totalsBeforeReload = await page.locator('[data-totals]').textContent();
  await page.reload();
  await ready(page);
  await page.waitForSelector('.task[data-loaded]');
  await openDetails(page);
  assert.strictEqual(await page.locator('[data-totals]').textContent(), totalsBeforeReload, "reopening changed the indexed totals");
  await screenshot(page, { path: `${out}/tasks-indexed-totals.png` });


  // Rename from the heading: Escape keeps the name, Enter saves it.
  await page.click(".rename-btn");
  await page.fill(".title-input", "Not this");
  await page.press(".title-input", "Escape");
  if ((await page.textContent(".task-head h1")) !== "Summarize what is in this folder") await fail("Escape renamed the task");
  await page.click(".rename-btn");
  await page.fill(".title-input", "Receipts overview");
  await page.press(".title-input", "Enter");
  await settled("renamed in the sidebar", (s) => folder(s, "receipts").tasks[0] === "Receipts overview");
  if ((await page.textContent(".task-head h1")) !== "Receipts overview") await fail("heading not renamed");
  const renamed = sent.of("session.rename");
  assert.deepStrictEqual(renamed.map((r) => r.title), ["Receipts overview"], "Escape sent no rename");
  await screenshot(page, { path: `${out}/tasks-renamed.png` });
  step("renamed");

  // A task picked from the sidebar takes the focus to its message box,
  // ready for a word, and a word typed goes to that task. Coming back to a
  // kept task does the same, and a word not sent is kept.
  await page.fill("#reply", "Not sent yet");
  const replyFocused = () => page.waitForFunction(() => document.activeElement?.id === "reply", null, { timeout: 15000 });
  await openTask("Hello from the console");
  await replyFocused().catch((e) => fail(`focus not in the message box when switching to the console task: ${e.message}`));
  await screenshot(page, { path: `${out}/tasks-switch-focus.png` });
  await page.fill("#reply", "Still here");
  await page.keyboard.press("Enter");
  await idle();
  if (sent.of("session.send").at(-1)?.text !== "Still here") await fail(`the word typed on a switched task went somewhere else: ${JSON.stringify(sent.of("session.send").at(-1))}`);
  s = await settled("console first after the reply", (s) => s.folders.map((f) => f.name).join() === "console,receipts");
  if (!folder(s, "console").tasks.includes("Hello from the console")) await fail(`console: ${JSON.stringify(folder(s, "console"))}`);
  await openTask("Receipts overview");
  await replyFocused().catch((e) => fail(`focus not in the message box when coming back to the kept task: ${e.message}`));
  if ((await page.inputValue("#reply")) !== "Not sent yet") await fail("the word not sent was lost by the switch");
  await page.evaluate(() => (document.getElementById("reply").value = ""));
  await idle();
  step("the message box is focused on the task you switch to");

  // Archive: an open task is closed first; then it leaves its folder for
  // the archive, and Unarchive brings it back.
  if (await page.$('.task-actions .menu-item:text-is("Archive")')) await fail("an open task offers Archive");
  // The heading offers the one action for the state the task is in (nothing
  // for an idle open task: Stop shows only while it works) and a menu of the
  // rest.
  const headActions = () => page.$$eval(".task-actions > *", (els) => els.map((e) => (e.classList.contains("more") ? "menu" : e.textContent.trim())));
  const menuItems = () => page.$$eval(".task-actions .menu-item", (els) => els.map((e) => e.textContent.trim()));
  assert.deepStrictEqual(await headActions(), ["menu"], "an idle open task offers more than its menu");
  assert.deepStrictEqual(await menuItems(), ["Search", "Schedule…", "Close"]);
  await button("Close");
  await page.waitForSelector('.task-actions .menu-item:text-is("Archive")', { state: "attached" });
  assert.deepStrictEqual(await headActions(), ["Resume", "menu"], "a saved task offers its Resume and a menu");
  assert.deepStrictEqual(await menuItems(), ["Search", "Schedule…", "Archive", "Delete…"]);
  await button("Archive");
  s = await settled("archived", (s) => !folder(s, "receipts").tasks.includes("Receipts overview") && s.archived?.n === "1");
  if (!s.archived.tasks.includes("Receipts overview") || !(await page.$('.task-head .badge:text-is("archived")'))) await fail(`archive: ${JSON.stringify(s.archived)}`);
  assert.deepStrictEqual(sent.of("session.archive"), [{ id: renamed[0].id, archived: true }]);
  await screenshot(page, { path: `${out}/tasks-archived.png` });
  await page.reload();
  await ready(page);
  s = await settled("archived after reload", (s) => s.archived?.n === "1" && s.archived.tasks.includes("Receipts overview") && !folder(s, "receipts").tasks.includes("Receipts overview"));
  await button("Unarchive");
  s = await settled("unarchived", (s) => !s.archived && folder(s, "receipts").tasks.includes("Receipts overview"));
  assert.deepStrictEqual(sent.of("session.archive").map((a) => a.archived), [true, false]);
  step("archived and brought back");

  // Delete asks first; Cancel keeps the task, Delete removes it for good.
  await openTask("Receipt question 1");
  await button("Close");
  await page.waitForSelector('.task-actions .menu-item:text-is("Delete…")', { state: "attached" });
  await button("Delete…");
  await page.click('.delete-confirm button:text-is("Cancel")');
  if (await page.$(".delete-confirm")) await fail("Cancel left the question");
  assert.strictEqual(sent.of("session.delete").length, 0, "Cancel deleted");
  await button("Delete…");
  await screenshot(page, { path: `${out}/tasks-delete.png` });
  await page.click('.delete-confirm button:text-is("Delete")');
  await page.waitForFunction(() => location.hash === "#/");
  await settled("deleted", (s) => !folder(s, "receipts").tasks.includes("Receipt question 1"));
  assert.strictEqual(sent.of("session.delete").length, 1, "one delete");
  await page.reload();
  await ready(page);
  s = await settled("deleted after reload", (s) => folder(s, "receipts") && !folder(s, "receipts").tasks.includes("Receipt question 1") && folder(s, "receipts").tasks.includes("Receipts overview"));
  step("deleted");

  // A right-click on a conversation opens its menu: Close for an open task,
  // Archive and Delete for a saved one, each acting like the heading's.
  // Delete asks inside the menu; Cancel keeps the task.
  const sideMenu = () => page.$$eval(".side-menu .menu-item", (els) => els.map((e) => e.textContent.trim()));
  const rowID = (title) => page.$eval(`.sidebar .nav-task:has(.title span:text-is("${title}"))`, (el) => el.getAttribute("href").split("/").pop());
  const rightClick = async (title) => {
    await page.click(`.sidebar .nav-task:has(.title span:text-is("${title}"))`, { button: "right" });
    await page.waitForSelector(".side-menu");
  };
  await rightClick("Receipt question 5");
  assert.deepStrictEqual(await sideMenu(), ["Close"], "an open task's menu");
  await screenshot(page, { path: `${out}/tasks-context-menu.png` });
  // Escape closes the menu and puts the focus back on the row, even when a
  // redraw replaced the row while the menu was open.
  await page.evaluate(() => dispatchEvent(new HashChangeEvent("hashchange")));
  await page.keyboard.press("Escape");
  await page.waitForSelector(".side-menu", { state: "detached" });
  assert.strictEqual(await page.evaluate(() => document.activeElement?.classList.contains("nav-task")), true, "Escape left the focus off the row");
  const q5 = await rowID("Receipt question 5");
  const closes = sent.of("session.close").length;
  await rightClick("Receipt question 5");
  await page.click('.side-menu .menu-item:text-is("Close")');
  await page.waitForSelector(".side-menu", { state: "detached" });
  assert.strictEqual(sent.of("session.close").length, closes + 1, "Close from the menu sent nothing");
  assert.deepStrictEqual(sent.of("session.close").at(-1), { id: q5 });
  const archives = sent.of("session.archive").length;
  // The menu is built from the sidebar's task list, which shows the task
  // closed once the daemon has wound it down: on GitHub's slower runner a
  // right-click before then still found the task open and offered Close.
  // The menu is opened again (opening one closes the last) until the list
  // has caught up.
  let saved = [];
  for (const until = Date.now() + 10000; ; ) {
    await rightClick("Receipt question 5");
    saved = await sideMenu();
    if (!saved.includes("Close") || Date.now() > until) break;
    await page.waitForTimeout(100);
  }
  assert.deepStrictEqual(saved, ["Archive", "Delete\u2026"], "a saved task's menu");
  await page.click('.side-menu .menu-item:text-is("Archive")');
  // The archive folds itself when the open task is elsewhere; unfold it.
  await page.waitForSelector(".nav-group.archived .folder-head");
  if ((await page.$eval(".nav-group.archived .folder-head", (el) => el.getAttribute("aria-expanded"))) === "false") await page.click(".nav-group.archived .folder-head");
  s = await settled("archived from its menu", (s) => !folder(s, "receipts").tasks.includes("Receipt question 5") && s.archived?.tasks.includes("Receipt question 5"));
  assert.deepStrictEqual(sent.of("session.archive").slice(archives), [{ id: q5, archived: true }]);
  await rightClick("Receipt question 5");
  assert.deepStrictEqual(await sideMenu(), ["Unarchive", "Delete\u2026"], "an archived task's menu");
  await page.click('.side-menu .menu-item:text-is("Unarchive")');
  s = await settled("unarchived from its menu", (s) => !s.archived && folder(s, "receipts").tasks.includes("Receipt question 5"));
  assert.deepStrictEqual(sent.of("session.archive").slice(archives).map((a) => a.archived), [true, false]);
  const deletes = sent.of("session.delete").length;
  await rightClick("Receipt question 5");
  await page.click('.side-menu .menu-item:text-is("Delete\u2026")');
  await page.waitForSelector('.side-menu .menu-confirm');
  await screenshot(page, { path: `${out}/tasks-context-delete.png` });
  await page.click('.side-menu button:text-is("Cancel")');
  await page.waitForSelector(".side-menu", { state: "detached" });
  assert.strictEqual(sent.of("session.delete").length, deletes, "Cancel deleted");
  await rightClick("Receipt question 5");
  await page.click('.side-menu .menu-item:text-is("Delete\u2026")');
  await page.click('.side-menu button:text-is("Delete")');
  await page.waitForSelector(".side-menu", { state: "detached" });
  s = await settled("deleted from its menu", (s) => !folder(s, "receipts").tasks.includes("Receipt question 5"));
  assert.deepStrictEqual(sent.of("session.delete").slice(deletes), [{ id: q5 }]);
  step("a conversation's menu closes, archives and deletes it");

  // Limits (ADR 49, amended 2026-10-27): a task has none unless one is set
  // on its panel. Home offers none and sends none; the task's panel says
  // None in one line, adds a limit from a menu of the kinds not set, changes
  // one from its chip and removes it, each change replacing the task's
  // limits in one request; what cannot be a limit is said and not sent; a
  // reload reads them from the daemon again, and the conversation records
  // each change.
  assert.ok(sent.of("session.open").length >= 6 && sent.of("session.open").every((p) => !("limits" in p)), `a task started from Home sent limits: ${JSON.stringify(sent.of("session.open"))}`);
  await page.evaluate(() => (location.hash = "#/"));
  await page.waitForSelector("#new-task-options");
  await openOptions(page);
  assert.strictEqual(await page.$("#new-task-limits"), null, "Home offers Limits");
  assert.ok(!(await page.textContent("#new-task-options")).includes("limits"), "Home's options speak of limits");
  await page.click("#new-task-options > summary");
  await page.click(`button.chip[title="${repos.receipts}"]`);
  await page.fill("#task", "Run as long as it needs");
  await page.press("#task", "Control+Enter");
  await page.waitForFunction(() => location.hash.startsWith("#/task/"));
  await idle();
  const limited = sent.of("session.send").at(-1).id;
  if ("limits" in sent.of("session.open").at(-1)) await fail(`the task opened with limits: ${JSON.stringify(sent.of("session.open").at(-1))}`);
  await page.waitForSelector(".task-limits .limits-none");
  assert.strictEqual(await page.$(".reply-opts .limits-toggle"), null, "the reply box has a Limits tick");
  await screenshot(page, { path: `${out}/tasks-limits-none.png` });
  const chips = () => page.$$eval(".task-limits .limit-chip", (els) => els.map((el) => el.textContent.trim()));
  const limitsSent = () => sent.of("session.limits.set").map((p) => ({ ...p }));
  const addLimit = async (kind, text) => {
    await page.click(".task-limits .limit-add");
    await page.click(`.limit-menu button:has-text("${kind}")`);
    await page.waitForFunction(() => document.activeElement?.id === "limit-edit-input");
    await page.fill("#limit-edit-input", text);
    await page.press("#limit-edit-input", "Enter");
  };
  await addLimit("Tool calls", "40");
  await until("the tool-call limit set", async () => JSON.stringify(await chips()) === JSON.stringify(["Tool calls 40 a turn"]), chips);
  assert.deepStrictEqual(limitsSent(), [{ id: limited, limits: { tool_calls: 40 } }], "the first limit sent");
  assert.strictEqual(await page.$(".task-limits .limits-none"), null, "None stayed beside a limit");
  await addLimit("Time", "1h30m");
  await until("the time limit set", async () => (await chips()).join() === "Tool calls 40 a turn,Time 1h 30m a turn", chips);
  assert.deepStrictEqual(limitsSent().at(-1), { id: limited, limits: { tool_calls: 40, wall_ns: 5_400_000_000_000 } }, "the second limit sent with the first");
  // The menu offers only the kinds not set.
  await page.click(".task-limits .limit-add");
  const offered = await page.$$eval(".limit-menu button", (els) => els.map((el) => el.textContent));
  assert.ok(offered.length === 3 && !offered.some((t) => t.startsWith("Tool calls") || t.startsWith("Time")), `the menu offered ${offered}`);
  await page.click(".task-limits .limit-add");
  await screenshot(page, { path: `${out}/tasks-limits-set.png` });
  // The panel fits the column beside the conversation, chips and all.
  // Measured in one step in the page: $eval finds the element first and
  // reads it in a second step, between which a redraw of the panel (its
  // details arriving) can take it out of the page.
  const fits = () => page.evaluate(() => {
    const el = document.querySelector(".task-aside .task-limits");
    return el.scrollWidth <= el.clientWidth && el.getBoundingClientRect().right <= el.closest(".task-aside").getBoundingClientRect().right;
  });
  assert.ok(await fits(), "the limits panel is wider than its column");
  // A change from its chip: what is not a number is said and not sent, and
  // Escape leaves the limit as it was.
  await page.click('.limit-chip[data-limit="tool_calls"] .limit-value');
  assert.strictEqual(await page.inputValue("#limit-edit-input"), "40", "the editor did not start from the limit");
  assert.ok(await fits(), "the limit's editor is wider than its column");
  await page.fill("#limit-edit-input", "lots");
  await page.press("#limit-edit-input", "Enter");
  await page.waitForSelector(".toast:has-text('whole number')");
  assert.strictEqual(limitsSent().length, 2, "a limit that is not a number was sent");
  await page.press("#limit-edit-input", "Escape");
  await until("the editor closed", async () => !(await page.$("#limit-edit-input")) && (await chips()).length === 2, chips);
  await page.click('.limit-chip[data-limit="tool_calls"] .limit-value');
  await page.fill("#limit-edit-input", "20");
  await page.click('.limit-editor button:text-is("Set")');
  await until("the limit lowered", async () => (await chips()).join() === "Tool calls 20 a turn,Time 1h 30m a turn", chips);
  assert.deepStrictEqual(limitsSent().at(-1), { id: limited, limits: { tool_calls: 20, wall_ns: 5_400_000_000_000 } }, "the change sent");
  await page.click('.limit-chip[data-limit="wall_ns"] .limit-remove');
  await until("the time limit removed", async () => (await chips()).join() === "Tool calls 20 a turn", chips);
  assert.deepStrictEqual(limitsSent().at(-1), { id: limited, limits: { tool_calls: 20 } }, "the removal sent");
  await page.reload();
  await ready(page);
  await openTask("Run as long as it needs");
  await until("the limits read from the daemon after a reload", async () => (await chips()).join() === "Tool calls 20 a turn", chips);
  // Each change is a line in the conversation, read back from the log.
  const limitsLines = () => page.$eval(".transcript", (el) => (el.textContent.match(/Limits: [^\n]*?a turn/g) || []).join(" | "));
  const want = "Limits: tool calls 40 a turn | Limits: tool calls 40, time 1h 30m a turn | Limits: tool calls 20, time 1h 30m a turn | Limits: tool calls 20 a turn";
  await until("the changes in the conversation", async () => (await limitsLines()) === want, limitsLines);
  await page.click('.limit-chip[data-limit="tool_calls"] .limit-remove');
  await page.waitForSelector(".task-limits .limits-none");
  assert.deepStrictEqual(limitsSent().at(-1), { id: limited, limits: {} }, "removing the last limit sent none");
  step("a task's limits added, changed and removed on its panel, none from Home");

  // Only the task list scrolls: Settings stays in view beside a list longer
  // than the window, and a redraw keeps the list's place. The sidebar names
  // no model, which said nothing about a task on another host.
  await page.setViewportSize({ width: 1440, height: 520 });
  const frame = () =>
    page.evaluate(() => {
      const list = document.querySelector(".nav-tasks"), side = document.querySelector("#sidebar");
      const bottom = (sel) => document.querySelector(sel).getBoundingClientRect().bottom;
      return { scrolls: list.scrollHeight > list.clientHeight, sideOverflow: side.scrollHeight - side.clientHeight, links: bottom(".nav-links"), model: !!document.querySelector(".model-line"), height: innerHeight, top: list.scrollTop };
    });
  const long = await frame();
  assert.ok(long.scrolls, `the task list does not scroll: ${JSON.stringify(long)}`);
  assert.ok(long.sideOverflow <= 0 && long.links <= long.height, `the places scrolled away: ${JSON.stringify(long)}`);
  assert.ok(!long.model, "the sidebar still names a model");
  await page.evaluate(() => (document.querySelector(".nav-tasks").scrollTop = 60));
  await page.evaluate(() => dispatchEvent(new HashChangeEvent("hashchange")));
  assert.strictEqual((await frame()).top, 60, "a redraw moved the task list");
  await page.setViewportSize({ width: 1440, height: 1000 });
  step("only the task list scrolls in the sidebar");
  // A folded folder stays folded across a reload, in this browser.
  await page.click('.folder-head:has(.name:text-is("console"))');
  await settled("folded", (s) => !folder(s, "console").open && folder(s, "console").tasks.length === 0);
  await page.reload();
  await ready(page);
  await settled("folded after reload", (s) => folder(s, "console") && !folder(s, "console").open);
  await page.click('.folder-head:has(.name:text-is("console"))');
  await settled("unfolded", (s) => folder(s, "console").open && folder(s, "console").tasks.length === 1);
  // A search shows its matches in every folder, the archive included.
  // It is typed key by key, as a person types: the sidebar is drawn again
  // on each key, and the field keeps its focus and caret through that (each
  // key used to land before the last, and Home took the focus).
  await page.click('.sidebar-top button[aria-label="Search"]');
  await page.keyboard.type("question 2", { delay: 15 });
  await settled("search", (s) => s.folders.length === 1 && folder(s, "receipts").tasks.join() === "Receipt question 2");
  assert.strictEqual(await page.$eval(".search input", (el) => el.value), "question 2", "the search did not read as typed");
  assert.ok(await page.$eval(".search input", (el) => el === document.activeElement), "the search lost the focus while typing");
  await screenshot(page, { path: `${out}/tasks-search.png` });

  // A saved task with eight driver runs opens at the latest one. Older
  // runs are previews until expanded, and both directions retain fixed ends.
  // Escape clears the search and closes it.
  await page.keyboard.press("Escape");
  await page.waitForSelector(".search input", { state: "detached" });
  const sessions = path.join(path.dirname(path.dirname(consoleRepo)), "data", "sessions");
  const sample = fs.readdirSync(sessions).filter((f) => f.endsWith(".jsonl")).flatMap((f) => fs.readFileSync(path.join(sessions, f), "utf8").trim().split("\n").map(JSON.parse)).find((e) => e.kind === "session.start");
  const historyID = "browser-run-history", history = [], boundaries = [];
  const record = (kind, payload) => history.push({ seq: history.length + 1, ts: new Date(Date.UTC(2026, 9, 14, 12, 0, history.length)).toISOString(), session: historyID, kind, payload });
  record("session.start", { ...sample.payload, repo: consoleRepo });
  record("session.title", { title: "History paging" });
  for (let n = 1; n <= 8; n++) {
    boundaries.push(history.length + 1);
    record("run.state", { task: `History request ${n}`, status: "running", turns: 0, max_turns: 1 });
    record("run.turn", { number: 1 });
    record("user.msg", { text: `Run task:\nHistory request ${n}\n\nThis is turn 1.` });
    if (n >= 7) {
      record("session.model", { model: n === 7 ? "historic-only" : "demo", ...(n === 8 ? { name: "control" } : {}) });
      for (let j = 0; j < 550; j++) record("guard.decision", { prim: "fs-read", origin: "model", decision: "allow" });
    }
    record("llm.resp", { content: `Final reply ${n} <script>not markup</script>`, usage: { prompt_tokens: 100, cached_tokens: 50, cost: 0.01 } });
    record("turn.end", { outcome: "completed" });
    record("run.state", { task: `History request ${n}`, status: "completed", turns: 1, max_turns: 1 });
  }
  fs.writeFileSync(path.join(sessions, `${historyID}.jsonl`), history.map((e) => JSON.stringify(e)).join("\n") + "\n", { mode: 0o600 });
  await page.reload(); await ready(page);
  const begin = sent.of("log.read").length;
  await page.evaluate((id) => location.hash = `#/task/${id}`, historyID);
  // The previous task still has data-loaded until hashchange runs.
  await page.locator(".task[data-loaded] .task-head h1").filter({ hasText: /^History paging$/ }).waitFor();
  assert.deepStrictEqual(await page.locator('.transcript > .turn.user .you-text').allTextContents(), ["History request 8"], "the initial conversation includes an earlier run");
  const initialReads = sent.of("log.read").slice(begin);
  assert.ok(initialReads[0].latest_run && initialReads.slice(1).every((p) => p.after >= boundaries[7]), "initial log pages started before the latest run");
  await openDetails(page);
  assert.ok((await page.locator('[data-totals]').textContent()).includes("Turns8Runs8"), "whole-task totals were narrowed to the latest run");
  const beforeOlder = sent.of("log.read").length;
  await page.click('button.earlier-runs');
  await page.waitForSelector('.earlier-run');
  assert.strictEqual(await page.locator('.earlier-run').count(), 5, "one page of earlier previews");
  assert.strictEqual(sent.of("log.read").length, beforeOlder, "fetching previews fetched their transcripts");
  assert.ok((await page.locator('.earlier-run').last().textContent()).includes("Final reply 7 <script>not markup</script>"), "the collapsed run lost its last reply");
  const newestOld = page.locator('.earlier-run').last();
  await newestOld.locator(':scope > summary').click();
  await newestOld.locator('.run-transcript .you-text').waitFor();
  assert.strictEqual(await newestOld.locator('.run-transcript .you-text').textContent(), "History request 7", "expansion loaded the wrong range");
  const historicalReads = sent.of("log.read").slice(beforeOlder);
  assert.ok(historicalReads.length >= 2 && historicalReads.every((p) => p.after >= boundaries[6] - 1 && p.through === boundaries[7] - 1), "older pagination escaped its run");
  assert.strictEqual(await newestOld.locator('script').count(), 0, "a reply preview became markup");
  await newestOld.locator(':scope > summary').click();
  const closedReads = sent.of("log.read").length;
  await newestOld.locator(':scope > summary').click();
  await page.waitForTimeout(50);
  assert.strictEqual(sent.of("log.read").length, closedReads, "reopening reread a loaded run");
  await page.click('button.earlier-runs');
  await until("all earlier runs", async () => await page.locator('.earlier-run').count() === 7);
  assert.strictEqual(await page.isVisible('button.earlier-runs'), false, "the start still offers more runs");
  await screenshot(page, { path: `${out}/tasks-earlier-runs.png` });
  // Resuming establishes a latest-run subscription, then a new message is
  // delivered once while older run panels remain independent.
  await button("Resume");
  await page.waitForSelector('.task[data-loaded]');
  assert.strictEqual(sent.of("session.subscribe").at(-1).latest_run, true, "resume subscribed from the beginning");
  await page.fill('#reply', "Thanks"); await page.press('#reply', 'Enter'); await idle();
  await until("live reply after latest-run load", async () => (await page.locator('.transcript > .turn.agent').last().textContent()).includes("Glad that helps"));
  assert.strictEqual(await page.locator('.transcript > .turn.user .you-text').count(), 2, "live delivery lost or duplicated a user message");
  await page.reload(); await ready(page); await page.waitForSelector('.task[data-loaded]');
  assert.strictEqual(await page.locator('.transcript > .turn.user .you-text').count(), 2, "reopening lost the human follow-up to the latest run");
  step("latest run, lazy earlier pages, fixed ranges and live delivery");

  // The reload above cleared the search; show the same list in the phone drawer.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.click("#menu");
  await page.waitForSelector(".shell.menu-open");
  await page.waitForFunction(() => document.getAnimations().every((a) => a.playState === "finished"));
  await screenshot(page, { path: `${out}/tasks-phone.png` });
  await page.click("#scrim", { position: { x: 380, y: 100 } });
  await page.click("button.earlier-runs");
  await until("phone previews", async () => await page.locator('.earlier-run').count() === 5);
  const phoneRun = page.locator('.earlier-run').last();
  await phoneRun.locator(':scope > summary').click();
  await phoneRun.locator('.run-transcript .you-text').waitFor();
  assert.strictEqual(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth), false, "earlier run history scrolls the phone sideways");
  await screenshot(page, { path: `${out}/tasks-earlier-runs-phone.png` });

  // A saved task's reply box works: Send resumes the task, and the message
  // goes once it is open, in that order; the Resume button stays too.
  await page.setViewportSize({ width: 1440, height: 1000 });
  await button("Close");
  await page.waitForSelector('.task-actions button:text-is("Resume")');
  assert.ok(await page.isEnabled("#reply"), "a saved task's reply box is disabled");
  assert.ok((await page.getAttribute("#reply", "placeholder")).includes("Reply to resume"), await page.getAttribute("#reply", "placeholder"));
  const mark = sent.length;
  await page.fill("#reply", "One more thing");
  await page.press("#reply", "Enter");
  await until("the message sent after the resume", async () => sent.slice(mark).some((r) => r.method === "session.send"));
  assert.deepStrictEqual(sent.slice(mark).map((r) => r.method).filter((m) => m === "session.resume" || m === "session.send"), ["session.resume", "session.send"], "the message did not follow the resume");
  assert.strictEqual(sent.slice(mark).find((r) => r.method === "session.send").params.text, "One more thing");
  await until("the resumed task answered", async () => (await page.locator(".transcript > .turn.user .you-text").count()) === 3);
  // The policy files are edited in an idle task: the reply arrives before
  // its turn ends, and an edit asked for meanwhile is refused.
  await idle();
  await screenshot(page, { path: `${out}/tasks-saved-reply.png` });
  step("a saved task is answered from its own reply box");

  // The policy editor looks like the rest of the console (its buttons are
  // buttons of the house's style), and reloading the file, which throws a
  // draft away, asks first when there is one.
  await openDetails(page);
  await page.click(".links button:text-is('Policy')");
  // The file's text comes before the read, a turn of the task's, has ended.
  // The editor shown then had buttons that were refused, so it waits.
  endsHeld = [];
  await page.click("button:text-is('Edit shared bindings')");
  await until("the read's end to be held", async () => endsHeld.length > 0);
  await page.waitForTimeout(300);
  assert.strictEqual(await page.locator("#policy-content").count(), 0, "the editor is offered while its file's read still holds the task");
  const ends = endsHeld;
  endsHeld = null;
  ends.forEach(toPage);
  await page.waitForSelector("#policy-content");
  const plain = await page.$$eval(".inspector-view button", (bs) => bs.filter((b) => !b.classList.contains("btn")).map((b) => b.textContent));
  assert.deepStrictEqual(plain, [], `buttons outside the house style: ${plain}`);
  const original = await page.inputValue("#policy-content");
  const reads = sent.of("session.policy.read").length;
  await page.click("button:text-is('Reload file and discard edits')");
  await until("an unedited draft reloads at once", async () => sent.of("session.policy.read").length === reads + 1);
  await page.waitForFunction(() => document.querySelector("#policy-content") && !document.querySelector(".inspector-view").textContent.includes("Reading policy through the guard"));
  await page.fill("#policy-content", original + "\n# a long edit");
  await page.click("button:text-is('Reload file and discard edits')");
  await page.waitForSelector(".inspector-view .callout[role=alert] button:text-is('Keep editing')");
  assert.strictEqual(sent.of("session.policy.read").length, reads + 1, "an edited draft was discarded without asking");
  await page.click("button:text-is('Keep editing')");
  assert.strictEqual(await page.inputValue("#policy-content"), original + "\n# a long edit", "Keep editing lost the draft");
  await page.click("button:text-is('Reload file and discard edits')");
  await page.click(".callout[role=alert] button:text-is('Discard edits')");
  await until("the file read again after the confirm", async () => sent.of("session.policy.read").length === reads + 2);
  await page.waitForFunction(() => document.querySelector("#policy-content") && !document.querySelector(".inspector-view").textContent.includes("Reading policy through the guard"));
  assert.strictEqual(await page.inputValue("#policy-content"), original, "the draft was not replaced by the file");
  await screenshot(page, { path: `${out}/tasks-policy.png` });
  step("the policy editor asks before discarding a draft");

  // Review and save asks with a diff in the conversation, which the editor
  // hid: the conversation is shown with the question, and once it is
  // answered the editor comes back saying the policy was saved. Answering
  // it from the conversation used to drop the editor and its result.
  const draft = original + "\n# saved by the tasks check\n";
  await page.fill("#policy-content", draft);
  const writes = sent.of("session.policy.write").length;
  await page.click("button:text-is('Review and save')");
  await until("the save was asked for", async () => sent.of("session.policy.write").length === writes + 1);
  assert.strictEqual(sent.of("session.policy.write").at(-1).content, draft, "the save sent another text");
  await page.waitForSelector('.ask-card button:text-is("Allow once")', { state: "visible" });
  assert.ok(await page.isHidden(".inspector-view"), "the editor still covers the question");
  await page.click('.ask-card button:text-is("Allow once")');
  await page.waitForFunction(() => !document.querySelector(".inspector-view")?.hidden && document.querySelector(".inspector-view").textContent.includes("Policy saved"), null, { timeout: 15000 });
  await screenshot(page, { path: `${out}/tasks-policy-saved.png` });
  step("a policy save is answered in the conversation and the editor says it was saved");

  // A new task is named by the model from its first message (ADR 39,
  // amended 2026-10-23): the sidebar and the heading show the model's short
  // title, not the message cut down, and a person's rename still wins.
  const longFirst = "hey, so the login page keeps sending me back to / after I sign in, can you look at it and fix whatever is wrong please";
  await start("console", longFirst);
  s = await settled("the model's title in the sidebar", (s) => folder(s, "console")?.tasks[0] === "Fix login redirect");
  await page.waitForFunction(() => document.querySelector(".task-head h1")?.textContent === "Fix login redirect", null, { timeout: 15000 });
  assert.ok(!s.folders.flatMap((f) => f.tasks).some((t) => t.startsWith("hey, so the login page")), `the first message is still a title: ${JSON.stringify(s)}`);
  await screenshot(page, { path: `${out}/tasks-model-title.png` });
  await page.click(".rename-btn");
  await page.fill(".title-input", "Login bug");
  await page.press(".title-input", "Enter");
  await settled("the person's rename over the model's title", (s) => folder(s, "console")?.tasks[0] === "Login bug");
  assert.strictEqual(await page.textContent(".task-head h1"), "Login bug");
  step("the model titled a new task from its first message, and a rename replaced it");

  // ---------- keyboard shortcuts ----------
  // They work from the message box, where none of them types: ⌥⌘↓ (here
  // Ctrl+Alt+↓, as away from a Mac) opens the next task in the sidebar's
  // order, ⌥⇧⌘↓ the next that needs you, ⌘/ puts the focus back in the
  // message box, and ⌘. stops what the task shown is doing.
  const links = (scope) => page.$$eval(`#sidebar ${scope} a.nav-task[href]:not(.search-row)`, (as) => as.map((a) => ({ href: a.getAttribute("href"), current: a.getAttribute("aria-current") === "page" })));
  const after = (list) => list[(list.findIndex((l) => l.current) + 1) % list.length].href;
  await page.focus("#reply");
  await page.fill("#reply", "typed here");
  const expected = after(await links(".nav-tasks"));
  await page.keyboard.press("Control+Alt+ArrowDown");
  await page.waitForFunction((h) => location.hash === h, expected);
  // The task shown is drawn once its conversation is read, after the address
  // changed: its message box is empty, and the one typed in kept its draft.
  await page.waitForFunction(() => document.querySelector(".task-head h1")?.textContent !== "Login bug" && document.getElementById("reply")?.value === "", null, { timeout: 15000 }).catch(() => fail("the next task's message box got what was typed in the last one"));
  const waiting = await links(".needs-you");
  assert.strictEqual(waiting.length, 1, `the sidebar's Needs you: ${JSON.stringify(waiting)}`);
  await page.keyboard.press("Control+Alt+Shift+ArrowDown");
  await page.waitForFunction((h) => location.hash === h, waiting[0].href);
  await page.waitForSelector(".ask-card");
  const asking = locationID(page.url());
  await page.evaluate(() => document.activeElement?.blur());
  await page.keyboard.press("Control+/");
  assert.strictEqual(await page.evaluate(() => document.activeElement?.id), "reply", "⌘/ did not put the focus in the message box");
  assert.strictEqual(await page.getAttribute(".task-actions button:has-text('Stop')", "title"), "Stop (⌘.)", "Stop does not say its shortcut");
  const aborts = sent.of("session.abort").length;
  await page.keyboard.press("Control+.");
  await until("the stop asked for", async () => sent.of("session.abort").length === aborts + 1);
  assert.deepStrictEqual(sent.of("session.abort").at(-1), { id: asking }, "⌘. stopped another task");
  await page.waitForSelector(".ask-card", { state: "detached", timeout: 15000 });
  await idle();
  await settled("nothing needs you once it stopped", (s) => s.needs.length === 0);
  await page.keyboard.press("Control+Alt+Shift+ArrowDown");
  await page.waitForSelector(".toast:has-text('Nothing needs you.')");
  step("the shortcuts open the next task and the next that needs you, focus the message box and stop");

  // ---------- spend across tasks, on Home ----------
  // Home adds every task's spend up for today and the last seven days by
  // this browser's clock (spend.read). Priced replies are added to a closed
  // task's log, oldest first as a log is written: ten days ago (outside the
  // week), three days ago and now. The demo's own replies are unpriced, so
  // both figures are lower bounds.
  await openTask("Login bug");
  await button("Close");
  await page.waitForSelector('.task-actions button:text-is("Resume")');
  const priced = locationID(page.url());
  const logPath = path.join(consoleRepo, "../../data/sessions", `${priced}.jsonl`);
  let seq = fs.readFileSync(logPath, "utf8").trim().split("\n").map(JSON.parse).at(-1).seq;
  for (const [days, cost] of [[10, 7], [3, 1.25], [0, 0.5]])
    fs.appendFileSync(logPath, JSON.stringify({ session: priced, seq: ++seq, ts: new Date(Date.now() - days * 86400000).toISOString(), kind: "llm.resp", payload: { content: "priced", usage: { cost } } }) + "\n");
  await page.reload();
  await ready(page);
  await page.evaluate(() => (location.hash = "#/"));
  await page.waitForSelector("#home-spend [data-spend=week]", { timeout: 15000 });
  const since = await page.evaluate(() => {
    const d = new Date();
    d.setHours(0, 0, 0, 0);
    d.setDate(d.getDate() - 6);
    return d.toISOString();
  });
  assert.deepStrictEqual(sent.of("spend.read").at(-1), { since }, "Home asked for another week");
  assert.strictEqual(await page.textContent("#home-spend [data-spend=today]"), "at least $0.500", "today's spend");
  assert.strictEqual(await page.textContent("#home-spend [data-spend=week]"), "at least $1.75", "the last seven days' spend");
  await screenshot(page, { path: `${out}/tasks-home-spend.png` });
  step("Home adds up today's spend and the last seven days'");
});
