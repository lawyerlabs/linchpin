<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import Decimal from 'decimal.js';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
	import { journalProposalHandoff } from '#lib/stores/journalProposal.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { approvalNeeded, canApproveFinance, canWriteFinance, parseAmount } from '../access.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { financeApi, type Account, type JournalEntry, type JournalEntryInput } from '../api.ts';

	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let entries = $state<JournalEntry[]>([]);
	let accounts = $state<Account[]>([]);
	let error = $state('');
	let isLoading = $state(true);
	// Server checks every write. Expired receipts are readable, so hide controls unless the module is writable.
	let canEdit = $derived(canWriteFinance($tenantRole, $writableModules));
	let canApprove = $derived(canApproveFinance($tenantRole, $writableModules));

	let entryDate = $state(new Date().toISOString().slice(0, 10));
	let description = $state('');
	let reference = $state('');
	let fromAssistant = $state(false);
	let saving = $state(false);
	let lineAccount = $state<string[]>(['', '']);
	let lineDebit = $state<string[]>(['', '']);
	let lineCredit = $state<string[]>(['', '']);

	// Reason for the post or void on each entry, kept per row so one action cannot use another's text.
	let actionReason = $state<Record<string, string>>({});

	// Each load gets a sequence number; a response for an older request or tenant is dropped.
	let loadSeq = 0;
	async function load() {
		const seq = ++loadSeq;
		const tenant = tenantId;
		if (!tenant) return;
		isLoading = true;
		try {
			const [nextEntries, nextAccounts] = await Promise.all([
				financeApi.listJournalEntries(tenant),
				financeApi.listAccounts(tenant)
			]);
			if (seq !== loadSeq) return;
			entries = nextEntries;
			accounts = nextAccounts;
			error = '';
		} catch (err) {
			if (seq === loadSeq) error = parseApiError(err);
		} finally {
			if (seq === loadSeq) isLoading = false;
		}
	}

	// Drop the previous tenant's rows synchronously; late responses for it are ignored by the seq guard.
	// Depends only on tenantId; state reads and writes inside are untracked so the effect cannot loop.
	$effect(() => {
		tenantId;
		untrack(() => {
			// A tenant switch drops the previous tenant's rows, draft lines, reasons and error so nothing carries over.
			accounts = [];
			entries = [];
			resetForm();
			actionReason = {};
			error = '';
			load();
		});
	});

	$effect(() => {
		const handoff = $journalProposalHandoff;
		if (!handoff) return;
		if (handoff.tenantID !== tenantId || !canEdit) {
			journalProposalHandoff.set(null);
			return;
		}
		if (isLoading) return;
		const proposal = handoff.proposal;
		description = proposal.description;
		reference = proposal.reference;
		if (proposal.entry_date) entryDate = proposal.entry_date;
		lineAccount = proposal.lines.map((line) => accounts.find((account) => account.code === line.account_code)?.id ?? '');
		lineDebit = proposal.lines.map((line) => String(line.debit));
		lineCredit = proposal.lines.map((line) => String(line.credit));
		fromAssistant = true;
		journalProposalHandoff.set(null);
	});

	// Debits and credits are compared as Decimal, never as floats.
	// Invalid amounts are reported by the form, not thrown during render.
	let totals = $derived.by(() => {
		let debit = new Decimal(0);
		let credit = new Decimal(0);
		let invalid = false;
		lineDebit.forEach((v, i) => {
			const d = parseAmount(v);
			const c = parseAmount(lineCredit[i] ?? '');
			if (d === null || c === null) invalid = true;
			else {
				debit = debit.plus(d);
				credit = credit.plus(c);
			}
		});
		return { debit, credit, invalid, balanced: !invalid && debit.equals(credit) && debit.greaterThan(0) };
	});

	function resetForm() {
		fromAssistant = false;
		entryDate = new Date().toISOString().slice(0, 10);
		description = '';
		reference = '';
		lineAccount = ['', ''];
		lineDebit = ['', ''];
		lineCredit = ['', ''];
	}

	function removeLine(index: number) {
		lineAccount = lineAccount.filter((_, i) => i !== index);
		lineDebit = lineDebit.filter((_, i) => i !== index);
		lineCredit = lineCredit.filter((_, i) => i !== index);
	}

	function addLine() {
		lineAccount = [...lineAccount, ''];
		lineDebit = [...lineDebit, ''];
		lineCredit = [...lineCredit, ''];
	}

	async function create(event: SubmitEvent) {
		event.preventDefault();
		if (saving || !canEdit) return;
		if (totals.invalid) {
			error = 'Amounts must be plain non-negative numbers, such as 100 or 12.50.';
			return;
		}
		if (!totals.balanced) {
			error = 'Debits and credits must balance and be greater than zero.';
			return;
		}
		const input: JournalEntryInput = {
			entry_date: entryDate,
			description,
			reference,
			lines: lineAccount.map((account_id, i) => ({
				account_id,
				debit_amount: lineDebit[i] || '0',
				credit_amount: lineCredit[i] || '0'
			}))
		};
		const tenant = tenantId;
		saving = true;
		try {
			await financeApi.createJournalEntry(tenant, input);
			if (tenant !== tenantId) return;
			if (fromAssistant) resetForm();
			else {
				description = '';
				reference = '';
				lineAccount = ['', ''];
				lineDebit = ['', ''];
				lineCredit = ['', ''];
			}
			await load();
		} catch (err) {
			if (tenant === tenantId) error = parseApiError(err);
		} finally {
			saving = false;
		}
	}

	async function post(entry: JournalEntry) {
		const reason = (actionReason[entry.id] ?? '').trim();
		if (!reason) {
			error = 'A reason is required to post this entry.';
			return;
		}
		try {
			await financeApi.postJournalEntry(tenantId, entry.id, reason);
			actionReason[entry.id] = '';
			await load();
		} catch (err) {
			error = parseApiError(err);
		}
	}

	async function void_(entry: JournalEntry) {
		const reason = (actionReason[entry.id] ?? '').trim();
		if (!reason) {
			error = 'A reason is required to void this entry.';
			return;
		}
		try {
			await financeApi.voidJournalEntry(tenantId, entry.id, reason);
			actionReason[entry.id] = '';
			await load();
		} catch (err) {
			error = parseApiError(err);
		}
	}
</script>

<section class="mx-auto max-w-6xl px-4 py-6">
	<h1 class="mb-6 text-2xl font-semibold">Journal</h1>

	{#if error}
		<Alert.Root variant="destructive" class="mb-6">
			<Alert.Description>{error}</Alert.Description>
		</Alert.Root>
	{/if}

	{#if canEdit}
		<form class="mb-8 space-y-4" onsubmit={create} aria-labelledby="journal-form-title">
			<h2 id="journal-form-title" class="text-lg font-medium">{fromAssistant ? m.assist_journalProposal() : 'New journal entry'}</h2>
			{#if fromAssistant}<p class="text-sm text-muted-foreground">{m.assist_journalReviewHelp()}</p>{/if}
			<div class="grid gap-4 sm:grid-cols-3">
				<Field.Field>
					<Field.Label for="entry-date">Date</Field.Label>
					<Input id="entry-date" type="date" required bind:value={entryDate} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="entry-description">Description</Field.Label>
					<Input id="entry-description" required bind:value={description} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="entry-reference">Reference</Field.Label>
					<Input id="entry-reference" bind:value={reference} />
				</Field.Field>
			</div>
			{#each lineAccount as _, i (i)}
				<div class="grid gap-4 sm:grid-cols-4">
					<Field.Field>
						<Field.Label for={`line-account-${i}`}>Account for line {i + 1}</Field.Label>
						<NativeSelect.Root id={`line-account-${i}`} required bind:value={lineAccount[i]}>
							<NativeSelect.Option value="">Choose an account</NativeSelect.Option>
							{#each accounts as account (account.id)}
								<NativeSelect.Option value={account.id}>{account.code} {account.name}</NativeSelect.Option>
							{/each}
						</NativeSelect.Root>
					</Field.Field>
					<Field.Field>
						<Field.Label for={`line-debit-${i}`}>Debit</Field.Label>
						<Input id={`line-debit-${i}`} inputmode="decimal" bind:value={lineDebit[i]} />
					</Field.Field>
					<Field.Field>
						<Field.Label for={`line-credit-${i}`}>Credit</Field.Label>
						<Input id={`line-credit-${i}`} inputmode="decimal" bind:value={lineCredit[i]} />
					</Field.Field>
					{#if fromAssistant && lineAccount.length > 2}
						<Button type="button" variant="ghost" class="self-end" onclick={() => removeLine(i)}>
							{m.assist_journalRemoveLine({ line: i + 1 })}
						</Button>
					{/if}
				</div>
			{/each}
			<p role="status">Debits {totals.debit.toFixed(2)}, credits {totals.credit.toFixed(2)}{totals.balanced ? '' : ' (not balanced)'}</p>
			<div class="flex gap-2">
				<Button type="button" variant="outline" onclick={addLine}>Add line</Button>
				<Button type="submit" disabled={saving}>{fromAssistant ? m.assist_journalSaveDraft() : 'Save entry'}</Button>
				{#if fromAssistant}
					<Button type="button" variant="ghost" disabled={saving} onclick={resetForm}>{m.common_cancel()}</Button>
				{/if}
			</div>
		</form>
	{/if}

	{#if isLoading}
		<p role="status">Loading journal…</p>
	{:else if entries.length === 0}
		<p>No journal entries yet.</p>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Number</Table.Head>
					<Table.Head>Date</Table.Head>
					<Table.Head>Description</Table.Head>
					<Table.Head>Status</Table.Head>
					{#if canEdit}<Table.Head>Action</Table.Head>{/if}
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each entries as entry (entry.id)}
					<Table.Row>
						<Table.Cell>{entry.entry_number}</Table.Cell>
						<Table.Cell>{entry.entry_date.slice(0, 10)}</Table.Cell>
						<Table.Cell>{entry.description}</Table.Cell>
						<Table.Cell>{entry.status}</Table.Cell>
						{#if canEdit}
							<Table.Cell>
								{#if !canApprove && (entry.status === 'DRAFT' || entry.status === 'POSTED')}
									<p class="text-sm text-muted-foreground">{approvalNeeded}</p>
								{:else if entry.status === 'DRAFT'}
									<Field.Field>
										<Field.Label for={`reason-${entry.id}`}>Reason</Field.Label>
										<Input id={`reason-${entry.id}`} bind:value={actionReason[entry.id]} />
									</Field.Field>
									<Button size="sm" variant="outline" onclick={() => post(entry)}>Post {entry.entry_number}</Button>
								{:else if entry.status === 'POSTED'}
									<Field.Field>
										<Field.Label for={`reason-${entry.id}`}>Reason</Field.Label>
										<Input id={`reason-${entry.id}`} bind:value={actionReason[entry.id]} />
									</Field.Field>
									<Button size="sm" variant="outline" onclick={() => void_(entry)}>Void {entry.entry_number}</Button>
								{/if}
							</Table.Cell>
						{/if}
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	{/if}
</section>
