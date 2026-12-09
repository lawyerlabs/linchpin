<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
	import { canWriteFinance } from '../../access.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import {
		financeApi,
		type Invoice,
		type CreditApplication,
		type CreditAllocation
	} from '../../api.ts';
	import { api } from '#lib/api.ts';
	import type { Contact } from '#lib/api.ts';

	// --- Params ---
	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let invoiceId = $derived(page.params.invoiceID);

	// --- State ---
	let invoice = $state<Invoice | null>(null);
	let contacts = $state<Contact[]>([]);
	let applications = $state<CreditApplication[]>([]);
	let error = $state('');
	let isLoading = $state(true);
	let canEdit = $derived(canWriteFinance($tenantRole, $writableModules));

	// --- Send/Void ---
	let actionError = $state('');
	let actionLoading = $state(false);
	let showVoidConfirm = $state(false);

	// --- Apply credit (credit note only) ---
	let openInvoices = $state<Invoice[]>([]);
	let applyAllocations = $state<{ invoice_id: string; amount: string }[]>([]);
	let applyError = $state('');
	let applyLoading = $state(false);
	// request_id is generated once per form open, then reused on retry (idempotency)
	let applyRequestId = $state('');

	// --- Unapply ---
	let unapplyError = $state('');
	let unapplyLoading = $state('');

	// --- Load ---
	let loadSeq = 0;
	async function load() {
		const seq = ++loadSeq;
		const tenant = tenantId;
		const id = invoiceId;
		if (!tenant || !id) return;
		isLoading = true;
		try {
			const [inv, ctacts] = await Promise.all([
				financeApi.getInvoice(tenant, id),
				api.listContacts(tenant)
			]);
			if (seq !== loadSeq) return;
			invoice = inv;
			contacts = ctacts;
			error = '';
			// Load credit applications if it's a credit note
			if (inv.invoice_type === 'CREDIT_NOTE' || inv.invoice_type === 'PURCHASE_CREDIT_NOTE') {
				const apps = await financeApi.listCreditApplications(tenant, id, true);
				if (seq !== loadSeq) return;
				applications = apps;
			}
			// Load open invoices for the same contact (for apply-credit form)
			if (
				(inv.invoice_type === 'CREDIT_NOTE' || inv.invoice_type === 'PURCHASE_CREDIT_NOTE') &&
				appliableStatus(inv.status)
			) {
				const targetType = inv.invoice_type === 'CREDIT_NOTE' ? 'SALES' : 'PURCHASE';
				const open = await financeApi.listInvoices(tenant, {
					type: targetType,
					contact_id: inv.contact_id
				});
				if (seq !== loadSeq) return;
				// Only show ones that are not fully paid/voided
				openInvoices = open.filter(
					(o) =>
						o.status === 'SENT' ||
						o.status === 'PARTIALLY_PAID' ||
						o.status === 'OVERDUE'
				);
			}
		} catch (err) {
			if (seq === loadSeq) error = parseApiError(err);
		} finally {
			if (seq === loadSeq) isLoading = false;
		}
	}

	$effect(() => {
		tenantId;
		invoiceId;
		untrack(() => {
			invoice = null;
			applications = [];
			openInvoices = [];
			applyAllocations = [];
			error = '';
			actionError = '';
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

	function listUrl() {
		return `/finance/invoices?tenant=${encodeURIComponent(tenantId)}`;
	}

	function isCreditNote() {
		return (
			invoice?.invoice_type === 'CREDIT_NOTE' ||
			invoice?.invoice_type === 'PURCHASE_CREDIT_NOTE'
		);
	}

	function canSend() {
		return canEdit && invoice?.status === 'DRAFT';
	}

	function canVoid() {
		return (
			canEdit &&
			invoice?.status !== 'PAID' &&
			invoice?.status !== 'VOIDED' &&
			invoice?.status !== null
		);
	}

	function canApplyCredit() {
		return (
			canEdit &&
			isCreditNote() &&
			appliableStatus(invoice?.status)
		);
	}

	// Matches the backend: an unapplied credit note past its due date turns OVERDUE and stays appliable.
	function appliableStatus(status: string | undefined) {
		return status === 'SENT' || status === 'PARTIALLY_PAID' || status === 'OVERDUE';
	}

	// --- Actions ---
	async function send() {
		if (!invoice) return;
		actionLoading = true;
		actionError = '';
		try {
			await financeApi.sendInvoice(tenantId, invoice.id);
			// Reload so a sent credit note gets its applications and open invoices.
			await load();
		} catch (err) {
			actionError = parseApiError(err);
		} finally {
			actionLoading = false;
		}
	}

	async function doVoid() {
		if (!invoice) return;
		actionLoading = true;
		actionError = '';
		showVoidConfirm = false;
		try {
			invoice = await financeApi.voidInvoice(tenantId, invoice.id);
		} catch (err) {
			actionError = parseApiError(err);
		} finally {
			actionLoading = false;
		}
	}

	async function downloadPdf() {
		if (!invoice) return;
		actionError = '';
		try {
			await financeApi.downloadInvoicePdf(tenantId, invoice.id, invoice.invoice_number);
		} catch (err) {
			actionError = parseApiError(err);
		}
	}

	// --- Apply credit ---
	function openApplyForm() {
		// New request_id each time the form opens; kept on retry
		applyRequestId = crypto.randomUUID();
		applyAllocations = openInvoices.length > 0
			? [{ invoice_id: openInvoices[0].id, amount: '' }]
			: [];
		applyError = '';
	}

	function addAllocation() {
		applyAllocations = [...applyAllocations, { invoice_id: '', amount: '' }];
	}

	function removeAllocation(i: number) {
		applyAllocations = applyAllocations.filter((_, idx) => idx !== i);
	}

	async function submitApply(event: SubmitEvent) {
		event.preventDefault();
		if (!invoice) return;
		applyLoading = true;
		applyError = '';
		try {
			const allocations: CreditAllocation[] = applyAllocations.map((a) => ({
				invoice_id: a.invoice_id,
				amount: a.amount
			}));
			await financeApi.applyCredit(tenantId, invoice.id, {
				request_id: applyRequestId,
				allocations
			});
			// Don't reset applyRequestId — reuse on retry
			applyAllocations = [];
			await load();
		} catch (err) {
			applyError = parseApiError(err);
			// Keep applyRequestId so a retry sends the same request_id (idempotent)
		} finally {
			applyLoading = false;
		}
	}

	async function unapply(applicationId: string) {
		unapplyLoading = applicationId;
		unapplyError = '';
		try {
			await financeApi.unapplyCredit(tenantId, applicationId);
			await load();
		} catch (err) {
			unapplyError = parseApiError(err);
		} finally {
			unapplyLoading = '';
		}
	}
</script>

<section class="mx-auto max-w-5xl px-4 py-6">
	<div class="mb-4">
		<a href={listUrl()} class="text-sm underline underline-offset-2">← Back to invoices</a>
	</div>

	{#if error}
		<Alert.Root variant="destructive" class="mb-6">
			<Alert.Description>{error}</Alert.Description>
		</Alert.Root>
	{/if}

	{#if isLoading}
		<p role="status">Loading…</p>
	{:else if invoice}
		<div class="mb-6 flex flex-wrap items-start justify-between gap-4">
			<div>
				<h1 class="text-2xl font-semibold">{invoice.invoice_number}</h1>
				<p class="text-muted-foreground">
					{invoice.invoice_type.replace('_', ' ')} ·
					{contactName(invoice.contact_id)} ·
					{invoice.status}
				</p>
			</div>
			<div class="flex flex-wrap gap-2">
				{#if canSend()}
					<Button onclick={send} disabled={actionLoading}>
						{actionLoading ? 'Sending…' : 'Send'}
					</Button>
				{/if}
				{#if canVoid() && !showVoidConfirm}
					<Button variant="outline" onclick={() => (showVoidConfirm = true)} disabled={actionLoading}>
						Void
					</Button>
				{/if}
				<Button variant="outline" onclick={downloadPdf}>PDF</Button>
			</div>
		</div>

		{#if actionError}
			<Alert.Root variant="destructive" class="mb-4">
				<Alert.Description>{actionError}</Alert.Description>
			</Alert.Root>
		{/if}

		{#if showVoidConfirm}
			<div
				role="alertdialog"
				aria-modal="true"
				aria-labelledby="void-confirm-title"
				class="mb-4 rounded-lg border border-destructive p-4"
			>
				<h2 id="void-confirm-title" class="mb-2 font-medium text-destructive">Confirm void</h2>
				<p class="mb-4 text-sm">This cannot be undone. The invoice will be permanently voided.</p>
				<div class="flex gap-2">
					<Button variant="destructive" onclick={doVoid} disabled={actionLoading}>
						{actionLoading ? 'Voiding…' : 'Void invoice'}
					</Button>
					<Button variant="outline" onclick={() => (showVoidConfirm = false)}>Cancel</Button>
				</div>
			</div>
		{/if}

		<!-- Invoice header fields -->
		<dl class="mb-6 grid gap-3 sm:grid-cols-3 text-sm">
			<div>
				<dt class="font-medium text-muted-foreground">Issue date</dt>
				<dd>{formatDate(invoice.issue_date)}</dd>
			</div>
			<div>
				<dt class="font-medium text-muted-foreground">Due date</dt>
				<dd>{formatDate(invoice.due_date)}</dd>
			</div>
			<div>
				<dt class="font-medium text-muted-foreground">Currency</dt>
				<dd>{invoice.currency}</dd>
			</div>
			{#if invoice.reference}
				<div>
					<dt class="font-medium text-muted-foreground">Reference</dt>
					<dd>{invoice.reference}</dd>
				</div>
			{/if}
			{#if invoice.notes}
				<div class="sm:col-span-3">
					<dt class="font-medium text-muted-foreground">Notes</dt>
					<dd>{invoice.notes}</dd>
				</div>
			{/if}
		</dl>

		<!-- Lines -->
		{#if invoice.lines && invoice.lines.length > 0}
			<h2 class="mb-2 font-medium">Lines</h2>
			<Table.Root class="mb-6">
				<Table.Header>
					<Table.Row>
						<Table.Head>#</Table.Head>
						<Table.Head>Description</Table.Head>
						<Table.Head>Qty</Table.Head>
						<Table.Head>Unit price</Table.Head>
						<Table.Head>Disc %</Table.Head>
						<Table.Head>Tax rate</Table.Head>
						<Table.Head>Subtotal</Table.Head>
						<Table.Head>Tax</Table.Head>
						<Table.Head>Total</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each invoice.lines as line (line.id)}
						<Table.Row>
							<Table.Cell>{line.line_number}</Table.Cell>
							<Table.Cell>{line.description}</Table.Cell>
							<Table.Cell>{line.quantity.toString()}</Table.Cell>
							<Table.Cell>{line.unit_price.toString()}</Table.Cell>
							<Table.Cell>{line.discount_percent.toString()}%</Table.Cell>
							<Table.Cell>{line.tax_rate.toString()}%</Table.Cell>
							<Table.Cell>{line.line_subtotal.toString()}</Table.Cell>
							<Table.Cell>{line.line_tax.toString()}</Table.Cell>
							<Table.Cell>{line.line_total.toString()}</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		{/if}

		<!-- Totals (server values — authoritative) -->
		<div class="mb-6 flex justify-end">
			<dl class="space-y-1 text-sm w-64">
				<div class="flex justify-between">
					<dt class="text-muted-foreground">Subtotal</dt>
					<dd>{invoice.subtotal.toString()} {invoice.currency}</dd>
				</div>
				<div class="flex justify-between">
					<dt class="text-muted-foreground">Tax</dt>
					<dd>{invoice.tax_amount.toString()} {invoice.currency}</dd>
				</div>
				<div class="flex justify-between font-semibold">
					<dt>Total</dt>
					<dd>{invoice.total.toString()} {invoice.currency}</dd>
				</div>
				{#if invoice.amount_paid && !invoice.amount_paid.isZero?.()}
					<div class="flex justify-between text-muted-foreground">
						<dt>Paid</dt>
						<dd>{invoice.amount_paid.toString()} {invoice.currency}</dd>
					</div>
				{/if}
			</dl>
		</div>

		<!-- Credit note sections -->
		{#if isCreditNote()}
			<!-- Applied credits list -->
			{#if applications.length > 0}
				<h2 class="mb-2 font-medium">Applied to</h2>
				{#if unapplyError}
					<Alert.Root variant="destructive" class="mb-2">
						<Alert.Description>{unapplyError}</Alert.Description>
					</Alert.Root>
				{/if}
				<Table.Root class="mb-6">
					<Table.Header>
						<Table.Row>
							<Table.Head>Invoice</Table.Head>
							<Table.Head>Amount</Table.Head>
							<Table.Head>Applied at</Table.Head>
							<Table.Head>Status</Table.Head>
							{#if canEdit}<Table.Head><span class="sr-only">Actions</span></Table.Head>{/if}
						</Table.Row>
					</Table.Header>
					<Table.Body>
						{#each applications as app (app.id)}
							<Table.Row>
								<Table.Cell>{app.invoice_id}</Table.Cell>
								<Table.Cell>{app.amount.toString()}</Table.Cell>
								<Table.Cell>{formatDate(app.applied_at)}</Table.Cell>
								<Table.Cell>{app.reversed_at ? 'Reversed' : 'Active'}</Table.Cell>
								{#if canEdit}
									<Table.Cell>
										{#if !app.reversed_at}
											<Button
												size="sm"
												variant="outline"
												onclick={() => unapply(app.id)}
												disabled={unapplyLoading === app.id}
											>
												{unapplyLoading === app.id ? 'Unapplying…' : 'Unapply'}
											</Button>
										{/if}
									</Table.Cell>
								{/if}
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
			{/if}

			<!-- Apply credit form -->
			{#if canApplyCredit() && openInvoices.length > 0}
				{#if applyAllocations.length === 0}
					<Button variant="outline" onclick={openApplyForm} class="mb-4">Apply credit</Button>
				{:else}
					<form
						class="mb-6 rounded-lg border p-4"
						onsubmit={submitApply}
						aria-labelledby="apply-credit-title"
					>
						<h2 id="apply-credit-title" class="mb-3 font-medium">Apply credit to invoices</h2>
						{#if applyError}
							<Alert.Root variant="destructive" class="mb-3">
								<Alert.Description>{applyError}</Alert.Description>
							</Alert.Root>
						{/if}
						<div class="mb-3 space-y-2">
							{#each applyAllocations as alloc, i (i)}
								<div class="flex gap-2 items-end">
									<Field.Field class="flex-1">
										<Field.Label for={`alloc-inv-${i}`}>Invoice</Field.Label>
										<NativeSelect.Root id={`alloc-inv-${i}`} bind:value={alloc.invoice_id} required>
											<NativeSelect.Option value="">Select…</NativeSelect.Option>
											{#each openInvoices as oi (oi.id)}
												<NativeSelect.Option value={oi.id}>
													{oi.invoice_number} — {oi.total.toString()} {oi.currency}
												</NativeSelect.Option>
											{/each}
										</NativeSelect.Root>
									</Field.Field>
									<Field.Field class="w-36">
										<Field.Label for={`alloc-amt-${i}`}>Amount</Field.Label>
										<Input id={`alloc-amt-${i}`} inputmode="decimal" required bind:value={alloc.amount} />
									</Field.Field>
									{#if applyAllocations.length > 1}
										<Button type="button" variant="outline" size="sm" onclick={() => removeAllocation(i)}>
											Remove
										</Button>
									{/if}
								</div>
							{/each}
						</div>
						<div class="flex gap-2">
							<Button type="button" variant="outline" onclick={addAllocation}>Add invoice</Button>
							<Button type="submit" disabled={applyLoading}>
								{applyLoading ? 'Applying…' : 'Apply'}
							</Button>
							<Button type="button" variant="outline" onclick={() => (applyAllocations = [])}>
								Cancel
							</Button>
						</div>
					</form>
				{/if}
			{:else if canApplyCredit() && openInvoices.length === 0}
				<p class="mb-4 text-sm text-muted-foreground">No open invoices found for this contact.</p>
			{/if}
		{/if}
	{/if}
</section>
