<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import Decimal from 'decimal.js';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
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
		type CreatePaymentInput,
		type Invoice,
		type Payment,
		type PaymentType
	} from '../api.ts';
	import { api } from '#lib/api.ts';
	import type { Contact } from '#lib/api.ts';

	// --- Constants ---
	const tabs: { key: PaymentType; label: string }[] = [
		{ key: 'RECEIVED', label: 'Received' },
		{ key: 'MADE', label: 'Made' }
	];
	// RECEIVED settles sales invoices; MADE settles purchase bills.
	const invoiceTypeFor: Record<PaymentType, 'SALES' | 'PURCHASE'> = { RECEIVED: 'SALES', MADE: 'PURCHASE' };
	const openStatuses = new Set(['SENT', 'PARTIALLY_PAID', 'OVERDUE']);
	const today = () => new Date().toISOString().slice(0, 10);

	// --- State ---
	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let activeTab = $state<PaymentType>('RECEIVED');
	let payments = $state<Payment[]>([]);
	let contacts = $state<Contact[]>([]);
	let error = $state('');
	let isLoading = $state(true);
	let canEdit = $derived(canWriteFinance($tenantRole, $writableModules));
	let showCreateForm = $state(false);

	// Create form
	let createContactId = $state('');
	let createDate = $state(today());
	let createAmount = $state('');
	let createMethod = $state('');
	let createBank = $state('');
	let createReference = $state('');
	let createInvoiceId = $state('');
	let createAllocAmount = $state('');
	let createInvoices = $state<Invoice[]>([]);
	let createError = $state('');
	let createLoading = $state(false);

	// Per-row allocate and reverse forms; one of each open at a time.
	let allocPaymentId = $state('');
	let allocInvoiceId = $state('');
	let allocAmount = $state('');
	let allocInvoices = $state<Invoice[]>([]);
	let allocError = $state('');
	let reversePaymentId = $state('');
	let reverseDate = $state(today());
	let reverseReason = $state('');
	let reverseError = $state('');

	// --- Load ---
	// Each load gets a sequence number; a response for an older request, tab or tenant is dropped.
	let loadSeq = 0;
	async function load() {
		const seq = ++loadSeq;
		const tenant = tenantId;
		if (!tenant) return;
		isLoading = true;
		try {
			const next = await financeApi.listPayments(tenant, { type: activeTab });
			if (seq !== loadSeq) return;
			payments = next;
			error = '';
		} catch (err) {
			if (seq === loadSeq) error = parseApiError(err);
		} finally {
			if (seq === loadSeq) isLoading = false;
		}
	}

	let refSeq = 0;
	async function loadContacts() {
		const seq = ++refSeq;
		const tenant = tenantId;
		if (!tenant) return;
		try {
			const next = await api.listContacts(tenant);
			if (seq !== refSeq) return;
			contacts = next;
		} catch (err) {
			if (seq === refSeq) error = parseApiError(err);
		}
	}

	$effect(() => {
		tenantId;
		untrack(() => {
			contacts = [];
			showCreateForm = false;
			resetCreate();
			closeRowForms();
			loadContacts();
		});
	});

	$effect(() => {
		tenantId;
		activeTab;
		untrack(() => {
			payments = [];
			closeRowForms();
			load();
		});
	});

	// Open invoices of the matching type for one contact; the server does not filter by several statuses at once.
	async function openInvoicesFor(contactId: string, type: 'SALES' | 'PURCHASE'): Promise<Invoice[]> {
		const all = await financeApi.listInvoices(tenantId, { type, contact_id: contactId });
		return all.filter((inv) => openStatuses.has(inv.status));
	}

	let invoiceSeq = 0;
	$effect(() => {
		const contact = createContactId;
		const type = invoiceTypeFor[activeTab];
		untrack(() => {
			createInvoiceId = '';
			createInvoices = [];
			const seq = ++invoiceSeq;
			if (!contact) return;
			openInvoicesFor(contact, type)
				.then((list) => { if (seq === invoiceSeq) createInvoices = list; })
				.catch((err) => { if (seq === invoiceSeq) createError = parseApiError(err); });
		});
	});

	// --- Helpers ---
	function contactName(id?: string | null) {
		if (!id) return '';
		return contacts.find((c) => c.id === id)?.name ?? id;
	}

	function allocatedOf(p: Payment): Decimal {
		return p.allocations.reduce((sum, a) => sum.plus(a.amount), new Decimal(0));
	}

	function remainderOf(p: Payment): Decimal {
		return new Decimal(p.amount).minus(allocatedOf(p));
	}

	function statusOf(p: Payment): string {
		if (p.reversal_of_payment_id) return 'Reversal';
		if (p.reversed_by_payment_id || p.reversed_at) return 'Reversed';
		return 'Active';
	}

	const canReverse = (p: Payment) => statusOf(p) === 'Active';
	const canAllocate = (p: Payment) => canReverse(p) && !!p.contact_id && remainderOf(p).gt(0);

	function resetCreate() {
		createContactId = '';
		createDate = today();
		createAmount = '';
		createMethod = '';
		createBank = '';
		createReference = '';
		createInvoiceId = '';
		createAllocAmount = '';
		createError = '';
	}

	function closeRowForms() {
		allocPaymentId = '';
		reversePaymentId = '';
		allocError = '';
		reverseError = '';
	}

	// --- Actions ---
	async function submitCreate(event: SubmitEvent) {
		event.preventDefault();
		if (!canEdit) return;
		const amount = parseAmount(createAmount);
		const alloc = parseAmount(createAllocAmount);
		if (!amount || amount.lte(0)) {
			createError = 'Enter an amount greater than zero.';
			return;
		}
		if (alloc === null) {
			createError = 'Allocation amount must be a number.';
			return;
		}
		createLoading = true;
		createError = '';
		try {
			const input: CreatePaymentInput = {
				request_id: crypto.randomUUID(),
				payment_type: activeTab,
				contact_id: createContactId || undefined,
				payment_date: createDate,
				amount: amount.toFixed(),
				payment_method: createMethod.trim() || undefined,
				bank_account: createBank.trim() || undefined,
				reference: createReference.trim() || undefined,
				allocations: createInvoiceId
					? [{ invoice_id: createInvoiceId, amount: alloc.gt(0) ? alloc.toFixed() : amount.toFixed() }]
					: undefined
			};
			await financeApi.createPayment(tenantId, input);
			showCreateForm = false;
			resetCreate();
			await load();
		} catch (err) {
			createError = parseApiError(err);
		} finally {
			createLoading = false;
		}
	}

	async function openAllocate(p: Payment) {
		closeRowForms();
		allocPaymentId = p.id;
		allocInvoiceId = '';
		allocAmount = '';
		allocInvoices = [];
		try {
			const list = await openInvoicesFor(p.contact_id!, invoiceTypeFor[p.payment_type]);
			if (allocPaymentId === p.id) allocInvoices = list;
		} catch (err) {
			if (allocPaymentId === p.id) allocError = parseApiError(err);
		}
	}

	async function submitAllocate(event: SubmitEvent, p: Payment) {
		event.preventDefault();
		const amount = parseAmount(allocAmount);
		if (!allocInvoiceId || !amount || amount.lte(0) || amount.gt(remainderOf(p))) {
			allocError = 'Choose an invoice and an amount up to the unallocated balance.';
			return;
		}
		try {
			await financeApi.allocatePayment(tenantId, p.id, { invoice_id: allocInvoiceId, amount: amount.toFixed() });
			closeRowForms();
			await load();
		} catch (err) {
			allocError = parseApiError(err);
		}
	}

	function openReverse(p: Payment) {
		closeRowForms();
		reversePaymentId = p.id;
		reverseDate = today();
		reverseReason = '';
	}

	async function submitReverse(event: SubmitEvent, p: Payment) {
		event.preventDefault();
		if (!reverseReason.trim()) {
			reverseError = 'Enter a reason for the reversal.';
			return;
		}
		try {
			await financeApi.reversePayment(tenantId, p.id, { payment_date: reverseDate, reason: reverseReason.trim() });
			closeRowForms();
			await load();
		} catch (err) {
			reverseError = parseApiError(err);
		}
	}
</script>

<section class="mx-auto max-w-6xl px-4 py-6">
	<div class="mb-6 flex items-center justify-between">
		<h1 class="text-2xl font-semibold">Payments</h1>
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
		<form class="mb-8 rounded-lg border p-6" onsubmit={submitCreate} aria-labelledby="pay-create-title">
			<div class="mb-4 flex items-center justify-between">
				<h2 id="pay-create-title" class="text-lg font-medium">
					{activeTab === 'RECEIVED' ? 'New payment received' : 'New payment made'}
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
					<Field.Label for="pay-contact">Contact</Field.Label>
					<NativeSelect.Root id="pay-contact" bind:value={createContactId} required>
						<NativeSelect.Option value="">Select contact…</NativeSelect.Option>
						{#each contacts as c (c.id)}
							<NativeSelect.Option value={c.id}>{c.name}</NativeSelect.Option>
						{/each}
					</NativeSelect.Root>
				</Field.Field>
				<Field.Field>
					<Field.Label for="pay-date">Payment date</Field.Label>
					<Input id="pay-date" type="date" required bind:value={createDate} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="pay-amount">Amount</Field.Label>
					<Input id="pay-amount" inputmode="decimal" required bind:value={createAmount} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="pay-method">Method (optional)</Field.Label>
					<Input id="pay-method" bind:value={createMethod} placeholder="EFT, cheque, card…" />
				</Field.Field>
				<Field.Field>
					<Field.Label for="pay-bank">Bank account code (optional)</Field.Label>
					<Input id="pay-bank" bind:value={createBank} placeholder="1100" />
				</Field.Field>
				<Field.Field>
					<Field.Label for="pay-reference">Reference (optional)</Field.Label>
					<Input id="pay-reference" bind:value={createReference} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="pay-alloc-invoice">Allocate to invoice (optional)</Field.Label>
					<NativeSelect.Root id="pay-alloc-invoice" bind:value={createInvoiceId} disabled={!createContactId}>
						<NativeSelect.Option value="">Not allocated</NativeSelect.Option>
						{#each createInvoices as inv (inv.id)}
							<NativeSelect.Option value={inv.id}>{inv.invoice_number} ({inv.status})</NativeSelect.Option>
						{/each}
					</NativeSelect.Root>
				</Field.Field>
				<Field.Field>
					<Field.Label for="pay-alloc-amount">Allocation amount (blank = full amount)</Field.Label>
					<Input id="pay-alloc-amount" inputmode="decimal" bind:value={createAllocAmount} disabled={!createInvoiceId} />
				</Field.Field>
			</div>

			<Button type="submit" disabled={createLoading}>
				{createLoading ? 'Saving…' : 'Save payment'}
			</Button>
		</form>
	{/if}

	<Tabs.Root bind:value={activeTab}>
		<Tabs.List class="mb-4" aria-label="Payment type">
			{#each tabs as tab (tab.key)}
				<Tabs.Trigger value={tab.key}>{tab.label}</Tabs.Trigger>
			{/each}
		</Tabs.List>
	</Tabs.Root>

	{#if isLoading}
		<p role="status">Loading…</p>
	{:else if payments.length === 0}
		<p>No payments found.</p>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Number</Table.Head>
					<Table.Head>Date</Table.Head>
					<Table.Head>Contact</Table.Head>
					<Table.Head>Amount</Table.Head>
					<Table.Head>Allocated</Table.Head>
					<Table.Head>Status</Table.Head>
					<Table.Head><span class="sr-only">Actions</span></Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each payments as p (p.id)}
					<Table.Row>
						<Table.Cell>{p.payment_number}</Table.Cell>
						<Table.Cell>{p.payment_date.slice(0, 10)}</Table.Cell>
						<Table.Cell>{contactName(p.contact_id)}</Table.Cell>
						<Table.Cell>{p.amount.toString()} {p.currency}</Table.Cell>
						<Table.Cell>{allocatedOf(p).toString()} {p.currency}</Table.Cell>
						<Table.Cell>{statusOf(p)}</Table.Cell>
						<Table.Cell>
							<div class="flex gap-2">
								{#if canEdit && canAllocate(p)}
									<Button variant="outline" size="sm" aria-label={`Allocate ${p.payment_number}`} onclick={() => openAllocate(p)}>
										Allocate
									</Button>
								{/if}
								{#if canEdit && canReverse(p)}
									<Button variant="outline" size="sm" aria-label={`Reverse ${p.payment_number}`} onclick={() => openReverse(p)}>
										Reverse
									</Button>
								{/if}
							</div>
						</Table.Cell>
					</Table.Row>
					{#if allocPaymentId === p.id}
						<Table.Row>
							<Table.Cell colspan={7}>
								<form class="flex flex-wrap items-end gap-3" onsubmit={(e) => submitAllocate(e, p)}>
									{#if allocError}
										<Alert.Root variant="destructive" class="w-full">
											<Alert.Description>{allocError}</Alert.Description>
										</Alert.Root>
									{/if}
									<Field.Field class="min-w-48">
										<Field.Label for={`pay-alloc-inv-${p.id}`}>Invoice</Field.Label>
										<NativeSelect.Root id={`pay-alloc-inv-${p.id}`} bind:value={allocInvoiceId} required>
											<NativeSelect.Option value="">Select invoice…</NativeSelect.Option>
											{#each allocInvoices as inv (inv.id)}
												<NativeSelect.Option value={inv.id}>{inv.invoice_number} ({inv.status})</NativeSelect.Option>
											{/each}
										</NativeSelect.Root>
									</Field.Field>
									<Field.Field>
										<Field.Label for={`pay-alloc-amt-${p.id}`}>Amount (max {remainderOf(p).toString()})</Field.Label>
										<Input id={`pay-alloc-amt-${p.id}`} inputmode="decimal" required bind:value={allocAmount} />
									</Field.Field>
									<Button type="submit">Allocate</Button>
									<Button type="button" variant="outline" onclick={closeRowForms}>Cancel</Button>
								</form>
							</Table.Cell>
						</Table.Row>
					{/if}
					{#if reversePaymentId === p.id}
						<Table.Row>
							<Table.Cell colspan={7}>
								<form class="flex flex-wrap items-end gap-3" onsubmit={(e) => submitReverse(e, p)}>
									{#if reverseError}
										<Alert.Root variant="destructive" class="w-full">
											<Alert.Description>{reverseError}</Alert.Description>
										</Alert.Root>
									{/if}
									<Field.Field>
										<Field.Label for={`pay-rev-date-${p.id}`}>Reversal date</Field.Label>
										<Input id={`pay-rev-date-${p.id}`} type="date" required bind:value={reverseDate} />
									</Field.Field>
									<Field.Field class="min-w-64 flex-1">
										<Field.Label for={`pay-rev-reason-${p.id}`}>Reason</Field.Label>
										<Input id={`pay-rev-reason-${p.id}`} required bind:value={reverseReason} />
									</Field.Field>
									<Button type="submit" variant="destructive">Reverse payment</Button>
									<Button type="button" variant="outline" onclick={closeRowForms}>Cancel</Button>
								</form>
							</Table.Cell>
						</Table.Row>
					{/if}
				{/each}
			</Table.Body>
		</Table.Root>
	{/if}
</section>
