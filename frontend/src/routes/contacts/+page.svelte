<script lang="ts">
	import { confirmAction } from '#lib/stores/confirm.svelte.ts';
  import ReadOnlyList from "#lib/components/grid/ReadOnlyList.svelte";
  import { canWrite } from "#lib/stores/role.ts";
  import { readableModules } from "#lib/stores/moduleWrite.ts";
  import { parseApiError } from "#lib/utils/tenant.ts";
  import { saveBlob } from "#lib/utils/saveBlob.ts";
  import { browser } from "$app/env";
  import { untrack } from "svelte";
  import { page } from "$app/state";
  import {
    api,
    type Contact,
    type ContactType,
    type ImportContactsResult,
  } from "#lib/api.ts";
  import ContactFormModal from "#lib/components/ContactFormModal.svelte";
  import WorkflowHero, {
    type WorkflowHeroAction,
    type WorkflowHeroAside,
    type WorkflowHeroStat,
  } from "#lib/components/WorkflowHero.svelte";
  import * as m from "#lib/paraglide/messages.js";
  import * as Alert from "#lib/components/ui/alert/index.ts";
  import { Button } from "#lib/components/ui/button/index.ts";
  import * as Card from "#lib/components/ui/card/index.ts";
  import * as Dialog from "#lib/components/ui/dialog/index.ts";
  import * as Empty from "#lib/components/ui/empty/index.ts";
  import * as Field from "#lib/components/ui/field/index.ts";
  import { Input } from "#lib/components/ui/input/index.ts";
  import * as NativeSelect from "#lib/components/ui/native-select/index.ts";
  import * as Table from "#lib/components/ui/table/index.ts";
  import StatusBadge, {
    type StatusConfig,
  } from "#lib/components/StatusBadge.svelte";
  import SkeletonRows from "#lib/components/SkeletonRows.svelte";

  let tenantId = $derived(page.url.searchParams.get("tenant") || "");
  let contacts = $state<Contact[]>([]);
  let isLoading = $state(true);
  let error = $state("");
  let showContactModal = $state(false);
  let showImportContacts = $state(false);
  let selectedContactForEdit = $state<Contact | null>(null);
  let deletingContactId = $state("");
  let filterType = $state<ContactType | "">("");
  let searchQuery = $state("");
  let appliedFilterType = $state<ContactType | "">("");
  let appliedSearchQuery = $state("");
  let importError = $state("");
  let importFileName = $state("");
  let importCSVContent = $state("");
  let isImporting = $state(false);
  let importResult = $state<ImportContactsResult | null>(null);

  let totalCustomers = $derived(
    contacts.filter(
      (contact) =>
        contact.contact_type === "CUSTOMER" || contact.contact_type === "BOTH",
    ).length,
  );
  let totalSuppliers = $derived(
    contacts.filter(
      (contact) =>
        contact.contact_type === "SUPPLIER" || contact.contact_type === "BOTH",
    ).length,
  );
  let heroStats = $derived.by<WorkflowHeroStat[]>(() => [
    {
      label: m.common_total(),
      value: String(contacts.length),
      detail: m.contacts_totalContactsHint(),
    },
    {
      label: m.contacts_customers(),
      value: String(totalCustomers),
      tone: totalCustomers > 0 ? "success" : "default",
    },
    {
      label: m.contacts_suppliers(),
      value: String(totalSuppliers),
      tone: totalSuppliers > 0 ? "success" : "default",
    },
  ]);

  let heroActions = $derived.by<WorkflowHeroAction[]>(() => [
    {
      label: m.contacts_importContacts(),
      variant: "secondary",
      onclick: openImportModal,
      disabled: !tenantId,
    },
    {
      label: m.contacts_newContact(),
      onclick: openCreateContact,
      disabled: !tenantId,
    },
  ]);

  let heroAside = $derived.by<WorkflowHeroAside | null>(() => {
    if (contacts.length === 0 && !hasAppliedFilters) {
      return {
        kicker: m.dashboard_setupCenter(),
        title: m.contacts_firstImportTitle(),
        body: m.contacts_firstImportDesc(),
        linkLabel: m.contacts_importContacts(),
        href: tenantId ? `/contacts?tenant=${tenantId}` : "/contacts",
        items: [
          m.contacts_firstImportItemOne(),
          m.contacts_firstImportItemTwo(),
        ],
      };
    }

    return null;
  });

  let hasAppliedFilters = $derived(
    appliedFilterType !== "" || appliedSearchQuery !== "",
  );

  $effect(() => {
    if (tenantId) {
      untrack(() => loadContacts(tenantId));
    }
  });

  async function loadContacts(
    tenantId: string,
    type: ContactType | "" = filterType,
    search: string = searchQuery,
  ) {
    isLoading = true;
    error = "";

    try {
      contacts = await api.listContacts(tenantId, {
        type: type || undefined,
        search: search || undefined,
        active_only: true,
      });
      appliedFilterType = type;
      appliedSearchQuery = search;
    } catch (err) {
      error = parseApiError(err);
    } finally {
      isLoading = false;
    }
  }

  function openImportModal() {
    showImportContacts = true;
    importError = "";
    importFileName = "";
    importCSVContent = "";
    importResult = null;
  }

  function closeImportModal() {
    showImportContacts = false;
    importError = "";
    importFileName = "";
    importCSVContent = "";
    importResult = null;
  }

  async function handleImportFileChange(event: Event) {
    const input = event.currentTarget as HTMLInputElement | null;
    const file = input?.files?.[0];

    importResult = null;

    if (!file) {
      importFileName = "";
      importCSVContent = "";
      return;
    }

    importFileName = file.name;
    importCSVContent = await file.text();
    importError = "";
  }

  async function submitImport(event: Event) {
    event.preventDefault();

    const tenantId = page.url.searchParams.get("tenant");
    if (!tenantId) return;

    if (!importCSVContent.trim()) {
      importError = m.contacts_importFileRequired();
      return;
    }

    isImporting = true;
    importError = "";

    try {
      importResult = await api.importContacts(tenantId, {
        file_name: importFileName || undefined,
        csv_content: importCSVContent,
      });

      if (importResult.contacts_created > 0) {
        await loadContacts(tenantId);
      }
    } catch (err) {
      importError =
        parseApiError(err);
    } finally {
      isImporting = false;
    }
  }

  function downloadImportTemplate() {
    if (!browser) return;

    const template = [
      "name,contact_type,code,reg_code,email,phone,address_line1,city,postal_code,country_code,notes",
      "Example Customer,CUSTOMER,CUST-001,123456789,customer@example.com,+14165551234,100 King Street West,Toronto,M5X 1A9,CA,Imported from CSV",
    ].join("\n");

    saveBlob(
      new Blob([template], { type: "text/csv;charset=utf-8" }),
      "contacts-import-template.csv",
    );
  }

  async function handleSearch() {
    const tenantId = page.url.searchParams.get("tenant");
    if (tenantId) {
      loadContacts(tenantId);
    }
  }

  function clearFilters() {
    filterType = "";
    searchQuery = "";
    const tenantId = page.url.searchParams.get("tenant");
    if (tenantId) {
      loadContacts(tenantId, "", "");
    }
  }

  function openCreateContact() {
    selectedContactForEdit = null;
    showContactModal = true;
    error = "";
  }

  function openEditContact(contact: Contact) {
    selectedContactForEdit = contact;
    showContactModal = true;
    error = "";
  }

  function closeContactModal() {
    showContactModal = false;
    selectedContactForEdit = null;
  }

  function handleContactSaved(contact: Contact) {
    const exists = contacts.some((existing) => existing.id === contact.id);
    contacts = (
      exists
        ? contacts.map((existing) =>
            existing.id === contact.id ? contact : existing,
          )
        : [...contacts, contact]
    ).sort((a, b) => a.name.localeCompare(b.name));
    closeContactModal();
  }

  async function deleteContact(contact: Contact) {
    const tenantId = page.url.searchParams.get("tenant");
    if (!tenantId || deletingContactId) return;
    if (!(await confirmAction({ title: m.common_delete(), body: m.contacts_confirmDelete({ name: contact.name }), confirmLabel: m.common_delete(), destructive: true })))
      return;

    deletingContactId = contact.id;
    error = "";
    try {
      await api.deleteContact(tenantId, contact.id);
      contacts = contacts.filter((existing) => existing.id !== contact.id);
    } catch (err) {
      error = parseApiError(err);
    } finally {
      deletingContactId = "";
    }
  }

  const typeConfig: Record<ContactType, StatusConfig> = {
    CUSTOMER: { variant: "outline", label: m.contacts_customer() },
    SUPPLIER: { variant: "outline", label: m.contacts_supplier() },
    BOTH: { variant: "outline", label: m.contacts_both() },
  };
</script>

<svelte:head>
  <title>{m.contacts_title()} - Linchpin</title>
</svelte:head>

<div class="container">
  <WorkflowHero
    eyebrow={m.dashboard_setupTaskContactsTitle()}
    title={m.contacts_title()}
    description={m.contacts_heroDesc()}
    actions={heroActions}
    stats={heroStats}
    aside={heroAside}
  />

  <!-- `filters`, `search-input` and `empty-state` are E2E hooks, not styles. -->
  <Card.Root class="filters my-6 gap-3 p-4 max-md:p-3">
    <div class="flex flex-wrap items-center gap-3 max-md:flex-col max-md:items-stretch">
      <NativeSelect.Root
        class="min-w-32 max-md:w-full"
        aria-label={m.contacts_type()}
        bind:value={filterType}
        onchange={handleSearch}
      >
        <NativeSelect.Option value="">{m.contacts_allTypes()}</NativeSelect.Option>
        <NativeSelect.Option value="CUSTOMER">{m.contacts_customers()}</NativeSelect.Option>
        <NativeSelect.Option value="SUPPLIER">{m.contacts_suppliers()}</NativeSelect.Option>
        <NativeSelect.Option value="BOTH">{m.contacts_both()}</NativeSelect.Option>
      </NativeSelect.Root>
      <Input
        class="search-input min-w-40 flex-1"
        type="text"
        aria-label={m.contacts_searchContacts()}
        placeholder={m.contacts_searchContacts()}
        bind:value={searchQuery}
        onkeyup={(e) => e.key === "Enter" && handleSearch()}
      />
      <Button variant="outline" onclick={handleSearch}>{m.common_search()}</Button>
    </div>
    <p class="text-muted-foreground text-sm">
      {m.contacts_filterHint({ count: String(contacts.length) })}
    </p>
  </Card.Root>

  {#if error}
    <Alert.Root variant="destructive" class="mb-6">
      <Alert.Description>{error}</Alert.Description>
    </Alert.Root>
  {/if}

  {#if isLoading}
    <Card.Root class="p-4">
      <SkeletonRows rows={5} columns={4} />
    </Card.Root>
  {:else if contacts.length === 0 && hasAppliedFilters}
    <Card.Root class="empty-state">
      <Empty.Root>
        <Empty.Header>
          <Empty.Title>{m.contacts_noMatches()}</Empty.Title>
        </Empty.Header>
        <Empty.Content>
          <Button variant="outline" onclick={clearFilters}>{m.workflows_clearFilters()}</Button>
        </Empty.Content>
      </Empty.Root>
    </Card.Root>
  {:else if contacts.length === 0}
    <Card.Root class="empty-state">
      <Empty.Root>
        <Empty.Header>
          <Empty.Title>{m.contacts_noContacts()}</Empty.Title>
          <Empty.Description>{m.contacts_createFirst()}</Empty.Description>
        </Empty.Header>
        {#if $canWrite("contacts")}
          <Empty.Content class="flex-row flex-wrap justify-center max-sm:flex-col">
            <Button variant="outline" onclick={openImportModal}>
              {m.contacts_importContacts()}
            </Button>
            <Button onclick={openCreateContact}>{m.contacts_newContact()}</Button>
          </Empty.Content>
        {/if}
      </Empty.Root>
    </Card.Root>
  {:else}
    <Card.Root class="p-0">
      <ReadOnlyList
        label={m.contacts_title()}
        items={contacts}
        columns={[
          { id: 'name', header: m.common_name(), width: 190, filter: true },
          { id: 'contact_type', header: m.contacts_type(), width: 125, filter: true },
          { id: 'email', header: m.common_email(), width: 210, filter: true, hideBelow: 'sm' as const },
          { id: 'phone', header: m.common_phone(), width: 150, filter: true, hideBelow: 'sm' as const },
          { id: 'actions', header: m.common_actions(), width: 270 },
        ]}
      >
        {#snippet cell(contact: Contact, column: string)}
          {#if column === 'contact_type'}
            <StatusBadge status={contact.contact_type} config={typeConfig} />
          {:else if column === 'actions'}
            <div class="flex flex-wrap justify-end gap-1.5">
              {#if contact.contact_type !== 'SUPPLIER'}
                <Button size="sm" variant="outline" href={`/contacts/${contact.id}/matters?tenant=${tenantId}`}>
                  {m.matters_open()}
                </Button>
              {/if}
              {#if $readableModules.has('finance')}
                <Button size="sm" variant="outline" href={`/finance/reports?tenant=${tenantId}&report=contact-statement&contact=${contact.id}`}>
                  {m.contacts_statement()}
                </Button>
              {/if}
              {#if $canWrite('contacts')}
                <Button type="button" size="sm" variant="outline" onclick={() => openEditContact(contact)}>
                  {m.common_edit()}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="destructive"
                  disabled={deletingContactId === contact.id}
                  onclick={() => deleteContact(contact)}
                >
                  {deletingContactId === contact.id ? m.contacts_deleting() : m.common_delete()}
                </Button>
              {/if}
            </div>
          {:else}
            <span class:opacity-60={!contact.is_active}>{contact[column as keyof Contact] || '-'}</span>
          {/if}
        {/snippet}
      </ReadOnlyList>
    </Card.Root>
  {/if}
</div>

{#key selectedContactForEdit?.id ?? "new-contact"}
  <ContactFormModal
    open={showContactModal}
    {tenantId}
    contact={selectedContactForEdit}
    onSave={handleContactSaved}
    onClose={closeContactModal}
  />
{/key}

<Dialog.Root
  open={showImportContacts}
  onOpenChange={(value) => {
    if (!value) closeImportModal();
  }}
>
  <Dialog.Content class="max-h-[90vh] overflow-y-auto sm:max-w-3xl">
    <Dialog.Header>
      <Dialog.Title id="import-contacts-title">{m.contacts_importContacts()}</Dialog.Title>
      <Dialog.Description>{m.contacts_importDescription()}</Dialog.Description>
    </Dialog.Header>

    {#if importError}
      <Alert.Root variant="destructive">
        <Alert.Description>{importError}</Alert.Description>
      </Alert.Root>
    {/if}

    <form onsubmit={submitImport} class="flex flex-col gap-4">
      <Field.Field>
        <Field.Label for="contact-import-file">{m.contacts_importChooseFile()}</Field.Label>
        <Input
          id="contact-import-file"
          type="file"
          accept=".csv,text/csv"
          onchange={handleImportFileChange}
        />
        <Field.Description>{m.contacts_importTemplateHint()}</Field.Description>
        {#if importFileName}
          <p class="text-muted-foreground text-sm">
            {m.contacts_importSelectedFile()}:
            <span class="text-foreground font-medium">{importFileName}</span>
          </p>
        {/if}
      </Field.Field>

      <div>
        <Button type="button" variant="outline" onclick={downloadImportTemplate}>
          {m.contacts_importTemplate()}
        </Button>
      </div>

      <Dialog.Footer>
        <Button type="button" variant="outline" onclick={closeImportModal}>
          {m.common_cancel()}
        </Button>
        <Button type="submit" disabled={isImporting}>
          {isImporting ? m.contacts_importing() : m.contacts_importContacts()}
        </Button>
      </Dialog.Footer>
    </form>

    {#if importResult}
      <div class="flex flex-col gap-4 border-t pt-6">
        <h3 class="font-semibold">{m.contacts_importSummary()}</h3>
        <div class="grid gap-3 sm:grid-cols-3">
          {#each [[m.contacts_importRowsProcessed(), importResult.rows_processed], [m.contacts_importContactsCreated(), importResult.contacts_created], [m.contacts_importRowsSkipped(), importResult.rows_skipped]] as [label, value] (label)}
            <div class="bg-muted/40 rounded-lg border p-4">
              <span class="text-muted-foreground text-sm">{label}</span>
              <strong class="mt-1 block text-2xl tabular-nums">{value}</strong>
            </div>
          {/each}
        </div>

        {#if importResult.errors?.length}
          <h3 class="font-semibold">{m.contacts_importErrors()}</h3>
          <Table.Root class="table-mobile-cards">
            <Table.Header>
              <Table.Row>
                <Table.Head>{m.contacts_importRow()}</Table.Head>
                <Table.Head>{m.common_name()}</Table.Head>
                <Table.Head>{m.contacts_importMessage()}</Table.Head>
              </Table.Row>
            </Table.Header>
            <Table.Body>
              {#each importResult.errors as rowError (`${rowError.row}:${rowError.message}`)}
                <Table.Row>
                  <Table.Cell data-label={m.contacts_importRow()}>{rowError.row}</Table.Cell>
                  <Table.Cell data-label={m.common_name()}>{rowError.name || "-"}</Table.Cell>
                  <Table.Cell data-label={m.contacts_importMessage()} class="whitespace-normal">
                    {rowError.message}
                  </Table.Cell>
                </Table.Row>
              {/each}
            </Table.Body>
          </Table.Root>
        {:else}
          <Alert.Root>
            <Alert.Description>
              {m.contacts_importContactsCreated()}: {importResult.contacts_created}
            </Alert.Description>
          </Alert.Root>
        {/if}
      </div>
    {/if}
  </Dialog.Content>
</Dialog.Root>
