// What every browser check shares: the programs and browsers it starts,
// stopped however it ends; its temporary folders, removed likewise; the
// page errors and console errors that fail it; and the requests a page
// sends, so that a check asserts what an action did rather than that a
// control exists.
const fs = require("fs");
const net = require("net");
const os = require("os");
const path = require("path");
const { spawn } = require("child_process");
const { chromium, webkit } = require("playwright");

// The browser the check runs in: Chromium, or WebKit with BROWSER=webkit
// (run.sh), which is the engine of the window `nodwyn app` opens.
const engine = process.env.BROWSER === "webkit" ? webkit : chromium;

const kids = [];
const browsers = [];
const dirs = [];
const errors = [];
const warnings = [];
const expected = [];

// out is where the check leaves its screenshots, a folder of its own (run.sh
// passes out/<check>), so that checks running at once never overwrite each
// other's.
const out = process.argv[2];
if (!out) throw new Error("usage: node checks/<check>.js OUT-DIR");
fs.mkdirSync(out, { recursive: true });

// Stopped by a signal, a check still exits through the handler below.
for (const signal of ["SIGINT", "SIGTERM"]) process.on(signal, () => process.exit(130));
// Whatever ends the check, nothing it started outlives it and its folders
// go. A check that finishes has already stopped its programs gently, in
// check(); this is for the ways out that skip that.
process.on("exit", () => {
  for (const kid of kids) if (kid.exitCode === null && kid.signalCode === null) kid.kill("SIGKILL");
  for (const dir of dirs) fs.rmSync(dir, { recursive: true, force: true, maxRetries: 3 });
});

// start runs a program the check needs and keeps what it prints, in
// kid.stdoutText and kid.stderrText.
function start(command, args, options = {}) {
  const kid = spawn(command, args, options);
  kid.stdoutText = "";
  kid.stderrText = "";
  kid.stdout.on("data", (d) => (kid.stdoutText += d));
  kid.stderr.on("data", (d) => (kid.stderrText += d));
  // Its exit, not the close of its output, which a program it started may
  // hold open after it is gone.
  kid.exited = new Promise((resolve) => kid.on("exit", resolve));
  kids.push(kid);
  return kid;
}

// line resolves to the groups of the first match of re in what kid printed
// on stream after offset from, and fails if kid stops before printing it.
function line(kid, re, stream = "stdout", from = 0) {
  const text = () => kid[`${stream}Text`].slice(from);
  return new Promise((resolve, reject) => {
    const look = () => {
      const m = re.exec(text());
      if (m) {
        done();
        resolve(m.slice(1));
      }
    };
    const closed = (code, signal) => {
      done();
      reject(new Error(`${path.basename(kid.spawnfile)} stopped (${signal || code}) before printing ${re}:\n${kid.stderrText.slice(-2000)}`));
    };
    const done = () => {
      kid[stream].off("data", look);
      kid.off("close", closed);
    };
    kid[stream].on("data", look);
    kid.on("close", closed);
    look();
  });
}

// tempDir makes a folder under the system's temporary directory: TMPDIR,
// which is the session's scratch directory when nodwyn runs its own checks.
// The scratch lives inside nodwyn's data directory, and a daemon refuses a
// task rooted in its own config or data ("which nodwyn never works in"), so
// a world placed there fails every check that starts a task in it; /tmp
// stands in, as the demo's own root already does.
function tempDir(prefix) {
  let base = os.tmpdir();
  const home = os.homedir();
  for (const sub of [".local/share/nodwyn", ".config/nodwyn"]) {
    const dir = path.join(home, sub);
    if (base === dir || base.startsWith(dir + path.sep)) base = "/tmp";
  }
  const dir = fs.realpathSync(fs.mkdtempSync(path.join(base, prefix)));
  dirs.push(dir);
  return dir;
}

// runtimeDir is an XDG_RUNTIME_DIR, where a daemon makes its socket. A Unix
// socket's path has at most 103 bytes on macOS (107 on Linux) and a session's
// scratch directory can be too long for one, so this falls back to /tmp, as
// the Go tests' shortDir does.
function runtimeDir() {
  const base = os.tmpdir().length + "/nodwyn-run-XXXXXX/nodwyn/sock".length <= 103 ? os.tmpdir() : "/tmp";
  const dir = fs.mkdtempSync(path.join(base, "nodwyn-run-"));
  dirs.push(dir);
  return dir;
}

// freePort is a loopback port that nothing listened on a moment ago: the
// system picked it.
function freePort() {
  return new Promise((resolve, reject) => {
    const server = net.createServer();
    server.on("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const { port } = server.address();
      server.close(() => resolve(port));
    });
  });
}

async function launch(options) {
  // The system's Chromium where Playwright has none (run.sh).
  const system = engine === chromium && process.env.NODWYN_CHROMIUM;
  const browser = await engine.launch(system ? { ...options, executablePath: system } : options);
  browsers.push(browser);
  return browser;
}

// Playwright inserts an empty rule into the head to synchronise animations
// before every WebKit screenshot. The console's policy correctly rejects it.
// Require both the exact mutation and one refusal on this page during capture.
// A second refusal, a different rule or an error outside the shot still fails.
const capturing = new WeakSet();
const refusedStyle = "Refused to apply a stylesheet because its hash, its nonce, or 'unsafe-inline' does not appear in the style-src directive of the Content Security Policy.";

async function screenshot(page, options) {
  if (engine !== webkit) return page.screenshot(options);
  const observed = await page.evaluateHandle(() => {
    const rules = [];
    const observer = new MutationObserver((records) => {
      for (const record of records) {
        for (const node of record.addedNodes) if (node.nodeName === "STYLE") rules.push(node.textContent);
      }
    });
    observer.observe(document.head, { childList: true });
    return () => { observer.disconnect(); return rules; };
  });
  capturing.add(page);
  try {
    const image = await page.screenshot(options);
    const rules = await observed.evaluate((finish) => finish());
    if (rules.length !== 1 || rules[0] !== "body {}" || capturing.has(page))
      throw new Error("Expected WebKit to refuse Playwright's empty screenshot rule");
    return image;
  } finally {
    capturing.delete(page);
    await observed.dispose();
  }
}

// watch fails the check on any error a page throws or logs, but for those
// expectError allowed. A warning is printed, and does not fail it.
function watch(page, label = "") {
  const tag = label ? `${label}: ` : "";
  page.on("pageerror", (e) => errors.push(tag + e.message));
  page.on("console", (m) => {
    if (m.type() === "warning") warnings.push(tag + m.text());
    if (m.type() !== "error") return;
    if (m.text() === refusedStyle && capturing.delete(page)) return;
    const allowed = expected.findIndex((re) => re.test(m.text()));
    if (allowed < 0) errors.push(tag + m.text());
    else console.log("expected error:", tag + m.text(), expected.splice(allowed, 1)[0]);
  });
  return page;
}

// expectError allows one console error matching re: one the check provokes
// on purpose, such as a request the console must refuse.
function expectError(re) {
  expected.push(re);
}

// requests records the JSON-RPC requests a page sends over its socket, in
// order, as {method, params}.
function requests(page) {
  const sent = [];
  // The ids of the requests sent and of the answers come back, so a check
  // can wait for what it changed to be done before it leaves: a page closed
  // with a request in flight loses it, and the next page found the daemon
  // keeping the choice before it.
  const asked = new Map();
  const answered = new Set();
  let sockets = 0;
  page.on("websocket", (socket) => {
    // Each socket counts its requests from one, and a page may hold several
    // (one for each linked host).
    const n = ++sockets;
    socket.on("framesent", ({ payload }) => {
      try {
        const frame = JSON.parse(payload);
        if (frame.method) {
          sent.push({ method: frame.method, params: frame.params });
          if (frame.id !== undefined) asked.set(`${n}:${frame.id}`, frame.method);
        }
      } catch {
        /* not JSON-RPC */
      }
    });
    socket.on("framereceived", ({ payload }) => {
      try {
        const frame = JSON.parse(payload);
        if (frame.id !== undefined && !frame.method) answered.add(`${n}:${frame.id}`);
      } catch {
        /* not JSON-RPC */
      }
    });
  });
  sent.of = (method) => sent.filter((r) => r.method === method).map((r) => r.params);
  // settled is whether every request of method sent so far was answered.
  sent.settled = (method) => [...asked].every(([id, m]) => m !== method || answered.has(id));
  return sent;
}

// step marks progress in the check's log.
const step = (message) => console.log("step:", message);

// ready waits until the desk's first refresh is drawn and the models have
// answered, which the console marks with <html data-ready>.
function ready(page, timeout = 30000) {
  return page.waitForSelector("html[data-ready]", { timeout });
}

// desk starts the demo's world (the seeded one, whose scripted model
// answers at once, unless args say otherwise), reads the launch URL and the
// folder the demo printed on its `repo` line, and opens a watched page, in
// a browser of its own, with the context options given (a desktop-sized
// viewport unless one is). It opens no URL: some checks set up first, and
// then `await page.goto(url); await ready(page)`.
async function desk({ args = ["-seed", "-pace=0"], repo = "REPO", viewport = { width: 1440, height: 1000 }, ...context } = {}) {
  const demo = start(process.env.DEMO, args);
  const [url] = await line(demo, /URL (\S+)/);
  const [dir] = await line(demo, new RegExp(`${repo} (\\S+)`));
  const browser = await launch();
  const ctx = await browser.newContext({ viewport, ...context });
  return { demo, url, repo: dir, browser, ctx, page: watch(await ctx.newPage()) };
}

// shows fails unless the element at selector shows each of texts.
async function shows(page, selector, ...texts) {
  // A page drawn again at a change of what it shows is, for a moment, the
  // part already drawn (Connections' tabs before its list), so the text is
  // read again for a few seconds before what is missing is said.
  let text = "";
  for (const end = Date.now() + 5000; ; await new Promise((r) => setTimeout(r, 50))) {
    text = await page.innerText(selector).catch(() => "");
    if (texts.every((want) => text.includes(want)) || Date.now() > end) break;
  }
  for (const want of texts) if (!text.includes(want)) throw new Error(`${selector} does not show ${JSON.stringify(want)}; it shows:\n${text.slice(0, 1500)}`);
}

// openOptions opens Home's Options (worktree, limits, helpers, schedule),
// which keeps its rare choices out of the composer's bar.
async function openOptions(page) {
  if (!(await page.$eval("#new-task-options", (el) => el.open))) await page.click("#new-task-options > summary");
}

// openDetails opens the Details fold of a task's side panel, which holds its
// figures, workspace, tools, notes and records; closeDetails closes it.
async function openDetails(page) {
  if (!(await page.$eval(".aside-details", (el) => el.open))) await page.click(".aside-details > summary");
}
async function closeDetails(page) {
  if (await page.$eval(".aside-details", (el) => el.open)) await page.click(".aside-details > summary");
}

// openTaskMenu opens the task heading's menu of rarer actions (Search,
// Schedule, Close, Archive, Delete) if it is closed; taskMenu then chooses an
// entry of it.
async function openTaskMenu(page) {
  if (!(await page.$eval(".task-actions .more", (el) => el.open))) await page.click(".task-actions .more > summary");
}
async function taskMenu(page, label) {
  await openTaskMenu(page);
  await page.click(`.task-actions .menu-item:text-is("${label}")`);
}

// until asks ready every 50 ms until it returns something truthy, and
// returns that; after limit ms it fails, saying what never happened and, if
// a describe function is given (in place of limit, or after it), what it
// returns then, which is what the page showed instead.
async function until(what, ready, limit = 10000, describe = null) {
  if (typeof limit === "function") [limit, describe] = [10000, limit];
  // A condition that throws is not met yet: the console draws a page again
  // at each change of what it shows, so an element a condition reads can be
  // missing, or taken out of the page between Playwright's finding it and
  // reading it, for a moment. Thrown on the first try, it ended the wait
  // there, on a slow machine only; the last error is said if the wait runs
  // out.
  let failed = null;
  for (const end = Date.now() + limit; ; await new Promise((r) => setTimeout(r, 50))) {
    try {
      const got = await ready();
      if (got) return got;
      failed = null;
    } catch (error) {
      failed = error;
    }
    if (Date.now() > end) {
      const shown = describe ? `: ${JSON.stringify(await describe())}` : "";
      throw new Error(`no ${what} after ${limit} ms${shown}${failed ? ` (last: ${failed.message})` : ""}`);
    }
  }
}

// check runs the body of a check. Then, whether it passed or not, it closes
// the browsers, stops the programs (SIGTERM, then SIGKILL after five
// seconds), removes the folders, and exits 1 if the body failed or a page
// reported an error.
function check(body) {
  (async () => {
    let failed = false;
    try {
      await body();
    } catch (e) {
      failed = true;
      console.log("FAILED", e.stack || e);
      // What each page showed when the check failed, as failed-N.png.
      const pages = browsers.flatMap((b) => b.contexts().flatMap((c) => c.pages()));
      for (const [i, page] of pages.entries()) await page.screenshot({ path: `${out}/failed-${i + 1}.png` }).catch(() => {});
    } finally {
      await Promise.all(browsers.map((b) => b.close().catch(() => {})));
      await Promise.all(
        kids.map(async (kid) => {
          if (kid.exitCode !== null || kid.signalCode !== null) return;
          kid.kill("SIGTERM");
          const timer = setTimeout(() => kid.kill("SIGKILL"), 5000);
          await kid.exited;
          clearTimeout(timer);
        }),
      );
      for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true, maxRetries: 3 });
    }
    for (const w of warnings) console.log("warning:", w);
    if (expected.length) errors.push(...expected.map((re) => `an expected error never came: ${re}`));
    console.log(errors.length ? "PAGE ERRORS\n" + errors.join("\n") : "no page errors");
    process.exit(failed || errors.length ? 1 : 0);
  })();
}

module.exports = { out, screenshot, start, line, tempDir, runtimeDir, freePort, launch, watch, expectError, requests, step, ready, desk, shows, openOptions, openDetails, closeDetails, openTaskMenu, taskMenu, until, check };
