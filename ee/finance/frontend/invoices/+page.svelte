<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
	import Decimal from 'decimal.js';
	import { canWriteFinance, parseAmount } from '../access.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import * as Tabs from '#lib/components/ui/tabs/index.ts';
	import {
		financeApi,
		type Invoice,
		type InvoiceStatus,
		type CreateInvoiceInput,
		type InvoiceLineInput,
		type TaxCode
	} from '../api.ts';
	import { api } from '#lib/api.ts';
	import type { Contact } from '#lib/api.ts';

	// --- Types ---
	type TabKey = 'SALES' | 'PURCHASE' | 'CREDIT_NOTE' | 'PURCHASE_CREDIT_NOTE';

	const tabs: { key: TabKey; label: string }[] = [
		{ key: 'SALES', label: 'Invoices' },
		{ key: 'PURCHASE', label: 'Bills' },
		{ key: 'CREDIT_NOTE', label: 'Credit notes' },
		{ key: 'PURCHASE_CREDIT_NOTE', label: 'Supplier credits' }
	];

	const statusOptions: { value: InvoiceStatus | ''; label: string }[] = [
		{ value: '', label: 'All statuses' },
		{ value: 'DRAFT', label: 'Draft' },
		{ value: 'SENT', label: 'Sent' },
		{ value: 'PARTIALLY_PAID', label: 'Partially paid' },
		{ value: 'PAID', label: 'Paid' },
		{ value: 'OVERDUE', label: 'Overdue' },
		{ value: 'VOIDED', label: 'Voided' }
	];

	// --- State ---
	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let activeTab = $state<TabKey>('SALES');
	let statusFilter = $state<InvoiceStatus | ''>('');
	let searchQuery = $state('');

	let invoices = $state<Invoice[]>([]);
	let contacts = $state<Contact[]>([]);
	let taxCodes = $state<TaxCode[]>([]);
	let error = $state('');
	let isLoading = $state(true);
	let showCreateForm = $state(false);
	let canEdit = $derived(canWriteFinance($tenantRole, $writableModules));
	let activeLabel = $derived(tabs.find((t) => t.key === activeTab)?.label ?? 'Documents');
	const newLabels: Record<TabKey, string> = {
		SALES: 'New invoice',
		PURCHASE: 'New bill',
		CREDIT_NOTE: 'New credit note',
		PURCHASE_CREDIT_NOTE: 'New supplier credit'
	};
	let newLabel = $derived(newLabels[activeTab]);

	// --- Create form ---
	interface LineFormState {
		description: string;
		quantity: string;
		unit: string;
		unit_price: string;
		discount_percent: string;
		tax_code_id: string;
	}

	function emptyLine(): LineFormState {
		return { description: '', quantity: '1', unit: '', unit_price: '', discount_percent: '', tax_code_id: '' };
	}

	let createContactId = $state('');
	let createMatterId = $state('');
	let createIssueDate = $state(new Date().toISOString().slice(0, 10));
	let createDueDate = $state('');
	let createReference = $state('');
	let createNotes = $state('');
	let createLines = $state<LineFormState[]>([emptyLine()]);
	let createError = $state('');
	let createLoading = $state(false);

	// --- Load ---
	// Each load gets a sequence number; a response for an older request, tab or tenant is dropped.
	let loadSeq = 0;
	async function load() {
		const seq = ++loadSeq;
		const tenant = tenantId;
		if (!tenant) return;
		isLoading = true;
		try {
			const next = await financeApi.listInvoices(tenant, {
				type: activeTab,
				...(statusFilter ? { status: statusFilter } : {}),
				...(searchQuery.trim() ? { search: searchQuery.trim() } : {})
			});
			if (seq !== loadSeq) return;
			invoices = next;
			error = '';
		} catch (err) {
			if (seq === loadSeq) error = parseApiError(err);
		} finally {
			if (seq === loadSeq) isLoading = false;
		}
	}

	// Contacts and tax codes feed names and the line selector; the list still renders if they fail.
	let refSeq = 0;
	async function loadReference() {
		const seq = ++refSeq;
		const tenant = tenantId;
		if (!tenant) return;
		try {
			const [nextContacts, nextTaxCodes] = await Promise.all([
				api.listContacts(tenant),
				financeApi.listTaxCodes(tenant, false)
			]);
			if (seq !== refSeq) return;
			contacts = nextContacts;
			taxCodes = nextTaxCodes;
		} catch (err) {
			if (seq === refSeq) error = parseApiError(err);
		}
	}

	$effect(() => {
		tenantId;
		untrack(() => {
			contacts = [];
			taxCodes = [];
			showCreateForm = false;
			resetCreate();
			loadReference();
		});
	});

	$effect(() => {
		tenantId;
		activeTab;
		statusFilter;
		searchQuery;
		untrack(() => {
			invoices = [];
			load();
		});
	});

	// --- Helpers ---
	function contactName(id: string) {
		return contacts.find((c) => c.id === id)?.name ?? id;
	}

	function formatDate(s: string) {
		return s ? s.slice(0, 10) : '';
	}

	function viewUrl(inv: Invoice) {
		return `/finance/invoices/${encodeURIComponent(inv.id)}?tenant=${encodeURIComponent(tenantId)}`;
	}

	function resetCreate() {
		createContactId = '';
		createMatterId = '';
		createIssueDate = new Date().toISOString().slice(0, 10);
		createDueDate = '';
		createReference = '';
		createNotes = '';
		createLines = [emptyLine()];
		createError = '';
	}

	function addLine() {
		createLines = [...createLines, emptyLine()];
	}

	function removeLine(i: number) {
		createLines = createLines.filter((_, idx) => idx !== i);
	}

	async function submitCreate(event: SubmitEvent) {
		event.preventDefault();
		if (!canEdit) return;
		createLoading = true;
		createError = '';
		try {
			const lines: InvoiceLineInput[] = createLines.map((l) => ({
				description: l.description,
				quantity: l.quantity,
				unit: l.unit || undefined,
				unit_price: l.unit_price,
				discount_percent: l.discount_percent || undefined,
				tax_code_id: l.tax_code_id || undefined
			}));
			const input: CreateInvoiceInput = {
				invoice_type: activeTab,
				contact_id: createContactId,
				matter_id: createMatterId || undefined,
				issue_date: createIssueDate || undefined,
				due_date: createDueDate || undefined,
				reference: createReference || undefined,
				notes: createNotes || undefined,
				lines
			};
			await financeApi.createInvoice(tenantId, input);
			showCreateForm = false;
			resetCreate();
			await load();
		} catch (err) {
			createError = parseApiError(err);
		} finally {
			createLoading = false;
		}
	}

	// Rough preview only (Decimal, no rounding rules); the server computes the authoritative totals on save.
	function linePreviewTotal(l: LineFormState): string {
		const qty = parseAmount(l.quantity);
		const price = parseAmount(l.unit_price);
		const disc = parseAmount(l.discount_percent);
		if (!qty || !price || !disc) return '—';
		const rate = taxCodes.find((tc) => tc.id === l.tax_code_id)?.rate ?? new Decimal(0);
		const sub = qty.mul(price).mul(new Decimal(100).minus(disc)).div(100);
		return sub.mul(new Decimal(100).plus(rate)).div(100).toFixed(2);
	}
</script>

<section class="mx-auto max-w-6xl px-4 py-6">
	<div class="mb-6 flex items-center justify-between">
		<h1 class="text-2xl font-semibold">Invoices</h1>
		{#if canEdit && !showCreateForm}
			<Button onclick={() => { showCreateForm = true; resetCreate(); }}>New</Button>
		{/if}
	</div>

	{#if error}
		<Alert.Root variant="destructive" class="mb-6">
			<Alert.Description>{error}</Alert.Description>
		</Alert.Root>
	{/if}

	{#if showCreateForm}
		<form
			class="mb-8 rounded-lg border p-6"
			onsubmit={submitCreate}
			aria-labelledby="inv-create-title"
		>
			<div class="mb-4 flex items-center justify-between">
				<h2 id="inv-create-title" class="text-lg font-medium">
					{newLabel}
				</h2>
				<Button type="button" variant="outline" onclick={() => { showCreateForm = false; resetCreate(); }}>
					Cancel
				</Button>
			</div>

			{#if createError}
				<Alert.Root variant="destructive" class="mb-4">
					<Alert.Description>{createError}</Alert.Description>
				</Alert.Root>
			{/if}

			<div class="mb-4 grid gap-4 sm:grid-cols-2">
				<Field.Field>
					<Field.Label for="inv-contact">Contact</Field.Label>
					<NativeSelect.Root id="inv-contact" bind:value={createContactId} required>
						<NativeSelect.Option value="">Select contact…</NativeSelect.Option>
						{#each contacts as c (c.id)}
							<NativeSelect.Option value={c.id}>{c.name}</NativeSelect.Option>
						{/each}
					</NativeSelect.Root>
				</Field.Field>
				<Field.Field>
					<Field.Label for="inv-matter">Matter (optional)</Field.Label>
					<Input id="inv-matter" bind:value={createMatterId} placeholder="Matter ID" />
				</Field.Field>
				<Field.Field>
					<Field.Label for="inv-issue-date">Issue date</Field.Label>
					<Input id="inv-issue-date" type="date" bind:value={createIssueDate} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="inv-due-date">Due date (optional)</Field.Label>
					<Input id="inv-due-date" type="date" bind:value={createDueDate} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="inv-reference">Reference (optional)</Field.Label>
					<Input id="inv-reference" bind:value={createReference} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="inv-notes">Notes (optional)</Field.Label>
					<Input id="inv-notes" bind:value={createNotes} />
				</Field.Field>
			</div>

			<h3 class="mb-2 font-medium">Lines</h3>
			<div class="mb-4 space-y-3">
				{#each createLines as line, i (i)}
					<div class="grid gap-2 rounded border p-3 sm:grid-cols-6">
						<Field.Field class="sm:col-span-2">
							<Field.Label for={`inv-line-desc-${i}`}>Description</Field.Label>
							<Input id={`inv-line-desc-${i}`} required bind:value={line.description} />
						</Field.Field>
						<Field.Field>
							<Field.Label for={`inv-line-qty-${i}`}>Qty</Field.Label>
							<Input id={`inv-line-qty-${i}`} inputmode="decimal" required bind:value={line.quantity} />
						</Field.Field>
						<Field.Field>
							<Field.Label for={`inv-line-price-${i}`}>Unit price</Field.Label>
							<Input id={`inv-line-price-${i}`} inputmode="decimal" required bind:value={line.unit_price} />
						</Field.Field>
						<Field.Field>
							<Field.Label for={`inv-line-disc-${i}`}>Disc %</Field.Label>
							<Input id={`inv-line-disc-${i}`} inputmode="decimal" bind:value={line.discount_percent} placeholder="0" />
						</Field.Field>
						<Field.Field>
							<Field.Label for={`inv-line-tax-${i}`}>Tax code</Field.Label>
							<NativeSelect.Root id={`inv-line-tax-${i}`} bind:value={line.tax_code_id}>
								<NativeSelect.Option value="">None</NativeSelect.Option>
								{#each taxCodes as tc (tc.id)}
									<NativeSelect.Option value={tc.id}>{tc.code} ({tc.rate.toString()}%)</NativeSelect.Option>
								{/each}
							</NativeSelect.Root>
						</Field.Field>
						<div class="flex items-end sm:col-span-6">
							<span class="text-sm text-muted-foreground mr-auto">
								Preview: {linePreviewTotal(line)} (estimate — server totals are authoritative)
							</span>
							{#if createLines.length > 1}
								<Button type="button" variant="outline" size="sm" onclick={() => removeLine(i)}>
									Remove line
								</Button>
							{/if}
						</div>
					</div>
				{/each}
			</div>
			<div class="flex gap-2">
				<Button type="button" variant="outline" onclick={addLine}>Add line</Button>
				<Button type="submit" disabled={createLoading}>
					{createLoading ? 'Saving…' : 'Save draft'}
				</Button>
			</div>
		</form>
	{/if}

	<Tabs.Root bind:value={activeTab}>
		<Tabs.List class="mb-4" aria-label="Document type">
			{#each tabs as tab (tab.key)}
				<Tabs.Trigger value={tab.key}>{tab.label}</Tabs.Trigger>
			{/each}
		</Tabs.List>
	</Tabs.Root>

	<div class="mb-4 flex flex-wrap gap-3">
		<Field.Field class="w-48">
			<Field.Label for="inv-status-filter">Status</Field.Label>
			<NativeSelect.Root id="inv-status-filter" bind:value={statusFilter}>
				{#each statusOptions as opt (opt.value)}
					<NativeSelect.Option value={opt.value}>{opt.label}</NativeSelect.Option>
				{/each}
			</NativeSelect.Root>
		</Field.Field>
		<Field.Field class="min-w-48 flex-1">
			<Field.Label for="inv-search">Search</Field.Label>
			<Input id="inv-search" bind:value={searchQuery} placeholder="Number, reference…" />
		</Field.Field>
	</div>

	{#if isLoading}
		<p role="status">Loading…</p>
	{:else if invoices.length === 0}
		<p>No {activeLabel.toLowerCase()} found.</p>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Number</Table.Head>
					<Table.Head>Contact</Table.Head>
					<Table.Head>Issue date</Table.Head>
					<Table.Head>Due date</Table.Head>
					<Table.Head>Total</Table.Head>
					<Table.Head>Status</Table.Head>
					<Table.Head><span class="sr-only">Actions</span></Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each invoices as inv (inv.id)}
					<Table.Row>
						<Table.Cell>{inv.invoice_number}</Table.Cell>
						<Table.Cell>{contactName(inv.contact_id)}</Table.Cell>
						<Table.Cell>{formatDate(inv.issue_date)}</Table.Cell>
						<Table.Cell>{formatDate(inv.due_date)}</Table.Cell>
						<Table.Cell>{inv.total.toString()} {inv.currency}</Table.Cell>
						<Table.Cell>{inv.status}</Table.Cell>
						<Table.Cell>
							<a href={viewUrl(inv)} class="text-sm underline underline-offset-2">
								View<span class="sr-only"> {inv.invoice_number}</span>
							</a>
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	{/if}
</section>
