import {
  expect,
  test,
  type APIRequestContext,
  type Page,
} from "@playwright/test";
import { randomUUID } from "node:crypto";
import { waitForRouteReady } from "./utils";

// Focused smoke for the matter hub (feat/matter-hub): desktop details/client tabs,
// keyboard tab behavior, mobile details-before-tasks ordering, and task/upcoming
// section states. Live local branch API, no mocks, no reset (a reset would drop the
// demo tenants' licensing bindings). Synthetic-tenant pattern from
// matter-draft-review.spec.ts: each test registers its own user, firm, client and
// matters with relative due dates, so nothing depends on demo database contents.

const apiURL = process.env.PUBLIC_API_URL;
const baseURL = process.env.BASE_URL || "http://localhost:5173";
const loopback = (url: string) =>
  ["localhost", "127.0.0.1", "[::1]"].includes(new URL(url).hostname);
test.skip(
  !apiURL || !loopback(baseURL) || !loopback(apiURL),
  "Provisions synthetic records on a disposable local stack",
);

const ARTIFACTS = "test-results/matter-hub-smoke";

// YYYY-MM-DD relative to today (UTC). The upcoming query is due_date>=today in the
// tenant timezone; ±2 day margins keep these firmly on the right side of that floor
// even if the tenant timezone differs from UTC by a full day.
const day = (offset: number) =>
  new Date(Date.now() + offset * 86400_000).toISOString().slice(0, 10);

interface HubFixture {
  tokens: { access_token: string; refresh_token: string };
  tenantID: string;
  contactID: string;
  clientName: string;
  email: string;
  phone: string;
  withTasks: string;
  withoutTasks: string;
  upcomingTitles: string[];
  overdueTitles: string[];
}

async function createHubFixtures(
  request: APIRequestContext,
): Promise<HubFixture> {
  const api = apiURL! + "/api/v1";
  const suffix = randomUUID();
  const credentials = {
    email: `hub-${suffix}@example.com`,
    password: randomUUID(),
  };
  await expect(
    await request.post(api + "/auth/register", {
      data: { ...credentials, name: "Synthetic hub owner" },
    }),
  ).toBeOK();
  const login = await request.post(api + "/auth/login", { data: credentials });
  await expect(login).toBeOK();
  const tokens = await login.json();
  const headers = { Authorization: "Bearer " + tokens.access_token };
  const post = async (url: string, data: object) => {
    const response = await request.post(url, { headers, data });
    await expect(response).toBeOK();
    return response.json();
  };
  const tenant = await post(api + "/tenants", {
    name: "Synthetic hub firm",
    slug: "hub-" + suffix,
  });
  const root = api + "/tenants/" + tenant.id;
  const clientName = "Hub Client " + suffix.slice(0, 8);
  const email = `client-${suffix}@example.com`;
  const phone = "+1 416-555-0199";
  const contact = await post(root + "/contacts", {
    name: clientName,
    contact_type: "CUSTOMER",
    email,
    phone,
  });
  const matter = (name: string) =>
    post(root + "/contacts/" + contact.id + "/matters", { name });
  const withTasks = await matter("Hub populated matter");
  const withoutTasks = await matter("Hub empty matter");

  const board = await post(root + "/task-boards", { name: "Hub board" });
  const open = await post(root + "/task-boards/" + board.id + "/columns", {
    name: "Doing",
    position: 0,
  });
  const createTask = (title: string, due: string) =>
    post(root + "/matters/" + withTasks.id + "/tasks", {
      board_id: board.id,
      column_id: open.id,
      title,
      due_date: due,
    });
  // Open tasks shows every incomplete task; upcoming filters to due_date >= today,
  // so the overdue pair must stay out of that slice.
  const overdueTitles = ["Hub overdue retainer", "Hub overdue NUANS search"];
  const upcomingTitles = [
    "Hub upcoming resolutions",
    "Hub upcoming closing report",
  ];
  for (const [i, title] of overdueTitles.entries())
    await createTask(title, day(-2 - i));
  for (const [i, title] of upcomingTitles.entries())
    await createTask(title, day(1 + i));

  return {
    tokens,
    tenantID: tenant.id,
    contactID: contact.id,
    clientName,
    email,
    phone,
    withTasks: withTasks.id,
    withoutTasks: withoutTasks.id,
    upcomingTitles,
    overdueTitles,
  };
}

// Clean-console standard: gather error-level console messages and page errors per page load.
function trackConsoleErrors(page: Page): string[] {
  const errors: string[] = [];
  page.on("console", (msg) => {
    if (msg.type() === "error") errors.push(msg.text());
  });
  page.on("pageerror", (err) => errors.push(String(err)));
  return errors;
}

async function openMatterHub(page: Page, fx: HubFixture, matterID: string) {
  await page.addInitScript(({ access_token, refresh_token }) => {
    sessionStorage.setItem("access_token", access_token);
    sessionStorage.setItem("refresh_token", refresh_token);
  }, fx.tokens);
  await page.goto(`/matters/${matterID}?tenant=${fx.tenantID}`);
  await waitForRouteReady(page, '[role="tablist"] [role="tab"]');
}

test.describe("matter hub smoke", () => {
  test("desktop: matter details by default, client tab lazy-fetches contact", async ({
    page,
    request,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const fx = await createHubFixtures(request);
    let clientFetches = 0;
    page.on("request", (req) => {
      if (req.url().includes(`/contacts/${fx.contactID}`)) clientFetches++;
    });
    await openMatterHub(page, fx, fx.withTasks);

    // Matter details tab is selected by default.
    const matterTab = page.getByRole("tab", { name: "Matter details" });
    await expect(matterTab).toHaveAttribute("aria-selected", "true");
    // Persisted matter fields render in the details dl.
    await expect(page.getByRole("link", { name: fx.clientName })).toBeVisible();
    await expect(
      page.getByText(
        "Dated incomplete tasks only, not legal limitation dates.",
      ),
    ).toBeVisible();
    // Client contact is NOT fetched while the details tab is shown.
    expect(clientFetches).toBe(0);
    await page.screenshot({
      path: `${ARTIFACTS}/desktop-matter-details.png`,
      fullPage: true,
    });

    // Opening Client details lazy-fetches the linked contact once.
    const [clientReq] = await Promise.all([
      page.waitForRequest((req) =>
        req.url().includes(`/contacts/${fx.contactID}`),
      ),
      page.getByRole("tab", { name: "Client details" }).click(),
    ]);
    expect(clientReq).toBeTruthy();
    await expect(
      page.getByRole("tab", { name: "Client details" }),
    ).toHaveAttribute("aria-selected", "true");
    await expect(page.getByText(fx.email)).toBeVisible();
    await expect(page.getByText(fx.phone)).toBeVisible();
    await page.screenshot({
      path: `${ARTIFACTS}/desktop-client-details.png`,
      fullPage: true,
    });
    expect(clientFetches).toBe(1);
    expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
  });

  test("keyboard: arrow keys move selection between tabs", async ({
    page,
    request,
  }) => {
    const fx = await createHubFixtures(request);
    await openMatterHub(page, fx, fx.withTasks);

    const matterTab = page.getByRole("tab", { name: "Matter details" });
    const clientTab = page.getByRole("tab", { name: "Client details" });
    await matterTab.click();
    await expect(matterTab).toHaveAttribute("aria-selected", "true");

    // bits-ui roving tabindex: ArrowRight moves selection to Client details and activates it.
    await matterTab.focus();
    await page.keyboard.press("ArrowRight");
    await expect(clientTab).toHaveAttribute("aria-selected", "true");
    await expect(page.getByText(fx.email)).toBeVisible();

    await clientTab.focus();
    await page.keyboard.press("ArrowLeft");
    await expect(matterTab).toHaveAttribute("aria-selected", "true");
  });

  test("task and upcoming sections: populated states", async ({
    page,
    request,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const fx = await createHubFixtures(request);
    await openMatterHub(page, fx, fx.withTasks);

    // Open tasks list: incomplete tasks link to the board.
    const tasksSection = page.locator("section", {
      has: page.getByRole("heading", { name: "Open tasks" }),
    });
    for (const title of [...fx.overdueTitles, ...fx.upcomingTitles]) {
      await expect(
        tasksSection.getByRole("link", { name: title }),
      ).toBeVisible();
    }
    await expect(
      tasksSection.getByRole("link", { name: "All tasks on the board" }),
    ).toBeVisible();

    // Upcoming region: dated incomplete tasks from today onward, with due dates.
    const upcoming = page.getByRole("region", {
      name: "Upcoming task due dates",
    });
    await expect(
      upcoming.getByText(
        "Dated incomplete tasks only, not legal limitation dates.",
      ),
    ).toBeVisible();
    for (const [i, title] of fx.upcomingTitles.entries()) {
      await expect(upcoming.getByRole("link", { name: title })).toBeVisible();
      await expect(
        upcoming.locator(`time[datetime="${day(1 + i)}"]`),
      ).toBeVisible();
    }
    // Overdue tasks must not appear in the upcoming slice.
    for (const title of fx.overdueTitles) {
      await expect(upcoming.getByRole("link", { name: title })).toHaveCount(0);
    }
    await expect(
      upcoming
        .locator('a[href*="boards"]')
        .filter({ hasText: "more on the board" }),
    ).toHaveCount(0);
    expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
  });

  test("task and upcoming sections: empty states on a matter without tasks", async ({
    page,
    request,
  }) => {
    const consoleErrors = trackConsoleErrors(page);
    const fx = await createHubFixtures(request);
    await openMatterHub(page, fx, fx.withoutTasks);

    const tasksSection = page.locator("section", {
      has: page.getByRole("heading", { name: "Open tasks" }),
    });
    await expect(tasksSection.getByText(/No open tasks/)).toBeVisible();
    const upcoming = page.getByRole("region", {
      name: "Upcoming task due dates",
    });
    await expect(
      upcoming.getByText("No incomplete tasks with upcoming due dates."),
    ).toBeVisible();
    expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
  });

  test("mobile: details tabs order before tasks and upcoming sections", async ({
    page,
    request,
  }) => {
    const fx = await createHubFixtures(request);
    await page.setViewportSize({ width: 390, height: 844 });
    await openMatterHub(page, fx, fx.withTasks);

    const tablist = page.getByRole("tablist", {
      name: "Matter and client details",
    });
    const tasksHeading = page.getByRole("heading", { name: "Open tasks" });
    const upcomingHeading = page.getByRole("heading", {
      name: "Upcoming task due dates",
    });
    await expect(tablist).toBeVisible();
    await expect(tasksHeading).toBeVisible();
    await expect(upcomingHeading).toBeVisible();

    const tabY = (await tablist.boundingBox())!.y;
    const tasksY = (await tasksHeading.boundingBox())!.y;
    const upcomingY = (await upcomingHeading.boundingBox())!.y;
    expect(
      tabY,
      "details tabs must render before tasks on mobile",
    ).toBeLessThan(tasksY);
    expect(tasksY, "tasks must render before upcoming on mobile").toBeLessThan(
      upcomingY,
    );
    await page.screenshot({
      path: `${ARTIFACTS}/mobile-hub.png`,
      fullPage: true,
    });
  });
});
