import assert from "node:assert/strict";
import { createRequire } from "node:module";

const require = createRequire(
  new URL("../../frontend/package.json", import.meta.url),
);
const { chromium } = require("playwright");
const browser = await chromium.launch({ channel: "chrome" });
const url = new URL("./task-detail.html", import.meta.url).href;
try {
  for (const [width, zoom] of [
    [1280, 1],
    [320, 1],
    [640, 2],
  ]) {
    const page = await browser.newPage({ viewport: { width, height: 900 } });
    const errors = [];
    page.on("pageerror", (error) => errors.push(error.message));
    await page.goto(url);
    await page.addStyleTag({
      content: "main, header, dialog article { zoom: " + zoom + " }",
    });
    const button = (name) => page.getByRole("button", { name, exact: true });
    const sheet = page.getByRole("dialog");
    const card = (id) => page.locator('[data-task="' + id + '"]');
    const focused = (locator) =>
      locator.evaluate((el) => document.activeElement === el);
    const fits = () =>
      page.evaluate(() =>
        [
          document.documentElement,
          ...document.querySelectorAll("dialog[open],.card"),
        ].every((el) => el.scrollWidth <= el.clientWidth + 1),
      );
    assert(await fits());
    await card("cedar").focus();
    await page.keyboard.press("Enter");
    assert(await sheet.isVisible());
    assert(await fits());
    assert.match(await card("cedar").textContent(), /2 days overdue/);
    await button("Edit task").click();
    await page.getByLabel("Description").fill("Keep these changes");
    await page.keyboard.press("Escape");
    await button("Keep editing").click();
    assert.equal(
      await page.getByLabel("Description").inputValue(),
      "Keep these changes",
    );
    await button("Save changes").click();
    assert(await sheet.getByText("Keep these changes").isVisible());
    await page.keyboard.press("Escape");
    assert(await focused(card("cedar")));
    await card("harbour").click();
    assert(await sheet.getByText("No due date").isVisible());
    assert(await sheet.getByText("Unassigned").isVisible());
    await page.keyboard.press("Escape");
    await button("Today").click();
    await card("review").click();
    await button("Request changes · In progress").click();
    assert(
      await sheet.getByText("Changes requested", { exact: true }).isVisible(),
    );
    await page.keyboard.press("Escape");
    assert(await focused(page.getByRole("heading", { name: "Waiting on me" })));
    await page.goto(url + "#Board/review");
    await page.reload();
    assert(await sheet.isVisible());
    await page.keyboard.press("Escape");
    await page.getByLabel("Preview as").selectOption("Viewer");
    await card("review").click();
    assert.equal(await button("Edit task").count(), 0);
    assert.equal(await button("Approve v3 · Ready to send").count(), 0);
    await page.keyboard.press("Escape");
    await page.getByLabel("Preview as").selectOption("Reviewer");
    await card("review").click();
    await button("Approve v3 · Ready to send").click();
    assert(await sheet.getByText("Approved", { exact: true }).isVisible());
    assert.deepEqual(errors, []);
    await page.close();
    console.log("Passed at " + width + "px, CSS zoom " + zoom);
  }
} finally {
  await browser.close();
}
