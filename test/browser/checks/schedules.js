// The Schedules page (ADR 53) lists the tasks that start by themselves, and acts
// on them: New schedule goes to Home's Schedule dialog, a row's Pause and
// Resume send schedule.pause, Run now sends schedule.run and the row then
// counts the run and says how it ended, and Schedule… opens the dialog, whose
// Scheme editor only ever colours text. With none left, the page says how to
// start one. It never asks for the workflows that watched a source, which are
// gone (ADR 53, amended 2026-12-19).
const assert = require("assert");
const { out, requests, until, ready, desk, check } = require("../lib");

check(async () => {
  const { url, repo, page } = await desk({ args: ["-pace=0"], timezoneId: "Pacific/Honolulu" });
  const sent = requests(page);
  const step = (m) => console.log("step:", m);
  const row = () => page.textContent(".schedules-row");
  await page.goto(url); await ready(page);

  // Empty, reached from the sidebar, and saying how a schedule starts.
  // The page's old address, in a bookmark, still opens it.
  await page.evaluate(() => (location.hash = "#/workflows"));
  await page.waitForSelector("h1:text-is('Schedules')");
  await page.evaluate(() => (location.hash = "#/"));
  await page.click('.nav-link[href="#/schedules"]:has-text("Schedules")');
  await page.waitForSelector(".schedules-list .empty-note");
  const empty = await page.textContent(".schedules-list");
  assert.ok(empty.includes("No schedules yet") && empty.includes("starts from Home"), `the empty page does not say how to start one: ${empty}`);
  assert.ok(!/pull request|email|command/i.test(empty), `the empty page offers what is gone: ${empty}`);
  assert.strictEqual(await page.locator("#new-watcher").count(), 0, "the page still offers Watch for events");
  step("an empty page says a schedule starts from Home");

  // New schedule goes to Home's Schedule dialog, by way of a folder.
  await page.click("#new-schedule");
  await page.waitForSelector('.add-folder [role=alert]:has-text("Choose a folder first.")', { timeout: 3000 });
  await page.fill("#add-path", repo);
  await page.click('button:text-is("Add this folder")');
  await page.waitForSelector("dialog.schedule-dialog[open] #schedule-message");
  assert.strictEqual(await page.evaluate(() => location.hash), "#/", "New schedule did not go to Home");
  await page.fill("#schedule-message", "Describe the folder");
  await page.fill("#schedule-from", "2099-10-16T00:00");
  await page.fill(".schedule-time", "15:00");
  await page.fill("#schedule-day-cost", "5");
  await page.waitForFunction(() => document.querySelector(".schedule-form [role=status]")?.textContent.includes("2099"));
  await page.click(".schedule-form button[type=submit]");
  await page.waitForSelector(".task[data-loaded]");
  const id = await page.evaluate(() => location.hash.split("/")[2]);
  assert.strictEqual(sent.of("schedule.set").at(-1).id, id, "the schedule was not set on the task it opened");
  step("New schedule made one through Home's Schedule dialog");

  // Listed, with when it runs next and the day's limit.
  await page.evaluate(() => (location.hash = "#/schedules"));
  await page.waitForSelector(".schedules-row");
  let text = await row();
  assert.ok(text.includes("Describe the folder") && text.includes("15:00") && text.includes("Next:") && text.includes("up to $5.00 a day"), `the row does not say the schedule: ${text}`);
  assert.strictEqual(await page.getAttribute(".schedules-row", "data-id"), id);
  await page.screenshot({ path: `${out}/schedules-list.png` });

  // Pause and Resume send schedule.pause for this task, and the row follows.
  await page.click('.schedules-row button:text-is("Pause schedule")');
  await until("paused", async () => (await row()).includes("Paused"), row);
  assert.deepStrictEqual(sent.of("schedule.pause").at(-1), { id, paused: true });
  await page.click('.schedules-row button:text-is("Resume schedule")');
  await until("resumed", async () => (await row()).includes("Next:"), row);
  assert.deepStrictEqual(sent.of("schedule.pause").at(-1), { id, paused: false });
  step("Pause and Resume send schedule.pause, and the row says so");

  // Run now sends schedule.run, and the row counts the run and its end.
  await page.click('.schedules-row button:text-is("Run now")');
  await until("run-now request", () => sent.of("schedule.run").some((p) => p.id === id));
  await until("the run counted", async () => (await row()).includes("Today: 1 run") && (await row()).includes("Last: Finished (Run now)"), row);
  text = await row();
  assert.ok(text.includes("of $5.00 a day"), `the row does not say the day's limit beside the run: ${text}`);
  step("Run now sends schedule.run, and the row counts the run and how it ended");

  // Schedule… opens the dialog. Its Scheme editor keeps each draft, colours
  // the text without making markup of it, follows the textarea's scroll and
  // indents with Tab.
  await page.click('.schedules-row button:text-is("Schedule…")');
  await page.waitForSelector("dialog.schedule-dialog[open]");
  await page.click(".schedule-edit > summary");
  await page.selectOption("#schedule-run-kind", "scheme");
  const program = '; A program, with a string that must stay text.\n(define answer 40)\n(display "<img src=x onerror=alert(1)>")\n(+ answer 2)';
  await page.fill("#schedule-program", program);
  await page.selectOption("#schedule-run-kind", "message");
  assert.strictEqual(await page.inputValue("#schedule-message"), "Describe the folder", "switching run types lost the message");
  await page.selectOption("#schedule-run-kind", "scheme");
  assert.strictEqual(await page.inputValue("#schedule-program"), program, "switching back lost the Scheme draft");
  assert.strictEqual(await page.locator(".scheme-highlight").textContent(), program + "\n");
  for (const kind of ["keyword", "comment", "string", "literal"]) assert.ok(await page.locator(`.scheme-${kind}`).count(), `Scheme ${kind}s are not highlighted`);
  assert.strictEqual(await page.locator(".run-editor img").count(), 0, "Scheme source became markup");
  const colours = await page.locator(".scheme-highlight").evaluate((pre) => [".scheme-keyword", ".scheme-string", ".scheme-comment"].map((selector) => getComputedStyle(pre.querySelector(selector)).color));
  assert.strictEqual(new Set(colours).size, 3, "Scheme token colours are indistinguishable");
  const longProgram = Array.from({ length: 60 }, (_, i) => `; ${i} ${"scrolling text ".repeat(30)}`).join("\n") + "\n(+ 20 22)";
  await page.fill("#schedule-program", longProgram);
  const scrolling = await page.locator("#schedule-program").evaluate((input) => {
    input.scrollTop = 120; input.scrollLeft = 160;
    input.dispatchEvent(new Event("scroll"));
    const paint = input.parentElement.querySelector("pre");
    return [input.scrollTop, paint.scrollTop, input.scrollLeft, paint.scrollLeft];
  });
  assert.ok(scrolling[0] > 0 && scrolling[2] > 0, "the editor did not scroll in both directions");
  assert.deepStrictEqual([scrolling[0], scrolling[2]], [scrolling[1], scrolling[3]], "highlighting moved away from the editable source");
  await page.fill("#schedule-program", program);
  await page.click("#schedule-program");
  await page.keyboard.press("ControlOrMeta+End");
  await page.keyboard.press("Tab");
  assert.strictEqual(await page.inputValue("#schedule-program"), program + "  ", "Tab did not indent the source");
  await page.locator(".run-editor").screenshot({ path: `${out}/schedules-scheme.png` });
  step("the Schedule dialog's Scheme editor keeps drafts, colours text only, scrolls with it and indents");

  // Removed there, the page says how to start one again.
  await page.click('button:text-is("Remove schedule")');
  await page.click('button:text-is("Remove schedule")');
  await until("removed", () => sent.of("schedule.set").some((p) => p.id === id && p.remove));
  await page.click('button[aria-label="Close schedule"]');
  await until("the page empty again", async () => (await page.textContent(".schedules-list")).includes("No schedules yet"), () => page.textContent(".schedules-list"));
  step("removed, and the page says how to start one");

  // Nothing asked for what was removed.
  for (const method of ["workflow.list", "workflow.read", "workflow.write", "outbox.list", "outbox.decide"]) assert.strictEqual(sent.of(method).length, 0, `the console asked for ${method}`);

  await page.setViewportSize({ width: 390, height: 844 });
  assert.strictEqual(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "the page overflows a phone");
  await page.screenshot({ path: `${out}/schedules-phone.png` });
  console.log("tasks on the Schedules page: made, listed, paused, resumed, run now, edited in Scheme and removed");
});
