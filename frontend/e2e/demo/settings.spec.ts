import {
  test,
  expect,
  type Page,
  type Response,
  type TestInfo,
} from "@playwright/test";
import {
  ensureAuthenticated,
  navigateTo,
  ensureDemoTenant,
  waitForRouteReady,
  getDemoCredentials,
} from "./utils";

const routeLoadTimeout = 30_000;
const apiResponseTimeout = 30_000;

interface TenantResponse {
  id: string;
  name: string;
  settings?: {
    reg_code?: string;
    email?: string;
    phone?: string;
    address?: string;
    timezone?: string;
    date_format?: string;
  };
}

function responsePath(responseUrl: string): string {
  return new URL(responseUrl).pathname;
}

function tenantResponse(tenantId: string) {
  return (response: Response): boolean =>
    response.request().method() === "GET" &&
    response.status() === 200 &&
    responsePath(response.url()).endsWith(`/tenants/${tenantId}`);
}

function updateTenantResponse(tenantId: string) {
  return (response: Response): boolean =>
    response.request().method() === "PUT" &&
    response.status() === 200 &&
    responsePath(response.url()).endsWith(`/tenants/${tenantId}`);
}

function settingsLinks(page: Page) {
  return page.getByRole("navigation", { name: "Settings pages" });
}

async function openSettingsOverview(page: Page, testInfo: TestInfo) {
  await navigateTo(page, "/settings", testInfo, {
    waitForNetworkIdle: false,
  });
  await waitForRouteReady(page, 'nav[aria-label="Settings pages"]');
}

async function openCompanySettingsFromOverview(
  page: Page,
  testInfo: TestInfo,
): Promise<TenantResponse> {
  const { tenantId } = getDemoCredentials(testInfo);
  const tenantLoaded = page.waitForResponse(tenantResponse(tenantId), {
    timeout: apiResponseTimeout,
  });

  await settingsLinks(page)
    .locator(`a[href="/settings/company?tenant=${tenantId}"]`)
    .click();

  const tenantResult = await tenantLoaded;
  await waitForRouteReady(page, "#company-settings-form", routeLoadTimeout);

  return (await tenantResult.json()) as TenantResponse;
}

test.describe("Demo Settings", () => {
  test.beforeEach(async ({ page }, testInfo) => {
    await ensureAuthenticated(page, testInfo);
    await ensureDemoTenant(page, testInfo);
  });

  test("verifies settings destinations and saves company settings", async ({
    page,
  }, testInfo) => {
    const { tenantId } = getDemoCredentials(testInfo);
    await openSettingsOverview(page, testInfo);

    await expect(
      page.getByRole("heading", { name: /settings|seaded/i, level: 1 }),
    ).toBeVisible();

    // Workspace groups first, then the person's own settings (#234).
    const expectedTargets = [
      "/settings/company",
      "/settings/modules",
      "/settings/users",
      "/settings/audit",
      "/settings/email",
      "/settings/plugins",
      // Only instance operators see plugin administration.
      ...(process.env.EXPECT_INSTANCE_OPERATOR === "true"
        ? ["/admin/plugins"]
        : []),
      "/settings/security",
      "/settings/api-access",
    ];

    await expect(settingsLinks(page).locator("a")).toHaveCount(
      expectedTargets.length,
    );
    for (const target of expectedTargets) {
      await expect(
        settingsLinks(page).locator(`a[href="${target}?tenant=${tenantId}"]`),
      ).toBeVisible();
    }

    const loadedTenant = await openCompanySettingsFromOverview(page, testInfo);
    await expect(page).toHaveURL(
      new RegExp(`/settings/company\\?tenant=${tenantId}`),
    );
    await expect(page.locator("#companyName")).toHaveValue(loadedTenant.name);
    await expect(page.locator("#timezone")).toHaveValue(
      loadedTenant.settings?.timezone || "America/Toronto",
    );
    await expect(page.locator("#regCode")).toBeVisible();
    await expect(page.locator("#email")).toBeVisible();
    await expect(page.locator("#phone")).toBeVisible();
    await expect(page.locator("#address")).toBeVisible();

    const suffix = `${testInfo.parallelIndex}${testInfo.repeatEachIndex}${Date.now()
      .toString()
      .slice(-4)}`;
    const regCode = `9${suffix}`.slice(0, 8);
    const email = `settings-${suffix}@example.com`;
    const phone = `+1 416${suffix.slice(-7)}`;
    const address = `E2E Settings Street ${suffix}, Toronto`;
    const dateFormat = "YYYY-MM-DD";

    await page.locator("#regCode").fill(regCode);
    await page.locator("#email").fill(email);
    await page.locator("#phone").fill(phone);
    await page.locator("#address").fill(address);
    await page.locator("#dateFormat").selectOption(dateFormat);

    const updateResponsePromise = page.waitForResponse(
      updateTenantResponse(tenantId),
      { timeout: apiResponseTimeout },
    );
    await page
      .locator("button[form='company-settings-form'][type='submit']")
      .click();
    const updateResponse = await updateResponsePromise;
    const updatePayload = updateResponse.request().postDataJSON() as {
      settings?: Record<string, unknown>;
    };
    const updatedTenant = (await updateResponse.json()) as TenantResponse;

    expect(updatePayload.settings?.reg_code).toBe(regCode);
    expect(updatePayload.settings?.email).toBe(email);
    expect(updatePayload.settings?.phone).toBe(phone);
    expect(updatePayload.settings?.address).toBe(address);
    expect(updatePayload.settings?.date_format).toBe(dateFormat);
    expect(updatedTenant.settings?.reg_code).toBe(regCode);
    expect(updatedTenant.settings?.email).toBe(email);
    expect(updatedTenant.settings?.phone).toBe(phone);
    expect(updatedTenant.settings?.address).toBe(address);
    expect(updatedTenant.settings?.date_format).toBe(dateFormat);
    await expect(page.locator("[data-slot=alert][data-variant=success]")).toContainText(
      /settings saved|seaded salvestatud/i,
    );
    await expect(page.locator("#regCode")).toHaveValue(regCode);

    const reloadResponsePromise = page.waitForResponse(
      tenantResponse(tenantId),
      {
        timeout: apiResponseTimeout,
      },
    );
    await page.reload();
    const reloadResponse = await reloadResponsePromise;
    const reloadedTenant = (await reloadResponse.json()) as TenantResponse;
    await waitForRouteReady(page, "#company-settings-form", routeLoadTimeout);

    expect(reloadedTenant.settings?.reg_code).toBe(regCode);
    expect(reloadedTenant.settings?.email).toBe(email);
    expect(reloadedTenant.settings?.phone).toBe(phone);
    expect(reloadedTenant.settings?.address).toBe(address);
    expect(reloadedTenant.settings?.date_format).toBe(dateFormat);
    await expect(page.locator("#regCode")).toHaveValue(regCode);
    await expect(page.locator("#email")).toHaveValue(email);
    await expect(page.locator("#phone")).toHaveValue(phone);
    await expect(page.locator("#address")).toHaveValue(address);
    await expect(page.locator("#dateFormat")).toHaveValue(dateFormat);
  });
});
