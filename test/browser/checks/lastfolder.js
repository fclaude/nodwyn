// The composer starts a task in the folder picked last: a pick on Home, or
// from Workspaces' "New task here", is what a fresh tab and a reload of
// this browser start in, not the first folder on the list again. And it
// survives an app restart, whose window gets a console on a new port — an
// origin this browser has never seen — so the pick that carries over there
// is the daemon's, not any browser's.
const assert = require("assert");
const { out, start, line, tempDir, watch, requests, until, step, ready, desk, check } = require("../lib");

check(async () => {
  // One root for both runs, as an app restart reuses its setup.
  const root = tempDir("nodwyn-demo-");
  const { demo, url, repo: consoleRepo, ctx, page } = await desk({ args: ["-seed", "-pace=0", "-dir", root], viewport: { width: 1440, height: 900 } });
  const receipts = consoleRepo.replace(/\/console$/, "/receipts");
  // A pick reaches the daemon before the page is reloaded or closed: one in
  // flight then is lost, and the restarted window started in the folder
  // picked before it.
  const picks = requests(page);
  const kept = () => until("the pick kept", async () => picks.of("workspace.active").length > 0 && picks.settled("workspace.active"));
  const pressed = () => page.$eval("#work-in button.chip[aria-pressed=true]", (b) => b.title);
  const home = async () => {
    await ready(page);
    await page.waitForSelector("#work-in button.chip[aria-pressed=true]");
  };
  const pick = async (folder) => {
    await page.click(`#work-in button.chip[title="${folder}"]`);
    await page.waitForFunction((f) => document.querySelector("#work-in button.chip[aria-pressed=true]").title === f, folder);
  };

  await page.goto(url);
  await home();
  // The seed's last active folder comes first, as before any pick.
  assert.strictEqual(await pressed(), consoleRepo, "the composer did not start in the first folder offered");
  step("starts in the first folder offered");

  // A redraw that keeps the composer (a sidebar folder folded) used to leave
  // the chips with that redraw's context, so a pick after it changed only
  // where the task would start: the chips kept the old folder. The chips are
  // the one folder control: the ask bar has no second one to disagree.
  await page.click("#sidebar button.folder-head");
  await page.click(`#work-in button.chip[title="${receipts}"]`);
  await until("the picked chip pressed", async () => (await pressed()) === receipts);
  assert.strictEqual(await page.locator('.ask-bar button[title^="/"]').count(), 0, "the ask bar carries a folder control of its own");
  assert.strictEqual(await page.evaluate(() => document.activeElement?.title), receipts, "the chip picked lost the focus");
  await page.click("#sidebar button.folder-head");
  step("a pick after a redraw that kept the composer moves the chips");

  // A pick on Home replaces the remembered one with the newer pick.
  await pick(consoleRepo);
  await kept();
  await page.reload();
  await home();
  assert.strictEqual(await pressed(), consoleRepo, "the folder picked last on Home did not survive a reload");
  step("a pick on Home sticks across a reload");

  // "New task here" on Workspaces picks the other folder, and a reload of
  // this browser starts there, not in the first folder again.
  await page.evaluate(() => (location.hash = "#/workspaces"));
  await page.click(`.ws-row:has(span.mono[title="${receipts}"]) button:text-is("New task here")`);
  await page.waitForSelector("#work-in button.chip[aria-pressed=true]");
  assert.strictEqual(await pressed(), receipts, "New task here did not pick its folder");
  await kept();
  await page.reload();
  await home();
  assert.strictEqual(await pressed(), receipts, "the folder New task here picked did not survive a reload");
  step("New task here sticks across a reload");

  // A browser that denies storage — cookies blocked, a strict webview —
  // must still draw: the pick lives in this tab, and every other read of
  // localStorage in the console is guarded. Before the guards, the
  // sidebar's read of the last pick threw inside every draw and the console
  // showed its fault page for good, and a pick threw before the daemon
  // heard it.
  const denied = watch(await ctx.newPage());
  await denied.addInitScript(() => {
    const deny = () => {
      throw new Error("storage denied");
    };
    Storage.prototype.getItem = deny;
    Storage.prototype.setItem = deny;
    Storage.prototype.removeItem = deny;
  });
  const deniedPicks = requests(denied);
  // A fresh launch ticket: the URL's was spent by the first page, and a
  // browser that denies storage cannot read the session that page kept.
  demo.stdin.write("\n");
  const [ticket] = await line(demo, /TICKET (\S+)/);
  await denied.goto(`${url.split("#")[0]}#ticket=${ticket}`);
  await ready(denied);
  await denied.waitForSelector("#work-in button.chip[aria-pressed=true]");
  assert.strictEqual(await denied.locator("#fault").count(), 0, "a browser that denies storage got the fault page");
  step("a browser that denies storage still draws Home");
  await denied.click(`#work-in button.chip[title="${receipts}"]`);
  await denied.waitForFunction((f) => document.querySelector("#work-in button.chip[aria-pressed=true]").title === f, receipts);
  await until("the pick kept with storage denied", async () => deniedPicks.of("workspace.active").length > 0 && deniedPicks.settled("workspace.active"));
  step("a pick works in a browser that denies storage");
  await denied.close();

  // An app restart gives the window a console on a new port: an origin
  // this browser has never seen, whose localStorage holds nothing. A
  // second demo on the same root is such a restart — what a fresh tab
  // there starts in is the daemon's memory of the pick, not any browser's.
  await kept();
  await page.close();
  demo.kill("SIGTERM");
  await demo.exited;
  const again = start(process.env.DEMO, ["-pace=0", "-dir", root]);
  const [restarted] = await line(again, /URL (\S+)/);
  const fresh = watch(await ctx.newPage());
  const sent = requests(fresh);
  await fresh.goto(restarted);
  await ready(fresh);
  await fresh.waitForSelector("#work-in button.chip[aria-pressed=true]");
  assert.ok(sent.of("workspace.active").length, "the fresh window never asked the daemon for the folder picked last");
  assert.strictEqual(
    await fresh.$eval("#work-in button.chip[aria-pressed=true]", (b) => b.title),
    receipts,
    "the folder picked before the restart was not what a fresh window starts in",
  );
  step("the folder picked last survives an app restart");

  // Every folder can be forgotten, including one only known from tasks.
  // Its tasks and files remain, but history must not add it back to Home.
  const fs = require("fs");
  const marker = `${receipts}/forget-check.txt`;
  fs.writeFileSync(marker, "keep this file\n");
  const tasksBefore = await fresh.locator("#sidebar a.nav-task").count();
  await fresh.evaluate(() => (location.hash = "#/workspaces"));
  const row = (folder) => fresh.locator(`.ws-row:has(span.mono[title="${folder}"])`);
  await row(receipts).getByRole("button", { name: /^Forget/ }).click();
  await row(receipts).getByRole("button", { name: "Cancel", exact: true }).click();
  assert.strictEqual(sent.of("workspace.remove").length, 0, "Cancel removed a folder");
  await row(receipts).getByRole("button", { name: /^Forget/ }).click();
  await row(receipts).getByRole("button", { name: "Forget", exact: true }).click();
  await row(receipts).waitFor({ state: "detached" });
  assert.deepStrictEqual(sent.of("workspace.remove").at(-1), { path: receipts });
  assert.strictEqual(fs.readFileSync(marker, "utf8"), "keep this file\n");
  assert.strictEqual(await fresh.locator("#sidebar a.nav-task").count(), tasksBefore, "forgetting removed task history");
  await fresh.reload();
  await ready(fresh);
  assert.strictEqual(await row(receipts).count(), 0, "task history resurrected the forgotten folder");
  await fresh.evaluate(() => (location.hash = "#/"));
  await fresh.waitForSelector("#work-in");
  assert.strictEqual(await fresh.locator(`#work-in button.chip[title="${receipts}"]`).count(), 0, "Home still offers the forgotten folder");
  assert.strictEqual(await fresh.$eval("#work-in button.chip[aria-pressed=true]", (b) => b.title), consoleRepo, "the forgotten last pick remained selected");

  // Re-adding explicitly clears the marker; forgetting a named folder
  // must not turn it back into an unnamed history-derived row.
  await fresh.evaluate(() => (location.hash = "#/workspaces"));
  await fresh.getByRole("button", { name: "Add a workspace", exact: true }).click();
  await fresh.fill("#ws-path", receipts);
  await fresh.fill("#ws-name", "Receipts again");
  await fresh.getByRole("button", { name: "Add this folder", exact: true }).click();
  await row(receipts).getByRole("button", { name: "Edit", exact: true }).waitFor();
  await row(receipts).getByRole("button", { name: "Forget Receipts again", exact: true }).click();
  await row(receipts).getByRole("button", { name: "Forget", exact: true }).click();
  await row(receipts).waitFor({ state: "detached" });
  await fresh.reload();
  await ready(fresh);
  assert.strictEqual(await row(receipts).count(), 0, "a named workspace came back from its task history");
  assert.strictEqual(fs.readFileSync(marker, "utf8"), "keep this file\n");
  step("forgetting unnamed and named folders persists without deleting files or tasks; adding restores them");
  await fresh.screenshot({ path: `${out}/lastfolder.png` });
});
