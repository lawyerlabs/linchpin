import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { setLocale, baseLocale } from "#lib/paraglide/runtime.js";

const { listContacts } = vi.hoisted(() => ({ listContacts: vi.fn() }));
vi.mock("#lib/api.ts", async () => {
  const actual = await vi.importActual<typeof import("#lib/api.ts")>("#lib/api.ts");
  return { ...actual, api: { ...actual.api, listContacts } };
});
vi.mock("$app/state", () => import("../helpers/page.svelte.ts"));

import ContactsPage from "../../routes/contacts/+page.svelte";

const NO_MATCHES = "No contacts match your search or filters.";
const NO_CONTACTS = "No contacts found";

beforeEach(() => {
  setLocale(baseLocale, { reload: false });
  listContacts.mockReset().mockResolvedValue([]);
});
afterEach(cleanup);

it("uses the no-matches title for applied filters and keeps genuine-empty copy otherwise", async () => {
  render(ContactsPage);
  await waitFor(() => expect(listContacts).toHaveBeenCalledTimes(1));
  expect(await screen.findByText(NO_CONTACTS)).toBeInTheDocument();
  expect(screen.queryByText(NO_MATCHES)).toBeNull();
  expect(screen.getByText("Create your first contact to get started")).toBeInTheDocument();
  expect(screen.getAllByRole("button", { name: "New Contact" })).toHaveLength(2);

  const search = screen.getByRole("textbox", { name: "Search contacts..." });
  await fireEvent.input(search, { target: { value: "missing" } });
  // Typing alone must not fire a request; only the explicit Search button does.
  expect(listContacts).toHaveBeenCalledTimes(1);
  await fireEvent.click(screen.getByRole("button", { name: "Search" }));
  await waitFor(() => expect(listContacts).toHaveBeenLastCalledWith("tenant-1", {
    type: undefined, search: "missing", active_only: true,
  }));
  expect(await screen.findByText(NO_MATCHES)).toBeInTheDocument();
  expect(screen.queryByText(NO_CONTACTS)).toBeNull();
  expect(screen.queryByText("Create your first contact to get started")).toBeNull();
  expect(screen.queryByText("Import your first contact list")).toBeNull();
  expect(screen.getByRole("button", { name: "Clear filters" })).toBeInTheDocument();

  await fireEvent.click(screen.getByRole("button", { name: "Clear filters" }));
  await waitFor(() => expect(listContacts).toHaveBeenLastCalledWith("tenant-1", {
    type: undefined, search: undefined, active_only: true,
  }));
  expect(await screen.findByText(NO_CONTACTS)).toBeInTheDocument();
  expect(screen.queryByText(NO_MATCHES)).toBeNull();
});

it("offers a Finance statement for each contact only when Finance is readable", async () => {
  const { readableModules } = await import("#lib/stores/moduleWrite.ts");
  listContacts.mockResolvedValue([{ id: "c1", name: "Acme", contact_type: "BOTH", is_active: true }]);
  render(ContactsPage);
  expect(await screen.findByText("Acme")).toBeInTheDocument();
  expect(screen.queryByRole("link", { name: "Statement" })).toBeNull();
  readableModules.set(new Set(["finance"]));
  const link = await screen.findByRole("link", { name: "Statement" });
  expect(link).toHaveAttribute("href", "/finance/reports?tenant=tenant-1&report=contact-statement&contact=c1");
  readableModules.set(new Set());
});
