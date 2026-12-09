<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import Decimal from 'decimal.js';
	import { m } from '#lib/paraglide/messages.js';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { bankingApi, type BankAccount, type Reconciliation } from './api.ts';
	import { approvalNeeded } from '../access.ts';

	let { tenant, account, writable, approvable = false, revision, oncomplete }: {
		tenant: string; account: BankAccount; writable: boolean; approvable?: boolean; revision: number; oncomplete: () => Promise<void>;
	} = $props();

	let entries = $state<Reconciliation[]>([]);
	let open = $derived(entries.find(({ status }) => status === 'IN_PROGRESS'));
	let last = $derived(entries.find(({ status }) => status === 'COMPLETED'));
	let editing = $state(false);
	let statementDate = $state('');
	let opening = $state('');
	let closing = $state('');
	let statement = $state<Reconciliation>();
	let proof = $derived(statement?.statement_proof);
	let outstanding = $state<string[]>([]);
	let busy = $state(false);
	let loading = $state(true);
	let previewing = $state(false);
	let error = $state('');
	let notice = $state('');
	let seq = 0;

	let activityDifference = $derived(proof && statement
		? new Decimal(statement.closing_balance).minus(statement.opening_balance).minus(proof.activity)
		: undefined);
	let ledgerDifference = $derived(proof && statement
		? proof.outstanding_lines.filter((line) => outstanding.includes(line.id))
			.reduce((remaining, line) => remaining.minus(line.amount), new Decimal(proof.ledger_balance).minus(statement.closing_balance))
		: undefined);
	let unresolved = $derived(proof?.transactions.filter((item) => item.status !== 'MATCHED').length ?? 0);
	let canComplete = $derived(!!proof && activityDifference?.isZero() && ledgerDifference?.isZero() && unresolved === 0);

	function money(value: string | Decimal) {
		return `${account.currency} ${new Decimal(value).toFixed(2)}`;
	}

	async function refresh() {
		entries = (await bankingApi.reconciliations(tenant, account.id)) ?? [];
		if (last && opening === '') opening = String(last.closing_balance);
	}

	onMount(async () => {
		try {
			await refresh();
		} catch (err) {
			error = parseApiError(err);
		} finally {
			loading = false;
		}
	});

	$effect(() => {
		revision;
		untrack(() => {
			seq++;
			statement = undefined;
			outstanding = [];
			previewing = false;
		});
	});

	async function preview(id: string) {
		const current = ++seq;
		previewing = true;
		error = '';
		statement = undefined;
		outstanding = [];
		try {
			const data = await bankingApi.previewReconciliation(tenant, id);
			if (seq === current) statement = data;
		} catch (err) {
			if (seq === current) error = parseApiError(err);
		} finally {
			if (seq === current) previewing = false;
		}
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (!writable || busy || !account.gl_account_id) return;
		busy = true;
		error = '';
		notice = '';
		try {
			const input = {
				bank_account_id: account.id, statement_date: statementDate, opening_balance: opening.trim(), closing_balance: closing.trim()
			};
			const row = editing && open ? await bankingApi.editReconciliation(tenant, open.id, input)
				: await bankingApi.createReconciliation(tenant, input);
			entries = [row, ...entries.filter((item) => item.id !== row.id)];
			editing = false;
			await preview(row.id);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			busy = false;
		}
	}

	async function complete() {
		if (!statement || !writable || !approvable || busy || !canComplete) return;
		busy = true;
		error = '';
		notice = '';
		try {
			const row = await bankingApi.completeReconciliation(tenant, statement.id, outstanding);
			entries = entries.map((entry) => entry.id === row.id ? row : entry);
			statement = undefined;
			outstanding = [];
			statementDate = '';
			opening = String(row.closing_balance);
			closing = '';
			notice = m.financeBanking_completed();
			await oncomplete();
		} catch (err) {
			error = parseApiError(err);
		} finally {
			busy = false;
		}
	}
</script>

<section aria-labelledby="reconcile-title" class="space-y-3 rounded-lg border p-4">
	<h2 id="reconcile-title" class="font-semibold">{m.financeBanking_reconcile()}</h2>
	{#if error}<p role="alert" class="text-destructive">{error}</p>{/if}
	{#if notice}<p role="status">{notice}</p>{/if}
	{#if loading}
		<p role="status">{m.financeBanking_loading()}</p>
	{:else if open && !editing}
		<div class="flex flex-wrap items-center gap-3">
			<p class="text-sm">{m.financeBanking_draft({ date: open.statement_date.slice(0, 10) })}</p>
			<Button variant="outline" onclick={() => preview(open.id)} disabled={previewing || busy}>{m.financeBanking_previewProof()}</Button>
			{#if writable}
				<Button variant="outline" disabled={busy || previewing} onclick={() => {
					statementDate = open.statement_date.slice(0, 10);
					opening = String(open.opening_balance);
					closing = String(open.closing_balance);
					statement = undefined;
					editing = true;
				}}>{m.financeBanking_editDraft()}</Button>
			{/if}
		</div>
	{:else if writable && account.is_active}
		{#if account.gl_account_id}
			<form class="flex flex-wrap items-end gap-3" onsubmit={save}>
				<label class="grid gap-1 text-sm">{m.financeBanking_statementDate()}
					<input type="date" class="rounded-md border bg-background px-3 py-2" bind:value={statementDate} required disabled={busy} />
				</label>
				<label class="grid gap-1 text-sm">{m.financeBanking_opening()}
					<input inputmode="decimal" pattern="-?[0-9]+([.][0-9]+)?" class="rounded-md border bg-background px-3 py-2" bind:value={opening} required disabled={busy} />
				</label>
				<label class="grid gap-1 text-sm">{m.financeBanking_closing()}
					<input inputmode="decimal" pattern="-?[0-9]+([.][0-9]+)?" class="rounded-md border bg-background px-3 py-2" bind:value={closing} required disabled={busy} />
				</label>
				<Button type="submit" disabled={busy}>{editing ? m.common_save() : m.financeBanking_start()}</Button>
				{#if editing}<Button type="button" variant="outline" disabled={busy} onclick={() => (editing = false)}>{m.financeBanking_cancel()}</Button>{/if}
			</form>
		{:else}
			<p class="text-sm">{m.financeBanking_noGL()}</p>
		{/if}
	{/if}
	{#if previewing}<p role="status">{m.financeBanking_loading()}</p>{/if}
	{#if proof && activityDifference && ledgerDifference}
		<dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm tabular-nums">
			<dt>{m.financeBanking_activity()}</dt><dd>{money(proof.activity)}</dd>
			<dt>{m.financeBanking_ledgerBalance()}</dt><dd>{money(proof.ledger_balance)}</dd>
			<dt>{m.financeBanking_activityDifference()}</dt><dd>{money(activityDifference)}</dd>
			<dt>{m.financeBanking_ledgerDifference()}</dt><dd>{money(ledgerDifference)}</dd>
		</dl>
		{#if unresolved}
			<p class="text-sm">{m.financeBanking_unresolved({ count: unresolved })}</p>
		{/if}
		{#if proof.outstanding_lines.length}
			<fieldset class="space-y-1" disabled={!writable || busy}>
				<legend class="mb-1 font-medium">{m.financeBanking_outstanding()}</legend>
				{#each proof.outstanding_lines as line (line.id)}
					<label class="flex items-center gap-2 text-sm">
						<input type="checkbox" bind:group={outstanding} value={line.id} />
						{line.entry_number} · {line.entry_date.slice(0, 10)} · {money(line.amount)} · {line.description}
					</label>
				{/each}
			</fieldset>
		{/if}
		{#if writable && approvable}
			<Button onclick={complete} disabled={busy || !canComplete}>{m.financeBanking_complete()}</Button>
		{:else if writable}
			<p class="text-sm text-muted-foreground">{approvalNeeded}</p>
		{/if}
	{/if}
	{#if last}
		<p class="text-sm text-muted-foreground">{m.financeBanking_lastCompleted({ date: last.statement_date.slice(0, 10), amount: money(last.closing_balance) })}</p>
	{/if}
</section>
