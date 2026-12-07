import { test, expect, type Page, type TestInfo } from "@playwright/test";
import {
  ensureAuthenticated,
  navigateTo,
  ensureDemoTenant,
  getDemoCredentials,
} from "./utils";
import {
  deleteCreatedContacts,
  resolveConfiguredApiOrigin,
  type CreatedContact,
} from "./contacts-cleanup";

interface ContactResponse {
  id: string;
  name: string;
  contact_type: "CUSTOMER" | "SUPPLIER" | "BOTH";
  email?: string;
  phone?: string;
  country_code?: string;
}

async function waitForContactsLoaded(page: Page) {
  await expect(async () => {
    const isLoading = await page
      .getByText(/^Loading\.\.\.$|^Laadimine\.\.\.$/i)
      .first()
      .isVisible()
      .catch(() => false);
    const hasTable = await page
      .locator('[role="grid"] [role="row"][data-id]')
      .first()
      .isVisible()
      .catch(() => false);
    const hasEmpty = await page
      .locator(".empty-state")
      .isVisible()
      .catch(() => false);
    expect(!isLoading && (hasTable || hasEmpty)).toBeTruthy();
  }).toPass({ timeout: 15000 });
}

async function openContacts(page: Page, testInfo: TestInfo) {
  await navigateTo(page, "/contacts", testInfo);
  await waitForContactsLoaded(page);
}

function contactRow(page: Page, name: string) {
  return page
    .locator('[role="grid"] [role="row"][data-id]')
    .filter({ hasText: name });
}

function typeFilter(page: Page) {
  return page.locator(".filters select").first();
}

function searchInput(page: Page) {
  return page.locator(".filters input.search-input");
}

async function searchContacts(page: Page, query: string) {
  await searchInput(page).fill(query);
  await page.getByRole("button", { name: /^(search|otsi)$/i }).click();
  await waitForContactsLoaded(page);
}

async function createContact(
  page: Page,
  created: CreatedContact[],
  apiOrigin: string,
  overrides: Partial<ContactResponse> = {},
): Promise<ContactResponse> {
  const unique = Date.now().toString(36);
  const name = overrides.name ?? `Workflow Contact ${unique}`;
  await page.getByRole("button", { name: /new contact|uus kontakt/i }).click();

  const modal = page.locator('[role="dialog"], .modal').first();
  await expect(modal).toBeVisible({ timeout: 5000 });
  await modal.locator("#contact-name").fill(name);
  await modal
    .locator("#contact-type")
    .selectOption(overrides.contact_type ?? "CUSTOMER");
  await modal
    .locator("#contact-email")
    .fill(overrides.email ?? `workflow-${unique}@example.com`);
  await modal.locator("#contact-phone").fill(overrides.phone ?? "+14165550101");
  await modal.locator("#contact-address").fill("Workflow Street 1");
  await modal.locator("#contact-city").fill("Toronto");
  await modal.locator("#contact-postal").fill("M5V 2T6");
  await modal.locator("#contact-country").selectOption("CA");

  const createResponsePromise = page.waitForResponse((response) => {
    const url = new URL(response.url());
    return (
      response.request().method() === "POST" &&
      /\/api\/v1\/tenants\/[^/]+\/contacts$/.test(url.pathname)
    );
  });
  await modal.getByRole("button", { name: /create|loo/i }).click();
  const response = await createResponsePromise;
  expect(response.ok()).toBeTruthy();
  const contact = (await response.json()) as ContactResponse;
  const origin = new URL(response.url()).origin;
  if (origin !== apiOrigin) {
    throw new Error(
      `contact create hit ${origin}, expected ${apiOrigin}; not tracked for cleanup`,
    );
  }
  created.push({ id: contact.id, origin });

  await expect(contactRow(page, contact.name)).toBeVisible({ timeout: 10000 });
  return contact;
}

test.describe("Demo Contacts", () => {
  test.beforeEach(async ({ page }, testInfo) => {
    await ensureAuthenticated(page, testInfo);
    await ensureDemoTenant(page, testInfo);
    await openContacts(page, testInfo);
  });

  test("displays seeded contacts, filters, edits, and deletes", async ({
    page,
  }, testInfo) => {
    const apiOrigin = resolveConfiguredApiOrigin(process.env);
    const tenantId = getDemoCredentials(testInfo).tenantId;
    const created: CreatedContact[] = [];
    let bodyError: unknown;
    try {
      await expect(
        page.getByRole("heading", { name: /contacts|kontaktid/i }),
      ).toBeVisible();
      await expect(
        page.getByRole("button", { name: /new contact|uus kontakt/i }),
      ).toBeVisible();
      await expect(
        page.getByRole("button", {
          name: /import contacts|impordi kontaktid/i,
        }),
      ).toBeVisible();
      await expect(
        page.locator('[role="grid"] [role="row"][data-id]').first(),
      ).toBeVisible();
      await expect(page.getByText("Lakeshore").first()).toBeVisible();
      await expect(page.getByText("Rideau").first()).toBeVisible();
      await expect(page.getByText("Office Supplies Ltd")).toBeVisible();
      await expect(
        page.locator('[role="grid"] [role="row"][data-id]'),
      ).toHaveCount(7, {
        timeout: 10000,
      });
      await expect(page.getByRole("grid")).toContainText("@");
      await expect(
        page
          .getByRole("grid")
          .getByRole("button", { name: /edit|muuda/i })
          .first(),
      ).toBeVisible();
      await expect(
        page
          .getByRole("grid")
          .getByRole("button", { name: /delete|kustuta/i })
          .first(),
      ).toBeVisible();

      const unique = Date.now().toString(36);
      const contact = await createContact(page, created, apiOrigin, {
        name: `Workflow Customer ${unique}`,
        contact_type: "CUSTOMER",
        email: `customer-${unique}@example.com`,
      });

      await searchContacts(page, contact.name);
      await expect(contactRow(page, contact.name)).toBeVisible({
        timeout: 10000,
      });

      await typeFilter(page).selectOption("CUSTOMER");
      await waitForContactsLoaded(page);
      await expect(contactRow(page, contact.name)).toBeVisible({
        timeout: 10000,
      });

      await typeFilter(page).selectOption("SUPPLIER");
      await waitForContactsLoaded(page);
      await expect(contactRow(page, contact.name)).toHaveCount(0);

      await typeFilter(page).selectOption("");
      await waitForContactsLoaded(page);
      await searchContacts(page, "");

      const editableContact = await createContact(page, created, apiOrigin, {
        name: `Workflow Editable ${unique}`,
        contact_type: "CUSTOMER",
        email: `editable-${unique}@example.com`,
        phone: "+14165550202",
      });

      const updatedName = `Workflow Edited ${unique}`;
      const updatedEmail = `edited-${unique}@example.com`;
      let row = contactRow(page, editableContact.name);
      await row.getByRole("button", { name: /edit|muuda/i }).click();

      const modal = page.locator('[role="dialog"], .modal').first();
      await expect(modal).toBeVisible({ timeout: 5000 });
      await expect(
        modal.getByRole("heading", { name: /edit contact|muuda kontakti/i }),
      ).toBeVisible();
      await modal.locator("#contact-name").fill(updatedName);
      await modal.locator("#contact-email").fill(updatedEmail);
      await modal.locator("#contact-phone").fill("+14165550303");

      const updateResponsePromise = page.waitForResponse(
        (response) =>
          response.request().method() === "PUT" &&
          response.url().includes(`/contacts/${editableContact.id}`),
      );
      await modal.getByRole("button", { name: /save|salvesta/i }).click();
      const updateResponse = await updateResponsePromise;
      expect(updateResponse.ok()).toBeTruthy();
      const updated = (await updateResponse.json()) as ContactResponse;
      expect(updated.name).toBe(updatedName);
      expect(updated.email).toBe(updatedEmail);
      expect(updated).not.toHaveProperty("vat_number");
      expect(updated).not.toHaveProperty("payment_terms_days");
      expect(updated).not.toHaveProperty("credit_limit");
      expect(updated).not.toHaveProperty("default_account_id");

      row = contactRow(page, updatedName);
      await expect(row).toBeVisible({ timeout: 10000 });
      await expect(row).toContainText(updatedEmail);

      const deleteResponsePromise = page.waitForResponse(
        (response) =>
          response.request().method() === "DELETE" &&
          response.url().includes(`/contacts/${editableContact.id}`),
      );
      await row.getByRole("button", { name: /delete|kustuta/i }).click();
      const confirmDialog = page.getByRole("alertdialog");
      await confirmDialog
        .getByRole("button", { name: /^(delete|kustuta)$/i })
        .click();
      const deleteResponse = await deleteResponsePromise;
      expect(deleteResponse.ok()).toBeTruthy();
      await expect(contactRow(page, updatedName)).toHaveCount(0);
    } catch (error) {
      bodyError = error;
    }
    try {
      await deleteCreatedContacts(page, tenantId, apiOrigin, created);
    } catch (cleanupError) {
      // A cleanup failure must never mask the body failure: annotate, and rethrow only if the body passed.
      testInfo.annotations.push({
        type: "contacts-cleanup-error",
        description: String(cleanupError),
      });
      if (bodyError === undefined) throw cleanupError;
    }
    if (bodyError !== undefined) throw bodyError;
  });
});

test.describe("contacts cleanup guard", () => {
  test("missing PUBLIC_API_URL throws before any request", () => {
    expect(() => resolveConfiguredApiOrigin({})).toThrow(
      /PUBLIC_API_URL must be set/,
    );
    expect(() => resolveConfiguredApiOrigin({ PUBLIC_API_URL: "  " })).toThrow(
      /PUBLIC_API_URL must be set/,
    );
  });

  test("origin mismatch sends no DELETE and throws", async () => {
    const calls: string[] = [];
    const fakePage = {
      evaluate: async () => "token",
      request: {
        delete: async (url: string) => {
          calls.push(url);
          return { ok: () => true, status: () => 200 };
        },
      },
    } as unknown as Page;
    await expect(
      deleteCreatedContacts(fakePage, "t1", "http://127.0.0.1:18495", [
        { id: "c1", origin: "http://localhost:8080" },
      ]),
    ).rejects.toThrow(/expected http:\/\/127.0.0.1:18495; no DELETE sent/);
    expect(calls).toEqual([]);
  });

  test("failed DELETE status is reported, not swallowed", async () => {
    const fakePage = {
      evaluate: async () => "token",
      request: {
        delete: async () => ({ ok: () => false, status: () => 500 }),
      },
    } as unknown as Page;
    await expect(
      deleteCreatedContacts(fakePage, "t1", "http://127.0.0.1:18495", [
        { id: "c1", origin: "http://127.0.0.1:18495" },
      ]),
    ).rejects.toThrow(/c1=500/);
  });
});
