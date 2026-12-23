// A folder's label (ADR 71) as a person gives it: one form names the folder,
// says what the word does and ticks the models that carry it, and from then on
// that folder's tasks are offered those models alone. A task under "local"
// starts on the model at home though the default is another, says its label,
// and nothing reaches the other model's server. A folder with no label is as
// it was, and a task already open takes the label up when its folder gets one.
const assert = require("assert");
const fs = require("fs");
const { out, start, line, tempDir, runtimeDir, launch, watch, requests, until, step, ready, shows, openOptions, check } = require("../lib");

check(async () => {
  const root = tempDir("nodwyn-labels-");
  for (const d of ["config", "config/nodwyn", "data", "letters", "code"]) fs.mkdirSync(`${root}/${d}`, { mode: 0o700 });
  for (const d of ["letters", "code"]) fs.writeFileSync(`${root}/${d}/hello.txt`, "hello\n");
  const [away, home] = [start(process.env.DEMO, ["-model-only", "-pace=0"]), start(process.env.DEMO, ["-model-only", "-pace=0"])];
  const [[awayURL], [homeURL]] = await Promise.all([line(away, /MODEL (\S+)/), line(home, /MODEL (\S+)/)]);
  // What each server was asked to answer: a chat, not a look at its models.
  const chats = (server) => (server.stdoutText.match(/REQUEST POST \/api\/chat/g) || []).length;
  const configFile = `${root}/config/nodwyn/config.toml`;
  fs.writeFileSync(
    configFile,
    `[servers.away]\nprovider = "ollama"\nurl = "${awayURL}"\n\n[servers.home]\nprovider = "ollama"\nurl = "${homeURL}"\n\n` +
      `[control]\nserver = "away"\nmodel = "demo"\n\n[models.absent]\nserver = "home"\nmodel = "not-installed"\n\n[models.big]\nserver = "home"\nmodel = "demo"\nlabels = ["strong"]\n\n[models.small]\nserver = "home"\nmodel = "fake"\n\n[models.other]\nserver = "away"\nmodel = "fake"\n`,
  );
  const env = { ...process.env, XDG_CONFIG_HOME: `${root}/config`, XDG_DATA_HOME: `${root}/data`, XDG_RUNTIME_DIR: runtimeDir() };
  const app = start(process.env.NODWYN, ["app", "--no-open"], { env });
  const [url] = await line(app, /app: open (\S+)/, "stderr");
  const browser = await launch();
  const page = watch(await browser.newPage({ viewport: { width: 1280, height: 1000 } }));
  const sent = requests(page);
  const go = (hash) => page.evaluate((h) => (location.hash = h), hash);
  const offered = () => page.$$eval("#new-task-model-model option", (list) => list.map((o) => o.value));
  const pick = async (folder) => {
    await page.click(`#work-in button.chip[title="${folder}"]`);
    await page.waitForSelector(`#work-in button.chip[title="${folder}"][aria-pressed=true]`);
  };
  const ask = async (text) => {
    await page.fill("#task", text);
    await page.click("button[aria-label='Start the task']");
    await page.waitForSelector(".task[data-loaded]", { timeout: 20000 });
    await page.waitForFunction(() => document.querySelector(".task-head .pill")?.textContent === "Idle", null, { timeout: 20000 });
  };
  const letters = `${root}/letters`;
  const code = `${root}/code`;

  await page.goto(url);
  await ready(page);

  // ---------- the form ----------
  await go("#/workspaces");
  const add = async (path, name) => {
    await page.click("button:text-is('Add a workspace')");
    await page.fill("#ws-path", path);
    await page.fill("#ws-name", name);
  };
  await add(code, "Code");
  await page.click(".setup-form button[type=submit]");
  await page.waitForSelector(`.ws-row .mono[title="${code}"]`);
  await add(letters, "Letters");
  assert.strictEqual(await page.locator(".ws-label-models label").count(), 0, "models are asked about before there is a label");
  await page.fill("#ws-label", "local");
  await shows(page, "#ws-label-means", "run on your own machines", "reach no network");
  assert.deepStrictEqual(await page.$$eval(".ws-label-models input", (list) => list.map((i) => i.checked)), [false, false, false, false, false], "a model was taken for a local one");
  await page.click(".setup-form button[type=submit]");
  await shows(page, ".setup-form .error", "Tick a model for the label local");
  assert.strictEqual(sent.of("workspace.save").length, 1, "a folder no task could start in was saved");
  await page.check(".ws-label-models [data-model=absent] input");
  await page.check(".ws-label-models [data-model=big] input");
  await page.check(".ws-label-models [data-model=small] input");
  await page.screenshot({ path: `${out}/labels-form.png` });
  await page.click(".setup-form button[type=submit]");
  await shows(page, `.ws-row:has(.mono[title="${letters}"])`, "local");
  assert.strictEqual(sent.of("workspace.save").at(-1).label, "local");
  assert.strictEqual(await page.locator(`.ws-row:has(.mono[title="${code}"]) .folder-label`).count(), 0, "the other folder shows a label");
  const text = fs.readFileSync(configFile, "utf8");
  assert.match(text, /labels = \["strong", "local"\]/, `big lost a label or did not get one:\n${text}`);
  assert.strictEqual(text.match(/"local"/g).length, 3, `a model not ticked was labelled:\n${text}`);
  step("one form labels the folder and the models ticked for it");

  // ---------- a task there ----------
  await go("#/");
  await page.waitForSelector("#work-in");
  await pick(code);
  assert.deepStrictEqual((await offered()).sort(), ["absent", "big", "control", "other", "small"]);
  assert.strictEqual(await page.inputValue("#new-task-model-model"), "control");
  await openOptions(page);
  assert.ok(await page.isVisible("#new-task-model-judge"), "the judge went from a folder with no label");
  await page.keyboard.press("Escape");
  await pick(letters);
  assert.deepStrictEqual((await offered()).sort(), ["absent", "big", "small"], "a model without the label is offered");
  assert.strictEqual(await page.inputValue("#new-task-model-model"), "big", "the first labelled model that can be asked is not the one shown");
  await openOptions(page);
  assert.ok(!(await page.isVisible("#new-task-model-judge")), "a judge is offered in a labelled folder");
  await shows(page, "#labelled-helpers", "not-installed, fake");
  await page.screenshot({ path: `${out}/labels-home.png` });
  const before = chats(away);
  await ask("Say hello");
  assert.strictEqual(sent.of("session.open").concat(sent.of("worktree.open")).at(-1).name, "big");
  await shows(page, ".task-head", "local");
  await shows(page, "#task-helpers", "small");
  assert.strictEqual(chats(away), before, "the default model was asked in a local folder");
  assert.ok(chats(home) > 0, "the model at home was not asked");
  await page.screenshot({ path: `${out}/labels-task.png` });
  step("a task there starts on a model with the label, and the default is asked nothing");

  // ---------- the other folder, and a label given while its task is open ----------
  await go("#/");
  await page.waitForSelector("#work-in");
  await pick(code);
  assert.strictEqual(await page.inputValue("#new-task-model-model"), "control", "the labelled folder's model was kept for the other");
  await ask("Say hello");
  const asked = chats(away);
  assert.ok(asked > before, "the default was not asked in a folder with no label");
  const task = await page.evaluate(() => location.hash);
  await go("#/workspaces");
  await page.click(`.ws-row:has(.mono[title="${code}"]) button:text-is("Edit")`);
  await page.fill("#ws-label", "local");
  assert.deepStrictEqual(await page.$$eval(".ws-label-models input:checked", (list) => list.map((i) => i.closest("label").dataset.model).sort()), ["absent", "big", "small"], "the models that carry the label are not ticked");
  await page.click(".setup-form button[type=submit]");
  await shows(page, `.ws-row:has(.mono[title="${code}"])`, "local");
  await go(task);
  await page.waitForSelector(".task[data-loaded]");
  await shows(page, ".task-head", "local");
  await page.fill("#reply", "And again");
  await page.keyboard.press("Enter");
  await shows(page, ".transcript", "nothing was sent to it");
  await until("the reply refused", async () => sent.settled("session.send"));
  assert.strictEqual(chats(away), asked, "a task whose folder was labelled went on asking the model without the label");
  step("an open task takes up its folder's label, and its next message goes nowhere");
});
