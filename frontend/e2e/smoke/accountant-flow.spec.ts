import { test, expect, Page } from "@playwright/test";
import {
  ensureAuthenticated,
  ensureDemoTenant,
  navigateTo,
} from "../demo/utils";

async function expectVisible(page: Page, selectors: string[]) {
  for (const selector of selectors) {
    const locator = page.locator(selector).first();
    if (await locator.isVisible().catch(() => false)) {
      return;
    }
  }

  throw new Error(
    `Expected one of these selectors to be visible: ${selectors.join(", ")}`,
  );
}

test.describe("Smoke - Core Accountant Flow", () => {
  test.beforeEach(async ({ page }, testInfo) => {
    await ensureAuthenticated(page, testInfo);
    await ensureDemoTenant(page, testInfo);
  });

  test("dashboard loads for an authenticated tenant", async ({
    page,
  }, testInfo) => {
    await navigateTo(page, "/dashboard", testInfo);

    await expect(page).toHaveURL(/dashboard/);
    await expectVisible(page, [
      "main h1",
      ".dashboard-header",
      '[data-testid="dashboard"]',
    ]);
  });

  test("contacts page renders", async ({ page }, testInfo) => {
    await navigateTo(page, "/contacts", testInfo);

    await expect(page).toHaveURL(/contacts/);
    await expect(page.locator("main").first()).toBeVisible({ timeout: 10000 });
  });

  test("matters page renders", async ({ page }, testInfo) => {
    await navigateTo(page, "/matters", testInfo);

    await expect(page).toHaveURL(/matters/);
    await expect(page.locator("main").first()).toBeVisible({ timeout: 10000 });
  });

  test("boards page renders", async ({ page }, testInfo) => {
    await navigateTo(page, "/boards", testInfo);

    await expect(page).toHaveURL(/boards/);
    await expect(page.locator("main").first()).toBeVisible({ timeout: 10000 });
  });

  test("files page renders", async ({ page }, testInfo) => {
    await navigateTo(page, "/files", testInfo);

    await expect(page).toHaveURL(/files/);
    await expect(page.locator("main").first()).toBeVisible({ timeout: 10000 });
  });
});

test("Estonian payroll and filing routes return 404", async ({ request }) => {
  for (const path of [
    "/employees", "/employees/absences", "/payroll", "/payroll/calculator",
    "/tax", "/tsd", "/vat-returns",
  ]) {
    const response = await request.get(path);
    expect(response.status(), path).toBe(404);
  }
});
