<script lang="ts">
  /**
   * Modal dialog for creating and editing contacts (customers/suppliers).
   * Provides a form with all contact fields including name, type,
   * contact info, and address.
   *
   * @example
   * ```svelte
   * <ContactFormModal
   *   open={showModal}
   *   tenantId={selectedTenant}
   *   onSave={(contact) => contacts = [...contacts, contact]}
   *   onClose={() => showModal = false}
   * />
   * ```
   */
  import { api, type Contact, type ContactType } from "#lib/api.ts";
  import * as Alert from "#lib/components/ui/alert/index.ts";
  import { Button } from "#lib/components/ui/button/index.ts";
  import * as Dialog from "#lib/components/ui/dialog/index.ts";
  import * as Field from "#lib/components/ui/field/index.ts";
  import { Input } from "#lib/components/ui/input/index.ts";
  import * as NativeSelect from "#lib/components/ui/native-select/index.ts";
  import * as m from "#lib/paraglide/messages.js";

  /**
   * Props for ContactFormModal component
   */
  interface Props {
    /** Whether the modal is visible */
    open: boolean;
    /** ID of the tenant to create or update the contact for */
    tenantId: string;
    /** Existing contact to edit. Omit for create mode. */
    contact?: Contact | null;
    /** Callback when contact is successfully created or updated */
    onSave: (contact: Contact) => void;
    /** Callback when modal is closed (cancel or backdrop click) */
    onClose: () => void;
  }

  let { open, tenantId, contact = null, onSave, onClose }: Props = $props();

  let error = $state("");
  let isSubmitting = $state(false);

  // Form fields
  let newName = $state("");
  let newType = $state<ContactType>("CUSTOMER");
  let newEmail = $state("");
  let newPhone = $state("");
  let newAddress = $state("");
  let newCity = $state("");
  let newPostalCode = $state("");
  let newCountry = $state("CA");
  let newCode = $state("");
  let newRegCode = $state("");
  let activeFormKey = $state("");

  let isEditMode = $derived(Boolean(contact));
  let identifiersOpen = $derived(isEditMode && Boolean(contact?.code || contact?.reg_code));

  $effect(() => {
    if (!open) {
      activeFormKey = "";
      return;
    }

    const formKey = contact?.id ?? "new";
    if (activeFormKey === formKey) return;

    if (contact) {
      populateForm(contact);
    } else {
      resetForm();
    }
    activeFormKey = formKey;
  });

  function resetForm() {
    newName = "";
    newType = "CUSTOMER";
    newEmail = "";
    newPhone = "";
    newAddress = "";
    newCity = "";
    newPostalCode = "";
    newCountry = "CA";
    newCode = "";
    newRegCode = "";
    error = "";
  }

  function populateForm(contact: Contact) {
    newName = contact.name;
    newType = contact.contact_type;
    newEmail = contact.email || "";
    newPhone = contact.phone || "";
    newAddress = contact.address_line1 || "";
    newCity = contact.city || "";
    newPostalCode = contact.postal_code || "";
    newCountry = contact.country_code || "CA";
    newCode = contact.code || "";
    newRegCode = contact.reg_code || "";
    error = "";
  }

  async function handleSubmit(e: Event) {
    e.preventDefault();
    if (!tenantId || isSubmitting) return;

    isSubmitting = true;
    error = "";

    try {
      let savedContact;
      if (contact) {
        // On update: send "" to clear a field; omit reg_code when unchanged.
        const payload: Parameters<typeof api.updateContact>[2] = {
          name: newName,
          email: newEmail,
          phone: newPhone,
          address_line1: newAddress,
          city: newCity,
          postal_code: newPostalCode,
          country_code: newCountry,
        };
        const trimmedRegCode = newRegCode.trim();
        if (trimmedRegCode !== (contact.reg_code || "")) payload.reg_code = trimmedRegCode;
        savedContact = await api.updateContact(tenantId, contact.id, payload);
      } else {
        savedContact = await api.createContact(tenantId, {
          name: newName,
          contact_type: newType,
          email: newEmail || undefined,
          phone: newPhone || undefined,
          address_line1: newAddress || undefined,
          city: newCity || undefined,
          postal_code: newPostalCode || undefined,
          country_code: newCountry,
          code: newCode.trim() || undefined,
          reg_code: newRegCode.trim() || undefined,
        });
      }
      resetForm();
      activeFormKey = "";
      onSave(savedContact);
    } catch (err) {
      const fallbackMessage = isEditMode
        ? "Failed to update contact"
        : "Failed to create contact";
      error = err instanceof Error ? err.message : fallbackMessage;
    } finally {
      isSubmitting = false;
    }
  }

  function handleClose() {
    resetForm();
    activeFormKey = "";
    onClose();
  }
</script>

<Dialog.Root
  {open}
  onOpenChange={(value) => {
    if (!value) handleClose();
  }}
>
  <Dialog.Content class="max-h-[90vh] overflow-y-auto sm:max-w-xl">
    <Dialog.Header>
      <Dialog.Title id="create-contact-title">
        {isEditMode ? m.contacts_editContact() : m.contacts_newContact()}
      </Dialog.Title>
    </Dialog.Header>

    {#if error}
      <Alert.Root variant="destructive">
        <Alert.Description>{error}</Alert.Description>
      </Alert.Root>
    {/if}

    <form onsubmit={handleSubmit} class="flex flex-col gap-6">
      <Field.Group>
        <div class="grid gap-4 sm:grid-cols-2">
          <Field.Field>
            <Field.Label for="contact-name">{m.common_name()} *</Field.Label>
            <Input
              id="contact-name"
              bind:value={newName}
              required
              placeholder={m.contacts_companyOrPerson()}
            />
          </Field.Field>
          <Field.Field>
            <Field.Label for="contact-type">{m.contacts_type()}</Field.Label>
            <NativeSelect.Root
              id="contact-type"
              class="w-full"
              bind:value={newType}
              disabled={isEditMode}
            >
              <NativeSelect.Option value="CUSTOMER">{m.contacts_customer()}</NativeSelect.Option>
              <NativeSelect.Option value="SUPPLIER">{m.contacts_supplier()}</NativeSelect.Option>
              <NativeSelect.Option value="BOTH">{m.contacts_both()}</NativeSelect.Option>
            </NativeSelect.Root>
            {#if isEditMode}
              <Field.Description>{m.contacts_typeReadOnlyHint()}</Field.Description>
            {/if}
          </Field.Field>
        </div>

        <div class="grid gap-4 sm:grid-cols-2">
          <Field.Field>
            <Field.Label for="contact-email">{m.common_email()}</Field.Label>
            <Input
              type="email"
              id="contact-email"
              bind:value={newEmail}
              placeholder="email@example.com"
            />
          </Field.Field>
          <Field.Field>
            <Field.Label for="contact-phone">{m.common_phone()}</Field.Label>
            <Input
              type="tel"
              id="contact-phone"
              bind:value={newPhone}
              placeholder="+1 416-555-0123"
            />
          </Field.Field>
        </div>

        <Field.Field>
          <Field.Label for="contact-address">{m.common_address()}</Field.Label>
          <Input
            id="contact-address"
            bind:value={newAddress}
            placeholder={m.contacts_streetAddress()}
          />
        </Field.Field>

        <div class="grid gap-4 sm:grid-cols-3">
          <Field.Field>
            <Field.Label for="contact-city">{m.contacts_city()}</Field.Label>
            <Input id="contact-city" bind:value={newCity} placeholder="Toronto" />
          </Field.Field>
          <Field.Field>
            <Field.Label for="contact-postal">{m.contacts_postalCode()}</Field.Label>
            <Input id="contact-postal" bind:value={newPostalCode} placeholder="M5V 2T6" />
          </Field.Field>
          <Field.Field>
            <Field.Label for="contact-country">{m.contacts_country()}</Field.Label>
            <NativeSelect.Root id="contact-country" class="w-full" bind:value={newCountry}>
              <NativeSelect.Option value="CA">Canada</NativeSelect.Option>
              <NativeSelect.Option value="US">United States</NativeSelect.Option>
              <NativeSelect.Option value="GB">United Kingdom</NativeSelect.Option>
              <NativeSelect.Option value="FR">France</NativeSelect.Option>
              <NativeSelect.Option value="DE">Germany</NativeSelect.Option>
              <NativeSelect.Option value="IN">India</NativeSelect.Option>
              <NativeSelect.Option value="CN">China</NativeSelect.Option>
            </NativeSelect.Root>
          </Field.Field>
        </div>

        <details class="group" open={identifiersOpen}>
          <summary class="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 cursor-pointer select-none rounded-md text-sm font-medium outline-none focus-visible:ring-3">
            {m.contacts_identifiers()}
          </summary>
          <div class="mt-3 grid gap-4 sm:grid-cols-2">
            <Field.Field>
              <Field.Label for="contact-code">{m.contacts_code()}</Field.Label>
              <Input
                id="contact-code"
                bind:value={newCode}
                disabled={isEditMode}
                maxlength={20}
                placeholder={m.contacts_codePlaceholder()}
                aria-describedby={isEditMode ? "contact-code-hint" : undefined}
              />
              {#if isEditMode}
                <Field.Description id="contact-code-hint">{m.contacts_codeReadOnlyHint()}</Field.Description>
              {/if}
            </Field.Field>
            <Field.Field>
              <Field.Label for="contact-reg-code">{m.contacts_regCode()}</Field.Label>
              <Input
                id="contact-reg-code"
                bind:value={newRegCode}
                maxlength={50}
                placeholder={m.contacts_regCodePlaceholder()}
              />
            </Field.Field>
          </div>
        </details>
      </Field.Group>

      <Dialog.Footer>
        <Button type="button" variant="outline" onclick={handleClose} disabled={isSubmitting}>
          {m.common_cancel()}
        </Button>
        <Button type="submit" disabled={isSubmitting}>
          {isSubmitting
            ? m.common_loading()
            : isEditMode
              ? m.common_save()
              : m.common_create()}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>
