<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import Decimal from 'decimal.js';
	import { api, type WorkspaceFile } from '#lib/api.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
	import { approvalNeeded, canApproveFinance, canWriteFinance, parseAmount } from '../access.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { financeApi, type Expense, type ExpenseReceipt, type ExpenseStatus } from '../api.ts';

	// --- State ---
	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let expenses = $state<Expense[]>([]);
	let error = $state('');
	let isLoading = $state(true);
	let canEdit = $derived(canWriteFinance($tenantRole, $writableModules));
	let canApprove = $derived(canApproveFinance($tenantRole, $writableModules));

	// Create form
	let showCreateForm = $state(false);
	let createDate = $state(today());
	let createMerchant = $state('');
	let createDescription = $state('');
	let createAmount = $state('');
	let createCurrency = $state('');
	let createExpenseAccount = $state('');
	let createPaymentAccount = $state('');
	let createRequiresReceipt = $state(true);
	let createError = $state('');
	let createLoading = $state(false);

	// Action row state
	let actionId = $state('');
	let actionType = $state('');
	let rejectReason = $state('');
	let actionError = $state('');

	// Receipts panel: one expense at a time.
	let receiptsFor = $state('');
	let receipts = $state<ExpenseReceipt[]>([]);
	let files = $state<WorkspaceFile[]>([]);
	let attachId = $state('');
	let receiptError = $state('');
	let receiptSeq = 0;

	function today() {
		return new Date().toISOString().slice(0, 10);
	}

	function resetCreate() {
		createDate = today();
		createMerchant = '';
		createDescription = '';
		createAmount = '';
		createCurrency = '';
		createExpenseAccount = '';
		createPaymentAccount = '';
		createRequiresReceipt = true;
		createError = '';
		createLoading = false;
	}

	// --- Load ---
	let loadSeq = 0;
	async function load() {
		const seq = ++loadSeq;
		const tenant = tenantId;
		if (!tenant) return;
		isLoading = true;
		try {
			const list = await financeApi.listExpenses(tenant);
			if (seq !== loadSeq) return;
			expenses = list;
			error = '';
		} catch (err) {
			if (seq === loadSeq) error = parseApiError(err);
		} finally {
			if (seq === loadSeq) isLoading = false;
		}
	}

	$effect(() => {
		tenantId;
		untrack(() => {
			expenses = [];
			showCreateForm = false;
			resetCreate();
			actionId = '';
			receiptsFor = '';
			load();
		});
	});

	// --- Actions ---
	async function submitCreate(event: SubmitEvent) {
		event.preventDefault();
		if (!canEdit) return;
		const amount = parseAmount(createAmount);
		if (!amount || amount.lte(0)) {
			createError = 'Enter a positive amount.';
			return;
		}
		createLoading = true;
		createError = '';
		try {
			const exp = await financeApi.createExpense(tenantId, {
				expense_date: createDate,
				merchant: createMerchant.trim(),
				description: createDescription.trim() || undefined,
				expense_account_id: createExpenseAccount.trim(),
				payment_account_id: createPaymentAccount.trim(),
				amount: amount.toString(),
				currency: createCurrency.trim() || undefined,
				requires_receipt: createRequiresReceipt
			});
			expenses = [exp, ...expenses];
			showCreateForm = false;
			resetCreate();
		} catch (err) {
			createError = parseApiError(err);
		} finally {
			createLoading = false;
		}
	}

	async function doAction(id: string, type: string) {
		actionError = '';
		try {
			let updated: Expense;
			if (type === 'submit') {
				updated = await financeApi.submitExpense(tenantId, id);
			} else if (type === 'approve') {
				updated = await financeApi.approveExpense(tenantId, id);
			} else if (type === 'reject') {
				updated = await financeApi.rejectExpense(tenantId, id, rejectReason.trim());
				rejectReason = '';
			} else if (type === 'post') {
				updated = await financeApi.postExpense(tenantId, id);
			} else {
				return;
			}
			expenses = expenses.map((e) => (e.id === updated.id ? updated : e));
			actionId = '';
			actionType = '';
		} catch (err) {
			actionError = parseApiError(err);
		}
	}

	function openAction(id: string, type: string) {
		actionId = id;
		actionType = type;
		actionError = '';
		rejectReason = '';
	}

	async function toggleReceipts(id: string) {
		const seq = ++receiptSeq;
		receiptError = '';
		attachId = '';
		receipts = [];
		files = [];
		if (receiptsFor === id) {
			receiptsFor = '';
			return;
		}
		receiptsFor = id;
		try {
			const [list, available] = await Promise.all([
				financeApi.listExpenseReceipts(tenantId, id),
				// Receipts must be matter documents the caller can read; core /files applies those rules.
				canEdit ? api.listFiles(tenantId) : Promise.resolve([] as WorkspaceFile[])
			]);
			if (seq !== receiptSeq) return;
			receipts = list;
			files = available.filter((f) => f.scopes.some((sc) => sc.type === 'matter'));
		} catch (err) {
			if (seq === receiptSeq) receiptError = parseApiError(err);
		}
	}

	async function attachReceipt(event: SubmitEvent, id: string) {
		event.preventDefault();
		if (!attachId) return;
		receiptError = '';
		try {
			const receipt = await financeApi.attachExpenseReceipt(tenantId, id, attachId);
			receipts = [...receipts, receipt];
			attachId = '';
		} catch (err) {
			receiptError = parseApiError(err);
		}
	}

	async function detachReceipt(id: string, documentId: string) {
		receiptError = '';
		try {
			await financeApi.detachExpenseReceipt(tenantId, id, documentId);
			receipts = receipts.filter((r) => r.document_id !== documentId);
		} catch (err) {
			receiptError = parseApiError(err);
		}
	}

	async function downloadReceipt(receipt: ExpenseReceipt) {
		receiptError = '';
		try {
			await api.downloadModuleFile(`/api/v1/tenants/${tenantId}/files/${receipt.document_id}/download`, receipt.file_name);
		} catch (err) {
			receiptError = parseApiError(err);
		}
	}

	function statusLabel(s: ExpenseStatus): string {
		return s.charAt(0) + s.slice(1).toLowerCase();
	}
</script>

<section class="mx-auto max-w-6xl px-4 py-6">
	<div class="mb-6 flex items-center justify-between">
		<h1 class="text-2xl font-semibold">Expenses</h1>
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
		<form class="mb-8 rounded-lg border p-6" onsubmit={submitCreate} aria-labelledby="exp-create-title">
			<div class="mb-4 flex items-center justify-between">
				<h2 id="exp-create-title" class="text-lg font-medium">New expense</h2>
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
					<Field.Label for="exp-date">Expense date</Field.Label>
					<Input id="exp-date" type="date" required bind:value={createDate} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="exp-merchant">Merchant</Field.Label>
					<Input id="exp-merchant" required bind:value={createMerchant} placeholder="Vendor name" />
				</Field.Field>
				<Field.Field>
					<Field.Label for="exp-description">Description (optional)</Field.Label>
					<Input id="exp-description" bind:value={createDescription} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="exp-amount">Amount</Field.Label>
					<Input id="exp-amount" inputmode="decimal" required bind:value={createAmount} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="exp-currency">Currency (optional)</Field.Label>
					<Input id="exp-currency" bind:value={createCurrency} placeholder="CAD" maxlength={3} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="exp-expense-account">Expense account ID</Field.Label>
					<Input id="exp-expense-account" required bind:value={createExpenseAccount} placeholder="UUID" />
				</Field.Field>
				<Field.Field>
					<Field.Label for="exp-payment-account">Payment account ID</Field.Label>
					<Input id="exp-payment-account" required bind:value={createPaymentAccount} placeholder="UUID" />
				</Field.Field>
				<Field.Field>
					<Field.Label for="exp-receipt">
						<input id="exp-receipt" type="checkbox" bind:checked={createRequiresReceipt} class="mr-1" />
						Requires receipt
					</Field.Label>
				</Field.Field>
			</div>

			<Button type="submit" disabled={createLoading}>
				{createLoading ? 'Saving…' : 'Create expense'}
			</Button>
		</form>
	{/if}

	{#if isLoading}
		<p class="text-muted-foreground">Loading…</p>
	{:else if expenses.length === 0}
		<p class="text-muted-foreground">No expenses yet.</p>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Number</Table.Head>
					<Table.Head>Date</Table.Head>
					<Table.Head>Merchant</Table.Head>
					<Table.Head>Amount</Table.Head>
					<Table.Head>Status</Table.Head>
					<Table.Head>Actions</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each expenses as exp (exp.id)}
					<Table.Row>
						<Table.Cell class="font-mono">{exp.expense_number}</Table.Cell>
						<Table.Cell>{exp.expense_date.slice(0, 10)}</Table.Cell>
						<Table.Cell>{exp.merchant}</Table.Cell>
						<Table.Cell class="tabular-nums">{new Decimal(exp.amount).toFixed(2)} {exp.currency}</Table.Cell>
						<Table.Cell>{statusLabel(exp.status)}</Table.Cell>
						<Table.Cell class="space-x-2">
							<Button size="sm" variant="outline" aria-expanded={receiptsFor === exp.id}
								onclick={() => toggleReceipts(exp.id)}
								aria-label="Receipts {exp.expense_number}">Receipts</Button>
							{#if canEdit}
								{#if exp.status === 'DRAFT' || exp.status === 'REJECTED'}
									<Button size="sm" variant="outline"
										onclick={() => doAction(exp.id, 'submit')}
										aria-label="Submit {exp.expense_number}">Submit</Button>
								{/if}
								{#if !canApprove && (exp.status === 'SUBMITTED' || exp.status === 'APPROVED')}
									<p class="text-sm text-muted-foreground">{approvalNeeded}</p>
								{/if}
								{#if exp.status === 'SUBMITTED' && canApprove}
									<Button size="sm" variant="outline"
										onclick={() => doAction(exp.id, 'approve')}
										aria-label="Approve {exp.expense_number}">Approve</Button>
									<Button size="sm" variant="outline"
										onclick={() => openAction(exp.id, 'reject')}
										aria-label="Reject {exp.expense_number}">Reject</Button>
								{/if}
								{#if exp.status === 'APPROVED' && canApprove}
									<Button size="sm"
										onclick={() => doAction(exp.id, 'post')}
										aria-label="Post {exp.expense_number}">Post</Button>
								{/if}
							{/if}
						</Table.Cell>
					</Table.Row>
					{#if receiptsFor === exp.id}
						<Table.Row>
							<Table.Cell colspan={6}>
								<section aria-label="Receipts for {exp.expense_number}" class="grid gap-2">
									{#if receiptError}
										<p class="text-sm text-destructive">{receiptError}</p>
									{/if}
									{#if receipts.length === 0}
										<p class="text-sm text-muted-foreground">No receipts attached.</p>
									{:else}
										<ul class="grid gap-1">
											{#each receipts as receipt (receipt.document_id)}
												<li class="flex items-center gap-2">
													<Button size="sm" variant="link" onclick={() => downloadReceipt(receipt)}
														aria-label="Download {receipt.file_name}">{receipt.file_name}</Button>
													{#if canEdit && exp.status !== 'POSTED'}
														<Button size="sm" variant="outline" onclick={() => detachReceipt(exp.id, receipt.document_id)}
															aria-label="Detach {receipt.file_name}">Detach</Button>
													{/if}
												</li>
											{/each}
										</ul>
									{/if}
									{#if canEdit}
										<form class="flex items-end gap-2" onsubmit={(e) => attachReceipt(e, exp.id)}>
											<Field.Field>
												<Field.Label for="receipt-doc-{exp.id}">Attach matter document</Field.Label>
												<NativeSelect.Root id="receipt-doc-{exp.id}" bind:value={attachId}>
													<NativeSelect.Option value="">Choose a document</NativeSelect.Option>
													{#each files.filter((f) => !receipts.some((r) => r.document_id === f.id)) as f (f.id)}
														<NativeSelect.Option value={f.id}>{f.file_name}</NativeSelect.Option>
													{/each}
												</NativeSelect.Root>
											</Field.Field>
											<Button type="submit" size="sm" disabled={!attachId}>Attach</Button>
										</form>
									{/if}
								</section>
							</Table.Cell>
						</Table.Row>
					{/if}
					{#if actionId === exp.id && actionType === 'reject'}
						<Table.Row>
							<Table.Cell colspan={6}>
								<form class="flex gap-2 items-end" onsubmit={(e) => { e.preventDefault(); doAction(exp.id, 'reject'); }}>
									<Field.Field>
										<Field.Label for="reject-reason-{exp.id}">Rejection reason</Field.Label>
										<Input id="reject-reason-{exp.id}" required bind:value={rejectReason} placeholder="Reason…" />
									</Field.Field>
									<Button type="submit" size="sm" variant="destructive">Confirm reject</Button>
									<Button type="button" size="sm" variant="outline" onclick={() => { actionId = ''; actionType = ''; }}>Cancel</Button>
								</form>
								{#if actionError}
									<p class="mt-1 text-sm text-destructive">{actionError}</p>
								{/if}
							</Table.Cell>
						</Table.Row>
					{/if}
				{/each}
			</Table.Body>
		</Table.Root>
	{/if}
</section>
