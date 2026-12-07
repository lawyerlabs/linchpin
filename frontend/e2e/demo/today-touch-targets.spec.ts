import { expect, test, type Page } from "@playwright/test";
import { ensureAuthenticated, navigateTo } from "./utils";

// Today touch targets on the live demo dashboard: the real Today-panel Buttons, the shell search Input,
// and the "All my deadlines" link must be at least 44px tall below the 30rem breakpoint, and the document
// must not scroll horizontally. Practice reads are mocked (as in today.spec.ts) so the panels render
// with tasks; sign-in, tenant and layout are live. No copied class lists, no env gates.
const MATTER = {
  id: "e2e-matter-1",
  name: "Commercial lease review",
  client_name: "Synthetic Holdings",
  contact_id: "e2e-contact-1",
  reference: "M-001",
  stage: null,
  responsible_lawyer_name: null,
  next_key_date: null,
  outstanding_reviews: 1,
};
const task = (id: string, title: string, due_date: string | null) => ({
  id,
  title,
  due_date,
  matter_id: MATTER.id,
  contact_id: MATTER.contact_id,
  board_id: "b-1",
  column_id: "c-1",
  tenant_id: "t",
  description: "",
  assignee_user_id: null,
  created_by: "u",
  created_at: "2026-11-01T00:00:00Z",
  updated_at: "2026-11-01T00:00:00Z",
});
const pageOf = (items: unknown[], total = items.length) => ({
  items,
  total,
  limit: 5,
  offset: 0,
});

async function mockPracticeData(page: Page) {
  await page.route(
    /\/api\/v1\/tenants\/[^/]+\/(deadlines|tasks|matters)(\/[^/?]+)?(\?.*)?$/,
    (route) => {
      const url = new URL(route.request().url());
      const json = (body: unknown) =>
        route.fulfill({
          contentType: "application/json",
          body: JSON.stringify(body),
        });
      if (url.pathname.endsWith("/deadlines")) {
        return json(
          url.searchParams.get("period") === "overdue"
            ? pageOf(
                [task("e2e-t-1", "File statement of claim", "2026-01-05")],
                2,
              )
            : pageOf([task("e2e-t-2", "Send closing agenda", "2099-01-05")], 4),
        );
      }
      if (url.pathname.endsWith("/tasks"))
        return json(pageOf([task("e2e-t-3", "Review NDA draft", null)]));
      if (url.pathname.endsWith("/matters")) return json([MATTER]);
      return json(MATTER);
    },
  );
}

test.describe("Today touch targets", () => {
  test.beforeEach(async ({ page }, testInfo) => {
    await mockPracticeData(page);
    await ensureAuthenticated(page, testInfo);
  });

  for (const width of [320, 390, 480]) {
    test(`Today controls are at least 44px tall with no horizontal overflow at ${width}px`, async ({
      page,
    }, testInfo) => {
      await page.setViewportSize({ width, height: 800 });
      await navigateTo(page, "/dashboard", testInfo);
      const due = page.getByRole("region", { name: "Due & overdue" });
      await expect(
        due.getByRole("link", { name: "All my deadlines" }),
      ).toBeVisible();

      // Real Button instances on Today: task card footer controls and the empty-state/rail actions.
      const buttons = page.locator(
        '[data-testid="today-panels"] [data-slot="button"]',
      );
      expect(await buttons.count(), "Today Buttons rendered").toBeGreaterThan(
        0,
      );

      const targets = [
        {
          name: "All my deadlines link",
          locator: due.getByRole("link", { name: "All my deadlines" }),
        },
        ...Array.from({ length: await buttons.count() }, (_, i) => ({
          name: `Today button ${i}`,
          locator: buttons.nth(i),
        })),
      ];

      for (const { name, locator } of targets) {
        const box = await locator.boundingBox();
        expect(box, name).not.toBeNull();
        expect(
          box!.height,
          `${name} height at ${width}px`,
        ).toBeGreaterThanOrEqual(44);
      }

      // Real shell search Input: opened through the layout's own Control+K trigger, measured in the dialog.
      await page
        .locator('button[aria-keyshortcuts="Control+K Meta+K"]')
        .click();
      const searchInput = page.getByPlaceholder("Search pages");
      await expect(searchInput).toBeVisible();
      // The dialog animates in; poll until the settled height is measured instead of reading the first frame.
      await expect
        .poll(async () => (await searchInput.boundingBox())?.height ?? 0, {
          message: `search Input height at ${width}px`,
        })
        .toBeGreaterThanOrEqual(44);
      await page.keyboard.press("Escape");

      const { scrollWidth, clientWidth } = await page.evaluate(() => ({
        scrollWidth: document.documentElement.scrollWidth,
        clientWidth: document.documentElement.clientWidth,
      }));
      expect(
        scrollWidth - clientWidth,
        `documentElement overflow at ${width}px`,
      ).toBeLessThanOrEqual(0);
    });
  }
});
