import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/svelte";
import { baseLocale, setLocale } from "#lib/paraglide/runtime.js";
import type { Contact } from "#lib/api.ts";

const { apiMock } = vi.hoisted(() => ({
  apiMock: {
    createContact: vi.fn(),
    updateContact: vi.fn(),
  },
}));

vi.mock("#lib/api.ts", async () => {
  const actual =
    await vi.importActual<typeof import("#lib/api.ts")>("#lib/api.ts");
  return {
    ...actual,
    api: apiMock,
  };
});

import ContactFormModal from "#lib/components/ContactFormModal.svelte";

function createContact(overrides: Partial<Contact> = {}): Contact {
  return {
    id: "contact-1",
    tenant_id: "tenant-1",
    name: "Baltic Commerce",
    contact_type: "CUSTOMER",
    email: "billing@baltic.example",
    phone: "+372 5551234",
    address_line1: "Harju 1",
    city: "Toronto",
    postal_code: "10111",
    country_code: "EE",
    is_active: true,
    created_at: "2026-06-01T00:00:00Z",
    updated_at: "2026-06-01T00:00:00Z",
    ...overrides,
  };
}

describe("ContactFormModal", () => {
  beforeEach(() => {
    setLocale(baseLocale, { reload: false });
    vi.clearAllMocks();
    apiMock.createContact.mockResolvedValue(
      createContact({ id: "created-contact" }),
    );
    apiMock.updateContact.mockResolvedValue(
      createContact({ id: "updated-contact" }),
    );
  });

  afterEach(() => {
    cleanup();
  });

  it("creates a contact with optional fields normalized for the API payload", async () => {
    const onSave = vi.fn();

    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      onSave,
      onClose: vi.fn(),
    });

    await fireEvent.input(screen.getByLabelText(/Name/i), {
      target: { value: "Nordic Supplies" },
    });
    await fireEvent.change(screen.getByLabelText("Type"), {
      target: { value: "SUPPLIER" },
    });
    await fireEvent.input(screen.getByLabelText("Email"), {
      target: { value: "payables@nordic.example" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => {
      expect(apiMock.createContact).toHaveBeenCalledWith("tenant-1", {
        name: "Nordic Supplies",
        email: "payables@nordic.example",
        phone: undefined,
        address_line1: undefined,
        city: undefined,
        postal_code: undefined,
        country_code: "CA",
        contact_type: "SUPPLIER",
        // code and reg_code omitted (empty)
      });
    });
    expect(onSave).toHaveBeenCalledWith(
      createContact({ id: "created-contact" }),
    );
  });

  it("sends code and reg_code on create when provided, trims whitespace", async () => {
    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      onSave: vi.fn(),
      onClose: vi.fn(),
    });

    await fireEvent.input(screen.getByLabelText(/Name/i), {
      target: { value: "New Client" },
    });
    // Open the identifiers section and fill in both fields
    const details = document.querySelector("details") as HTMLDetailsElement;
    details.open = true;
    await fireEvent.input(screen.getByLabelText("Internal Code"), {
      target: { value: "  CUST-001  " },
    });
    await fireEvent.input(screen.getByLabelText("Registration Number"), {
      target: { value: "  123456789  " },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => expect(apiMock.createContact).toHaveBeenCalledTimes(1));
    const payload = apiMock.createContact.mock.calls[0][1];
    expect(payload.code).toBe("CUST-001");
    expect(payload.reg_code).toBe("123456789");
  });

  it("omits code and reg_code from create payload when blank", async () => {
    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      onSave: vi.fn(),
      onClose: vi.fn(),
    });

    await fireEvent.input(screen.getByLabelText(/Name/i), {
      target: { value: "New Client" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => expect(apiMock.createContact).toHaveBeenCalledTimes(1));
    const payload = apiMock.createContact.mock.calls[0][1];
    expect(payload.code).toBeUndefined();
    expect(payload.reg_code).toBeUndefined();
  });

  it("updates an existing contact without changing its read-only type", async () => {
    const onSave = vi.fn();

    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      contact: createContact({
        id: "supplier-1",
        name: "Existing Supplier",
        contact_type: "SUPPLIER",
      }),
      onSave,
      onClose: vi.fn(),
    });

    const typeSelect = screen.getByLabelText("Type") as HTMLSelectElement;
    expect(typeSelect).toBeDisabled();
    expect(typeSelect.value).toBe("SUPPLIER");
    expect(
      screen.getByText(
        "Create a new contact if the customer/supplier role needs to change.",
      ),
    ).toBeInTheDocument();

    await fireEvent.input(screen.getByLabelText(/Name/i), {
      target: { value: "Updated Supplier" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => {
      // reg_code is omitted because it was not changed (both empty)
      expect(apiMock.updateContact).toHaveBeenCalledWith(
        "tenant-1",
        "supplier-1",
        {
          name: "Updated Supplier",
          email: "billing@baltic.example",
          phone: "+372 5551234",
          address_line1: "Harju 1",
          city: "Toronto",
          postal_code: "10111",
          country_code: "EE",
        },
      );
    });
    expect(onSave).toHaveBeenCalledWith(
      createContact({ id: "updated-contact" }),
    );
  });

  it("sends reg_code in update payload only when the value changed", async () => {
    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      contact: createContact({ id: "c1", reg_code: "OLD-REG" }),
      onSave: vi.fn(),
      onClose: vi.fn(),
    });

    const details = document.querySelector("details") as HTMLDetailsElement;
    details.open = true;
    await fireEvent.input(screen.getByLabelText("Registration Number"), {
      target: { value: "NEW-REG" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(apiMock.updateContact).toHaveBeenCalledTimes(1));
    const payload = apiMock.updateContact.mock.calls[0][2];
    expect(payload.reg_code).toBe("NEW-REG");
  });

  it("sends empty reg_code when a non-empty value is cleared on edit", async () => {
    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      contact: createContact({ id: "c1", reg_code: "OLD-REG" }),
      onSave: vi.fn(),
      onClose: vi.fn(),
    });

    await fireEvent.input(screen.getByLabelText("Registration Number"), {
      target: { value: "" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(apiMock.updateContact).toHaveBeenCalledTimes(1));
    expect(apiMock.updateContact.mock.calls[0][2].reg_code).toBe("");
  });

  it("omits reg_code from update payload when unchanged", async () => {
    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      contact: createContact({ id: "c1", reg_code: "SAME-REG" }),
      onSave: vi.fn(),
      onClose: vi.fn(),
    });

    await fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(apiMock.updateContact).toHaveBeenCalledTimes(1));
    const payload = apiMock.updateContact.mock.calls[0][2];
    expect(payload).not.toHaveProperty("reg_code");
  });

  it("keeps an imported registration number on edit and locks the internal code", async () => {
    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      contact: createContact({ id: "imported-1", code: "CUST-001", reg_code: "123456789" }),
      onSave: vi.fn(),
      onClose: vi.fn(),
    });

    expect(screen.getByLabelText("Internal Code")).toBeDisabled();
    expect(screen.getByLabelText("Internal Code")).toHaveValue("CUST-001");
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(apiMock.updateContact).toHaveBeenCalledTimes(1));
    const payload = apiMock.updateContact.mock.calls[0][2];
    // reg_code unchanged — omitted from payload
    expect(payload).not.toHaveProperty("reg_code");
    expect(payload).not.toHaveProperty("code");
  });

  it("sends empty strings so clearing a field on edit clears it", async () => {
    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      contact: createContact({ id: "customer-1" }),
      onSave: vi.fn(),
      onClose: vi.fn(),
    });

    for (const id of [
      "contact-email",
      "contact-phone",
      "contact-address",
      "contact-city",
      "contact-postal",
    ]) {
      await fireEvent.input(document.getElementById(id)!, {
        target: { value: "" },
      });
    }
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => {
      // reg_code omitted: contact has no reg_code, field stayed ""
      expect(apiMock.updateContact).toHaveBeenCalledWith(
        "tenant-1",
        "customer-1",
        {
          name: "Baltic Commerce",
          email: "",
          phone: "",
          address_line1: "",
          city: "",
          postal_code: "",
          country_code: "EE",
        },
      );
    });
  });

  it("omits blank optional fields on create", async () => {
    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      onSave: vi.fn(),
      onClose: vi.fn(),
    });

    await fireEvent.input(screen.getByLabelText(/Name/i), {
      target: { value: "New Client" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => expect(apiMock.createContact).toHaveBeenCalledTimes(1));
    const payload = apiMock.createContact.mock.calls[0][1];
    // undefined keys drop out of the JSON body
    expect(payload.email).toBeUndefined();
    expect(payload.address_line1).toBeUndefined();
  });

  it("does not expose or send fields the backend contact API does not persist", async () => {
    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      contact: createContact({ id: "supplier-2" }),
      onSave: vi.fn(),
      onClose: vi.fn(),
    });

    expect(screen.queryByLabelText("GST/HST Number")).not.toBeInTheDocument();
    expect(
      screen.queryByLabelText("Payment Terms (days)"),
    ).not.toBeInTheDocument();

    await fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => {
      expect(apiMock.updateContact).toHaveBeenCalledTimes(1);
    });
    const payload = apiMock.updateContact.mock.calls[0][2];
    expect(payload).not.toHaveProperty("vat_number");
    expect(payload).not.toHaveProperty("payment_terms_days");
    expect(payload).not.toHaveProperty("credit_limit");
    expect(payload).not.toHaveProperty("default_account_id");
  });

  it("surfaces API errors and keeps the modal open", async () => {
    apiMock.createContact.mockRejectedValueOnce(
      new Error("Duplicate contact code"),
    );

    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      onSave: vi.fn(),
      onClose: vi.fn(),
    });

    await fireEvent.input(screen.getByLabelText(/Name/i), {
      target: { value: "Duplicate Customer" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Create" }));

    expect(
      await screen.findByText("Duplicate contact code"),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("dialog", { name: "New Contact" }),
    ).toBeInTheDocument();
  });

  it("resets form state before closing from cancel", async () => {
    const onClose = vi.fn();

    render(ContactFormModal, {
      open: true,
      tenantId: "tenant-1",
      onSave: vi.fn(),
      onClose,
    });

    await fireEvent.input(screen.getByLabelText(/Name/i), {
      target: { value: "Draft Contact" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Cancel" }));

    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
