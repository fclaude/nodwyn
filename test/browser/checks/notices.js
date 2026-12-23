// The offer to be told when a task waits (ADR 52), beside the first thing that
// does: on Home and in the task, "No thanks" ends it for good, "Tell me" asks
// the browser and turns notices on, which a waiting task then shows while the
// page is hidden; a browser that refused is not asked again, and one that
// cannot show any is offered none.
const assert = require("assert");
const { out, shows, until, step, ready, desk, check } = require("../lib");

check(async () => {
  const { url, browser, ctx, page } = await desk();
  // A headless browser refuses notifications: this one asks once, as a
  // person's does, and answers as the check says.
  const world = (answer) => {
    Object.defineProperty(Notification, "permission", { configurable: true, get: () => localStorage.getItem("test-permission") || "default" });
    Notification.requestPermission = async () => {
      window.asked = (window.asked || 0) + 1;
      localStorage.setItem("test-permission", answer);
      return answer;
    };
  };
  await ctx.addInitScript(world, "granted");
  const kept = () => page.evaluate(() => localStorage.getItem("nodwyn-notify"));
  const forget = async () => {
    await page.evaluate(() => (localStorage.removeItem("nodwyn-notify"), localStorage.removeItem("test-permission")));
    await page.reload();
    await ready(page);
  };
  await page.goto(url);
  await ready(page);
  await page.waitForSelector(".home-needs .card.warn");
  assert.strictEqual(await page.locator(".notice-offer").count(), 1);
  await shows(page, ".home-needs", "Tell me when a task needs me", "never what it asks");
  assert.strictEqual(await page.evaluate(() => window.asked || 0), 0, "the browser was asked before the person was");
  await page.screenshot({ path: `${out}/home.png` });
  await page.click(".notice-offer button:text-is('No thanks')");
  assert.strictEqual(await page.locator(".notice-offer").count(), 0);
  assert.strictEqual(await kept(), "off");
  await page.reload();
  await ready(page);
  await page.waitForSelector(".home-needs .card.warn");
  assert.strictEqual(await page.locator(".notice-offer").count(), 0, "a no was asked about again");
  step("No thanks ends the offer, across a reload");

  await forget();
  await page.click(".home-needs a:text-is('Review')");
  await page.waitForSelector(".ask-card .notice-offer");
  await page.screenshot({ path: `${out}/task.png` });
  await page.click(".ask-card .notice-offer button:text-is('Tell me when a task needs me')");
  await until("the offer to go", async () => (await page.locator(".notice-offer").count()) === 0);
  assert.strictEqual(await kept(), "on");
  assert.strictEqual(await page.evaluate(() => window.asked), 1);
  assert.strictEqual(await page.locator(".ask-card .answers").count(), 1, "the question went with the offer");
  await page.evaluate(() => (location.hash = "#/settings/browser"));
  await page.waitForSelector("#notify-toggle:text-is('Turn off')");
  step("Tell me, in the task, turns notices on, and Settings says so");

  // Refused by the browser: said once, and not offered again.
  const other = await browser.newContext({ viewport: { width: 390, height: 844 }, storageState: await ctx.storageState() });
  await other.addInitScript(world, "denied");
  const phone = await other.newPage();
  await phone.goto(url.split("#")[0]);
  await phone.evaluate(() => (localStorage.removeItem("nodwyn-notify"), localStorage.removeItem("test-permission")));
  await phone.reload();
  await ready(phone);
  await phone.waitForSelector(".home-needs .notice-offer");
  assert.ok(await phone.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the offer goes sideways on a phone");
  await phone.click(".notice-offer button:text-is('Tell me when a task needs me')");
  await shows(phone, "body", "The browser did not allow notices.");
  await phone.reload();
  await ready(phone);
  await phone.waitForSelector(".home-needs .card.warn");
  assert.strictEqual(await phone.locator(".notice-offer").count(), 0, "a browser that refused was asked about again");
  step("a browser that refuses is said once");
});
