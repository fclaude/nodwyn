// Documents (ADR 70): what a task read and wrote is listed beside it and
// opens in the centre, a PDF's page as a picture and the rest as a table or
// text, on a desk and on a phone. What a document holds is shown and never
// interpreted.
const assert = require("assert");
const fs = require("fs");
const { out, requests, shows, until, step, ready, desk, check } = require("../lib");

// ink says how much of the page's picture is not paper, which tells one page
// from another and either from a canvas nothing was drawn on.
const ink = (page) =>
  page.evaluate(() => {
    const canvas = document.querySelector(".document-page canvas");
    if (!canvas) return -1;
    const { data } = canvas.getContext("2d").getImageData(0, 0, canvas.width, canvas.height);
    let dark = 0;
    for (let i = 0; i < data.length; i += 4) if (data[i] < 128 && data[i + 3] > 0) dark++;
    return dark;
  });
const open = (page, name) => page.click(`.document-open[aria-label="Open ${name}"]`);
const title = (page) => page.innerText(".document-bar h2");

check(async () => {
  const { url, repo, page } = await desk({ args: ["-seed", "-documents", "-pace=0"] });
  const sent = requests(page);
  let dialogs = 0;
  page.on("dialog", (d) => {
    dialogs++;
    d.dismiss();
  });
  await page.goto(url);
  await ready(page);
  await page.waitForSelector("#task");
  await page.click(`button.chip[title="${repo}"]`);
  await page.fill("#task", "Report on the documents here");
  await page.press("#task", "Control+Enter");
  await page.waitForSelector(".task[data-loaded]", { timeout: 15000 });
  await until("the turn's end", async () => (await page.innerText(".transcript")).includes("The summary is in summary.docx."), 20000);

  // The panel lists what was read and what was written, and not the Markdown.
  await until("the documents listed", async () => (await page.$$(".document-open")).length === 4);
  // Found and read in one go: a row the panel drew again in between is off
  // the page, where innerText runs its words together.
  const listed = await page.evaluate(() => [...document.querySelectorAll(".document-open")].map((el) => el.closest(".file-row").innerText.replace(/\s+/g, " ").trim()));
  for (const want of ["summary.docx wrote", "report.pdf read", "books.xlsx read"]) assert.ok(listed.some((l) => l.startsWith(want)), `${want} is not in ${JSON.stringify(listed)}`);
  assert.ok(fs.existsSync(`${repo}/summary.docx`), "the Word file was not written");
  step("read and written documents are listed");

  // A PDF opens at its first page, drawn, and turns.
  await open(page, "report.pdf");
  await until("the first page", async () => (await ink(page)) > 500);
  assert.strictEqual(await title(page), "report.pdf");
  await shows(page, ".document-pages", "Page 1 of 3");
  await shows(page, ".inspector-view", "PDF, 3 pages");
  assert.ok(await page.$eval(".transcript", (el) => el.hidden), "the conversation is still shown under the document");
  assert.ok(await page.$eval(`button[aria-label="Previous page"]`, (el) => el.disabled), "there is a page before the first");
  const first = await ink(page);
  await page.screenshot({ path: `${out}/pdf.png` });
  await page.click(`button[aria-label="Next page"]`);
  await until("the second page", async () => (await page.innerText(".document-pages")).includes("Page 2 of 3") && (await ink(page)) !== first);
  assert.strictEqual(await page.$eval(".document-page canvas", (el) => el.getAttribute("aria-label")), "Page 2 of report.pdf");
  assert.strictEqual(await page.evaluate(() => document.activeElement.getAttribute("aria-label")), "Next page", "turning the page lost the focus");
  await page.keyboard.press("Enter");
  await until("the last page", async () => (await page.innerText(".document-pages")).includes("Page 3 of 3") && !(await page.$(`button[aria-label="Previous page"][disabled]`)));
  assert.ok(await page.$eval(`button[aria-label="Next page"]`, (el) => el.disabled), "there is a page after the last");
  const asked = sent.filter((r) => r.method === "document.preview").map((r) => [r.params.path, r.params.page]);
  assert.deepStrictEqual(asked, [["report.pdf", 1], ["report.pdf", 2], ["report.pdf", 3]]);
  step("a PDF's pages are drawn and turned");

  // Going back is to the conversation, at the control it was opened with.
  await page.click(".document-close");
  assert.ok((await page.$eval(".inspector-view", (el) => el.hidden)) && !(await page.$eval(".transcript", (el) => el.hidden)), "the conversation did not come back");
  assert.strictEqual(await page.evaluate(() => document.activeElement.getAttribute("aria-label")), "Open report.pdf");

  // A spreadsheet is a table, and what looks like markup in a cell is text.
  await open(page, "books.xlsx");
  await page.waitForSelector(".document-table table");
  const cells = await page.$$eval(".document-table tbody tr", (rows) => rows.map((r) => [...r.children].map((c) => c.textContent)));
  assert.deepStrictEqual(cells, [["1", "Title", "Year"], ["2", "<img src=x onerror=alert(1)>", "1815"]]);
  assert.strictEqual(await page.$$eval(".inspector-view img, .inspector-view iframe, .inspector-view script", (els) => els.length), 0, "a cell became markup");
  await shows(page, ".document-sheets", "Shelf", "Empty", "Nothing in this sheet.");
  await page.screenshot({ path: `${out}/xlsx.png` });
  step("a spreadsheet is a table of text");

  // The Word file the task wrote reads as its text.
  await page.click(".document-close");
  await open(page, "summary.docx");
  await page.waitForSelector(".document-text");
  await shows(page, ".document-text", "# Summary", "Sales rose. <b>Not bold</b>");
  step("the Word file the task wrote is read");

  // The task tried a document that is not there: opening it says so, and the
  // next one still opens.
  await page.click(".document-close");
  await open(page, "missing.pdf");
  await page.waitForSelector(".inspector-view .error");
  await shows(page, ".inspector-view .error", "no such file");
  await page.click(".document-close");
  step("a missing document says so");

  // On a phone: opened from the task, readable, and nothing sideways.
  await page.setViewportSize({ width: 390, height: 844 });
  await open(page, "report.pdf");
  await until("the page on the phone", async () => (await ink(page)) > 500);
  const phone = await page.evaluate(() => {
    const canvas = document.querySelector(".document-page canvas").getBoundingClientRect();
    const bar = document.querySelector(".document-bar").getBoundingClientRect();
    return { wide: document.documentElement.scrollWidth, left: canvas.left, right: canvas.right, top: bar.top, width: canvas.width };
  });
  assert.ok(phone.wide <= 390 && phone.left >= 0 && phone.right <= 390 && phone.width > 300, `the page does not fit the phone: ${JSON.stringify(phone)}`);
  assert.ok(phone.top >= 0 && phone.top < 844, `the document opened off the screen: ${JSON.stringify(phone)}`);
  await page.click(`button[aria-label="Next page"]`);
  await until("the second page on the phone", async () => (await page.innerText(".document-pages")).includes("Page 2 of 3"));
  await page.screenshot({ path: `${out}/phone.png` });
  step("the same on a phone");
  assert.strictEqual(dialogs, 0, "a document ran something");
});
