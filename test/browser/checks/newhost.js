// The question the work box asks (ADR 65): a program is connecting to a host
// the project was not allowed. A yes is kept for the project and a no for the
// task, so the console names the host and says how long each answer lasts,
// never that it is for one call. The demo runs with the box off, so the
// seeded command's question is rewritten on its way to the page into the one
// internal/core/box.go asks; the answer goes to the daemon as it is.
const assert = require("assert");
const { out, desk, requests, shows, until, step, ready, check } = require("../lib");

const asked = {
  Prim: "network",
  Args: "api.example.com",
  Security: true,
  Reasons: ["a program in the task's work box is connecting to api.example.com:443, which this project has not been allowed; a yes adds it to the project's hosts, for its later tasks too"],
};
// rewrite replaces the command's question wherever a frame carries it.
function rewrite(value) {
  if (!value || typeof value !== "object") return value;
  if (value.Prompt?.Prim === "shell-exec") return { ...value, Prompt: asked };
  for (const key of Object.keys(value)) value[key] = rewrite(value[key]);
  return value;
}

check(async () => {
  const { url, page } = await desk();
  const sent = requests(page);
  await page.routeWebSocket("**/socket", (ws) => {
    const server = ws.connectToServer();
    ws.onMessage((message) => server.send(message));
    server.onMessage((message) => ws.send(JSON.stringify(rewrite(JSON.parse(message)))));
  });
  await page.goto(url);
  await ready(page);
  await shows(page, ".home-needs", "Connect to api.example.com?");
  await shows(page, "#sidebar", "Connect to api.example.com?");
  assert.strictEqual(await page.locator(".home-needs button").count(), 0, "Home answers for a host without the card that says how long it lasts");
  step("Home and the sidebar name the host");

  await page.click(".nav-task.dotted");
  await page.waitForSelector(".ask-card");
  await shows(page, ".ask-card", "Connect to api.example.com?", "Allow for this project", "Deny", "later tasks reach it without asking", "refused for the rest of this task");
  const card = await page.innerText(".ask-card");
  for (const wrong of ["Allow once", "this call only", "one call at a time", "every time"]) assert.ok(!card.includes(wrong), `the card says "${wrong}" of an answer that is kept:\n${card}`);
  await page.locator(".ask-card").screenshot({ path: `${out}/card.png` });
  await page.setViewportSize({ width: 390, height: 844 });
  const sideways = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  assert.ok(sideways <= 0, `the card scrolls the page ${sideways} px sideways on a phone`);
  await page.screenshot({ path: `${out}/phone.png` });
  step("the card says how long each answer lasts");

  await page.click('.ask-card button:has-text("Allow for this project")');
  await until("the answer", async () => sent.of("session.answer").length === 1);
  assert.strictEqual(sent.of("session.answer")[0].reply, "y", "what the button answers");
  step("the button sends the daemon's yes");
});
