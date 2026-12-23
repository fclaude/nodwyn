// The way to a first task, with a model set up and no folder yet: nodwyn app
// started in a repository offers that repository, chosen; started elsewhere,
// Home says under a written message what is missing, Enter opens the form for
// a folder, and Browse finds one without a path being typed. Workspaces has
// the same Browse, and a device that may not add folders has none.
const assert = require("assert");
const fs = require("fs");
const { execFileSync } = require("child_process");
const { out, start, line, tempDir, runtimeDir, launch, watch, requests, shows, until, step, ready, openOptions, check } = require("../lib");

check(async () => {
  const root = tempDir("nodwyn-task-");
  for (const d of ["config/nodwyn", "data", "elsewhere", "home/code/my project/src", "home/code/notes", "home/.hidden"]) fs.mkdirSync(`${root}/${d}`, { recursive: true, mode: 0o700 });
  const repo = `${root}/home/code/my project`;
  fs.writeFileSync(`${repo}/README.md`, "# project\n");
  execFileSync("git", ["init", "-q", "-b", "main"], { cwd: repo });
  const model = start(process.env.DEMO, ["-model-only", "-pace=0"]);
  const [modelURL] = await line(model, /MODEL (\S+)/);
  fs.writeFileSync(`${root}/config/nodwyn/config.toml`, `[control]\nurl = "${modelURL}"\nmodel = "demo"\n`);
  const env = { ...process.env, HOME: `${root}/home`, XDG_CONFIG_HOME: `${root}/config`, XDG_DATA_HOME: `${root}/data`, XDG_RUNTIME_DIR: runtimeDir(), NODWYN_BOX: "off" };
  const browser = await launch();
  const open = async (cwd) => {
    const app = start(process.env.NODWYN, ["app", "--no-open"], { env, cwd });
    const [url] = await line(app, /app: open (\S+)/, "stderr");
    const page = watch(await (await browser.newContext({ viewport: { width: 1280, height: 900 } })).newPage());
    const sent = requests(page);
    await page.goto(url);
    await ready(page);
    return { app, page, sent };
  };
  const real = fs.realpathSync(repo);

  // ---------- started outside a repository ----------
  const { app, page, sent } = await open(`${root}/elsewhere`);
  assert.strictEqual(await page.locator("#work-in button.chip[aria-pressed]").count(), 0, "a folder was chosen for the person");
  assert.ok(!(await page.innerText(".ask-hint")).includes("Choose a folder"), "an empty message is told off");
  assert.deepStrictEqual(await page.$$eval(".home-section", (all) => all.filter((s) => s.offsetParent).map((s) => s.textContent)), [], "Home has empty sections for someone who has done nothing yet");
  await page.fill("#task", "Say hello");
  await shows(page, ".ask-hint", "Choose a folder first.");
  assert.ok(await page.isDisabled("button[aria-label='Start the task']"));
  await page.keyboard.press("Enter");
  await shows(page, ".add-folder", "Choose a folder first.");
  assert.strictEqual(await page.evaluate(() => document.activeElement.id), "add-path");
  await page.screenshot({ path: `${out}/missing.png` });
  step("Home says what is missing, and Enter goes to it");

  const folder = (name) => page.click(`.folder-browser .folder-list button:text-is("${name}")`);
  await page.click(".add-folder button:text-is('Browse…')");
  await shows(page, ".folder-browser", "code", "Open the folder to work in.");
  assert.ok(!(await page.innerText(".folder-browser")).includes(".hidden"), "a hidden folder is listed");
  assert.strictEqual(await page.inputValue("#add-path"), "", "the home directory was chosen");
  await folder("code");
  await shows(page, ".folder-browser", "my project", "notes");
  await folder("notes");
  await until("notes to be chosen", async () => (await page.inputValue("#add-name")) === "notes");
  await page.click("button[aria-label='Up one folder']");
  await shows(page, ".folder-browser", "my project");
  await folder("my project");
  await shows(page, ".folder-browser", "git", "This folder is chosen.");
  assert.strictEqual(await page.inputValue("#add-path"), real);
  assert.strictEqual(await page.inputValue("#add-name"), "my project", "the folder does not name itself");
  await page.setViewportSize({ width: 390, height: 844 });
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the folder list goes sideways at phone width");
  await page.screenshot({ path: `${out}/browse-phone.png` });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.screenshot({ path: `${out}/browse.png` });
  await page.click("button:text-is('Add this folder')");
  await page.waitForSelector(`#work-in button[title="${real}"][aria-pressed=true]`);
  assert.deepStrictEqual(sent.of("workspace.save"), [{ path: real, name: "my project", mounts: [] }]);
  assert.strictEqual(await page.inputValue("#task"), "Say hello", "the message was lost on the way");
  assert.ok((await page.innerText(".ask-hint")).startsWith("Enter starts the task"), "the reason stayed after it was met");
  // The repository has no commit, so no worktree could start from it: the box
  // says so, and the task starts in the folder.
  await openOptions(page);
  assert.ok(await page.isDisabled(".worktree-toggle input"), "a worktree is offered where none can start");
  await shows(page, "#new-task-options", "this repository has none yet");
  await page.click("button[aria-label='Start the task']");
  await page.waitForSelector(".task[data-loaded]", { timeout: 20000 });
  assert.strictEqual(sent.of("worktree.open").length, 0);
  step("a folder is found by browsing, and the task starts there");

  // Workspaces' own form has it too, and a path that is no folder says so.
  await page.evaluate(() => (location.hash = "#/workspaces"));
  await page.click("button:text-is('Add a workspace')");
  await page.fill("#ws-path", "/no/such/folder");
  await page.click(".setup-form button:text-is('Browse…')");
  await shows(page, ".folder-browser", "could not read that folder");
  await page.click(".setup-form button:text-is('Browse…')");
  await page.fill("#ws-path", `${root}/home/code`);
  await page.click(".setup-form button:text-is('Browse…')");
  await folder("notes");
  await until("the workspace to be named", async () => (await page.inputValue("#ws-name")) === "notes");
  step("Workspaces browses too");

  // ---------- started in a folder of a repository ----------
  // Closed first: a page whose console stops goes on trying to reach it.
  await page.close();
  app.kill("SIGTERM");
  await app.exited;
  fs.rmSync(`${root}/data`, { recursive: true });
  fs.rmSync(`${root}/config/nodwyn/workspaces.toml`, { force: true });
  fs.mkdirSync(`${root}/data`, { mode: 0o700 });
  const inside = await open(`${repo}/src`);
  await inside.page.waitForSelector(`#work-in button[title="${real}"][aria-pressed=true]`);
  assert.ok(!(await inside.page.evaluate(() => location.href)).includes("folder="), "the folder stayed in the address");
  assert.deepStrictEqual(inside.sent.of("workspace.active").filter((p) => p.path), [], "a folder nobody picked was kept as the last pick");
  await inside.page.fill("#task", "Say hello");
  await inside.page.click("button[aria-label='Start the task']");
  await inside.page.waitForSelector(".task[data-loaded]", { timeout: 20000 });
  assert.strictEqual(inside.sent.of("session.open").concat(inside.sent.of("worktree.open"))[0].repo, real);
  step("nodwyn app started in a repository starts the first task there");
});
