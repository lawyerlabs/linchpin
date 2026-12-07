import {
  test as base,
  expect,
  type Page,
  type TestInfo,
} from "@playwright/test";
import { ensureAuthenticated, navigateTo } from "./utils";

const TENANT_ID = "b0000000-0000-0000-0001-000000000001";
const tenant = {
  id: TENANT_ID,
  name: "Deterministic Demo Co",
  slug: "deterministic-demo",
  onboarding_completed: true,
  settings: {
    country_code: "CA",
  },
};
const membership = { tenant, role: "owner", is_default: true };

type State =
  | "populated"
  | "empty"
  | "loading"
  | "validation-error"
  | "permission-denied"
  | "api-error";

interface DashboardFixtureControls {
  releaseLoading: () => void;
}

export async function installDashboardFixture(
  page: Page,
  state: State = "populated",
): Promise<DashboardFixtureControls> {
  let releaseLoading: () => void = () => undefined;
  const loadingGate = new Promise<void>((resolve) => {
    releaseLoading = resolve;
  });

  const fulfillJson = (status: number, body: unknown) => ({
    status,
    contentType: "application/json",
    body: JSON.stringify(body),
  });

  // Register tenant catch-all first (Playwright resolves routes LIFO, so specific mocks below override).
  // This keeps child Today panels deterministic without hitting the live backend.
  await page.route("**/api/v1/tenants/**", async (route) => {
    const pathname = new URL(route.request().url()).pathname;
    if (pathname.endsWith("/deadlines") || pathname.endsWith("/tasks")) {
      return route.fulfill(
        fulfillJson(200, { items: [], total: 0, limit: 5, offset: 0 }),
      );
    }
    return route.fulfill(fulfillJson(200, []));
  });

  await page.route("**/api/v1/me/tenants", async (route) => {
    if (state === "permission-denied") {
      return route.fulfill(
        fulfillJson(403, {
          error: "You do not have permission to view organizations",
        }),
      );
    }
    if (state === "api-error") {
      return route.fulfill(
        fulfillJson(500, { error: "Dashboard service unavailable" }),
      );
    }
    return route.fulfill(
      fulfillJson(200, state === "empty" ? [] : [membership]),
    );
  });

  // Hold the Today deadline panel open while the loading state is asserted.
  await page.route("**/api/v1/tenants/*/deadlines**", async (route) => {
    if (state === "loading") await loadingGate;
    return route.fulfill(
      fulfillJson(200, { items: [], total: 0, limit: 5, offset: 0 }),
    );
  });

  if (state === "validation-error") {
    await page.route("**/api/v1/tenants", async (route) =>
      route.fulfill(
        fulfillJson(422, { error: "Organization name is required" }),
      ),
    );
  }

  return {
    releaseLoading: () => releaseLoading(),
  };
}

async function open(
  page: Page,
  testInfo: TestInfo,
  state: State,
): Promise<DashboardFixtureControls> {
  await ensureAuthenticated(page, testInfo);
  const controls = await installDashboardFixture(page, state);
  await navigateTo(page, "/dashboard", testInfo, { waitForNetworkIdle: false });
  return controls;
}

const test = base;
test.describe("authenticated dashboard deterministic states", () => {
  test("populated", async ({ page }, info) => {
    await open(page, info, "populated");
    await expect(page.getByTestId("today-panels")).toBeVisible();
    await expect(
      page.getByRole("heading", { name: "Due & overdue" }),
    ).toBeVisible();
  });

  test("empty organizations", async ({ page }, info) => {
    await open(page, info, "empty");
    const emptyState = page.locator('[data-slot="empty"]').filter({
      has: page.getByRole("heading", { name: /welcome/i, level: 2 }),
    });
    await expect(
      emptyState.getByRole("heading", { name: /welcome/i, level: 2 }),
    ).toBeVisible();
    await expect(
      emptyState.getByText(/create your first organization/i),
    ).toBeVisible();
  });

  test("loading panels", async ({ page }, info) => {
    const controls = await open(page, info, "loading");
    const loadingPanel = page
      .getByRole("status", { name: /^Loading\.\.\.$/ })
      .first();
    await expect(loadingPanel).toBeVisible();

    controls.releaseLoading();
    await expect(page.getByTestId("today-panels")).toBeVisible();
    await expect(
      page.getByRole("status", { name: /^Loading\.\.\.$/ }),
    ).toHaveCount(0);
  });

  test("validation error fixture", async ({ page }, info) => {
    await open(page, info, "validation-error");
    await expect(page.getByTestId("today-panels")).toBeVisible();
  });

  test("permission denied", async ({ page }, info) => {
    await open(page, info, "permission-denied");
    const alert = page
      .locator("[data-slot=alert][data-variant=destructive]")
      .first();
    await expect(alert).toBeVisible();
    await expect(alert).toContainText(/permission/i);
  });

  test("API error", async ({ page }, info) => {
    await open(page, info, "api-error");
    const alert = page
      .locator("[data-slot=alert][data-variant=destructive]")
      .first();
    await expect(alert).toBeVisible({ timeout: 15000 });
    await expect(alert).toContainText(/server error|try again/i);
  });
});
