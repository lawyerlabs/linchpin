<script lang="ts">
	import { onMount } from 'svelte';
	import Decimal from 'decimal.js';
	import { m } from '#lib/paraglide/messages.js';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { financeApi, type Account } from '../api.ts';
	import { bankingApi, type BankAccount, type ImportResult, type PaymentSuggestion, type Transaction } from './api.ts';
	import Reconcile from './Reconcile.svelte';

	let { tenant, account, writable, approvable = false }: {
		tenant: string; account: BankAccount; writable: boolean; approvable?: boolean;
	} = $props();

	let canWrite = $derived(writable && account.is_active);
	let rows = $state<Transaction[]>([]);
	let codes = $state<Account[]>([]);
	let selected = $state<string[]>([]);
	let glAccount = $state('');
	let file = $state<File | undefined>();
	let result = $state<ImportResult | undefined>();
	let active = $state<Transaction | undefined>();
	let suggestions = $state<PaymentSuggestion[]>([]);
	let undo = $state<Transaction>();
 let undoReason = $state('');
	let matchPayment = $state('');
	let journal = $state('');
		let pending = $state(false);
	let matchLoading = $state(false);
	let loading = $state(true);
	let error = $state('');
	let matchError = $state('');
	let notice = $state('');
	let revision = $state(0);
	let matchSequence = 0;

	function amount(value: string) {
		return `${account.currency} ${new Decimal(value).toFixed(2)}`;
	}

	function status(value: Transaction['status']) {
		switch (value) {
			case 'MATCHED': return m.financeBanking_matched();
			case 'RECONCILED': return m.financeBanking_reconciled();
			case 'EXCLUDED': return m.financeBanking_excluded();
			default: return m.financeBanking_unmatched();
		}
	}

	async function loadRows() {
		rows = (await bankingApi.transactions(tenant, account.id)) ?? [];
		const eligible = new Set(rows.filter((row) => row.status === 'UNMATCHED').map((row) => row.id));
		selected = selected.filter((id) => eligible.has(id));
		revision++;
	}

	onMount(async () => {
		try {
			await loadRows();
		} catch (err) {
			error = parseApiError(err);
		} finally {
			loading = false;
		}
	});

	let codesLoaded = false;
	$effect(() => {
		if (canWrite && !codesLoaded) {
			codesLoaded = true;
			financeApi.listAccounts(tenant).then((loaded) => {
				codes = loaded.filter((code) => code.is_active && code.id !== account.gl_account_id);
			}).catch((err: unknown) => { error = parseApiError(err); });
		}
	});

	async function operate(work: () => Promise<void>) {
		if (!canWrite || pending) return;
		pending = true;
		error = '';
		notice = '';
		try {
			await work();
		} catch (err) {
			error = parseApiError(err);
		} finally {
			pending = false;
		}
	}

	function selectFile(event: Event) {
		file = (event.currentTarget as HTMLInputElement).files?.[0];
		result = undefined;
		error = '';
		notice = '';
	}

	let readyToImport = $derived(result && !result.committed && !(result.row_errors?.length) && result.transactions_imported > 0);
	function statement(preview: boolean) {
		const source = file;
		if (!source || (!preview && !readyToImport)) return;
		return operate(async () => {
			if (preview) result = undefined;
			const response = await bankingApi.statement(tenant, account.id, source, preview);
			result = response;
			if (response.committed) {
				notice = m.financeBanking_imported({ count: response.transactions_imported });
				await loadRows();
			}
		});
	}

	function categorize(event: SubmitEvent) {
		event.preventDefault();
		if (!selected.length || !glAccount) return;
		return operate(async () => {
			await bankingApi.categorize(tenant, account.id, selected, glAccount);
			selected = [];
			closeMatch();
			await loadRows();
			notice = m.financeBanking_categorized();
		});
	}

	function closeMatch() {
		matchSequence++;
		active = undefined;
		matchLoading = false;
	}

 async function openMatch(row: Transaction) {
  const seq = ++matchSequence;
  active = row;
  undo = undefined;
  matchPayment = journal = '';
  suggestions = [];
  matchError = '';
  matchLoading = true;
  try {
   const data = await bankingApi.suggestions(tenant, row.id);
   if (seq === matchSequence) suggestions = data ?? [];
  } catch {
   if (seq === matchSequence) matchError = m.financeBanking_suggestionsError();
  } finally {
   if (seq === matchSequence) matchLoading = false;
  }
 }

 function match(event: SubmitEvent, method: 'payment' | 'journal') {
  event.preventDefault();
  const id = active?.id;
  const value = (method === 'payment' ? matchPayment : journal).trim();
  if (!id || !value) return;
  return operate(async () => {
   if (method === 'payment') await bankingApi.matchPayment(tenant, id, value);
   else await bankingApi.matchJournal(tenant, id, value);
   closeMatch();
   await loadRows();
   notice = m.financeBanking_matchSaved();
  });
 }

 function beginUndo(row: Transaction) {
  closeMatch();
  undo = row;
  undoReason = '';
 }

 function undoMatch(event: SubmitEvent) {
  event.preventDefault();
  const activeUndo = undo;
  const reason = undoReason.trim();
  if (!activeUndo || (!activeUndo.matched_payment_id && !reason)) return;
  return operate(async () => {
   if (activeUndo.matched_payment_id) await bankingApi.unlinkPayment(tenant, activeUndo.id);
   else if (activeUndo.journal_entry_id) {
    const source = await bankingApi.journalSource(tenant, activeUndo.journal_entry_id);
    if (source.source_type === 'BANK_TRANSACTION')
     await bankingApi.uncategorize(tenant, activeUndo.id, reason);
    else await bankingApi.unlinkJournal(tenant, activeUndo.id, reason);
   }
   undo = undefined;
   await loadRows();
   notice = m.financeBanking_matchRemoved();
  });
 }

</script>

{#if error}<p role="alert" class="rounded-md border border-destructive/40 p-3 text-destructive">{error}</p>{/if}
{#if notice}<p role="status" class="text-sm">{notice}</p>{/if}
{#if canWrite}
	<section aria-labelledby="statement-title" class="space-y-3 rounded-lg border p-4">
		<h2 id="statement-title" class="font-semibold">{m.financeBanking_import()}</h2>
		<label class="grid max-w-lg gap-1 text-sm">
			{m.financeBanking_file()}
			<input type="file" accept=".csv,.ofx,.qfx,.xml" onchange={selectFile} disabled={pending} class="rounded-md border p-2" />
		</label>
		<div class="flex flex-wrap gap-2">
			<Button variant="outline" disabled={!file || pending} onclick={() => statement(true)}>{m.financeBanking_preview()}</Button>
			{#if readyToImport}
				<Button disabled={pending} onclick={() => statement(false)}>{m.financeBanking_applyImport()}</Button>
			{/if}
		</div>
		{#if result}
			<p class="text-sm">{m.financeBanking_importCounts({ rows: result.transactions_imported, duplicates: result.duplicates_skipped })}</p>
			{#if result.row_errors?.length}
				<ul class="list-disc pl-5 text-sm text-destructive">
					{#each result.row_errors as item (item.row)}
						<li>{m.financeBanking_importError({ row: item.row, message: item.message })}</li>
					{/each}
				</ul>
			{/if}
			{#if result.preview?.length}
				<div class="max-h-72 overflow-auto rounded-md border">
					<table class="w-full text-left text-sm">
						<caption class="sr-only">{m.financeBanking_preview()}</caption>
						<thead class="bg-muted"><tr>
							<th scope="col" class="p-2">{m.financeBanking_row()}</th><th scope="col">{m.financeBanking_date()}</th>
							<th scope="col">{m.financeBanking_description()}</th><th scope="col">{m.financeBanking_amount()}</th>
							<th scope="col">{m.financeBanking_status()}</th>
						</tr></thead>
						<tbody>
							{#each result.preview as row (row.row)}
								<tr class="border-t"><td class="p-2">{row.row}</td><td>{row.date}</td><td>{row.description ?? ''}</td>
									<td class="tabular-nums">{row.amount}</td>
									<td>{row.outcome === 'NEW' ? m.financeBanking_new() : row.outcome === 'DUPLICATE' ? m.financeBanking_duplicate() : m.financeBanking_invalid()}</td></tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
			{#if result.preview_truncated}<p class="text-sm text-muted-foreground">{m.financeBanking_previewLimit()}</p>{/if}
		{/if}
	</section>
{/if}

<section aria-labelledby="transaction-title" class="space-y-3">
	<h2 id="transaction-title" class="font-semibold">{m.financeBanking_transactions()}</h2>
	{#if loading}
		<p role="status">{m.financeBanking_loading()}</p>
	{:else if rows.length === 0}
		<p>{m.financeBanking_noTransactions()}</p>
	{:else}
		{#if canWrite && selected.length > 0}
			<form class="flex flex-wrap items-end gap-2" onsubmit={categorize}>
				<label class="grid gap-1 text-sm">{m.financeBanking_category()}
					<select class="rounded-md border bg-background px-3 py-2" bind:value={glAccount} aria-label={m.financeBanking_category()} required disabled={pending}>
						<option value="">{m.financeBanking_choose()}</option>
						{#each codes as code (code.id)}
							<option value={code.id}>{code.code} · {code.name}</option>
						{/each}
					</select>
				</label>
				<Button type="submit" disabled={pending || !glAccount}>{m.financeBanking_categorize({ count: selected.length })}</Button>
			</form>
		{/if}
		<div class="overflow-auto rounded-md border">
			<table class="w-full text-left text-sm">
				<caption class="sr-only">{m.financeBanking_transactions()}</caption>
				<thead class="bg-muted"><tr>
					{#if canWrite}<th scope="col" class="p-2"><span class="sr-only">{m.financeBanking_select()}</span></th>{/if}
					<th scope="col" class="p-2">{m.financeBanking_date()}</th><th scope="col">{m.financeBanking_description()}</th>
					<th scope="col" class="text-right">{m.financeBanking_amount()}</th><th scope="col" class="px-3">{m.financeBanking_status()}</th>
					{#if canWrite}<th scope="col"><span class="sr-only">{m.financeBanking_actions()}</span></th>{/if}
				</tr></thead>
				<tbody>
					{#each rows as row (row.id)}
						<tr class="border-t" class:bg-muted={active?.id === row.id}>
							{#if canWrite}<td class="p-2">
								{#if row.status === 'UNMATCHED'}
									<input type="checkbox" bind:group={selected} value={row.id} disabled={pending}
										aria-label={m.financeBanking_selectRow({ label: row.description || row.reference || row.transaction_date.slice(0, 10) })} />
								{/if}
							</td>{/if}
							<td class="p-2 whitespace-nowrap">{row.transaction_date.slice(0,10)}</td>
							<td>{row.description || row.reference || '—'}</td>
							<td class="text-right whitespace-nowrap tabular-nums">{amount(row.amount)}</td>
							<td class="px-3">{status(row.status)}</td>
							{#if canWrite}<td class="p-1 text-right">
								{#if row.status === 'UNMATCHED'}
									<Button size="sm" variant="outline" disabled={pending} onclick={() => openMatch(row)}>{m.financeBanking_match()}</Button>
        {:else if row.status === 'MATCHED' && (row.matched_payment_id || row.journal_entry_id)}
         <Button size="sm" variant="outline" disabled={pending} onclick={() => beginUndo(row)}>{m.financeBanking_undo()}</Button>
								{/if}
							</td>{/if}
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</section>

{#if active && canWrite}
	<section aria-labelledby="match-title" class="space-y-3 rounded-lg border p-4">
		<div class="flex items-center justify-between gap-2">
			<h2 id="match-title" class="font-semibold">{m.financeBanking_matchRow({ label: active.description || active.reference || active.transaction_date.slice(0,10) })}</h2>
			<Button variant="outline" disabled={pending} onclick={closeMatch}>{m.financeBanking_close()}</Button>
		</div>
		{#if matchLoading}<p role="status">{m.financeBanking_loading()}</p>{/if}
		{#if matchError}<p role="status">{matchError}</p>{/if}
		<form class="flex flex-wrap items-end gap-2" onsubmit={(event) => match(event, 'payment')}>
			<label class="grid gap-1 text-sm">{m.financeBanking_payment()}
				<select class="rounded-md border bg-background px-3 py-2" bind:value={matchPayment} aria-label={m.financeBanking_payment()} disabled={pending || matchLoading} required>
					<option value="">{suggestions.length ? m.financeBanking_choose() : m.financeBanking_noPayments()}</option>
					{#each suggestions as item (item.payment_id)}
						<option value={item.payment_id}>{item.payment_number} · {amount(item.amount)}{item.contact_name ? ' · ' + item.contact_name : ''} · {item.match_reason}</option>
					{/each}
				</select>
			</label>
			<Button type="submit" disabled={pending || !matchPayment}>{m.financeBanking_matchPayment()}</Button>
		</form>
		<form class="flex flex-wrap items-end gap-2" onsubmit={(event) => match(event, 'journal')}>
			<label class="grid gap-1 text-sm">{m.financeBanking_journalNumber()}
				<input class="rounded-md border bg-background px-3 py-2" bind:value={journal} disabled={pending} required />
			</label>
			<Button type="submit" disabled={pending || !journal.trim()}>{m.financeBanking_matchJournal()}</Button>
		</form>

	</section>
{/if}

{#if undo && canWrite}
 <form class="space-y-3 rounded-lg border p-4" aria-label={m.financeBanking_undo()} onsubmit={undoMatch}>
  <p>{m.financeBanking_removeRow({ label: undo.description || undo.reference || undo.transaction_date.slice(0,10) })}</p>
  {#if !undo.matched_payment_id}
   <label class="grid max-w-sm gap-1 text-sm">
    {m.financeBanking_undoReason()}
    <input class="rounded-md border bg-background px-3 py-2" bind:value={undoReason} required disabled={pending} />
   </label>
  {/if}
  <div class="flex gap-2">
   <Button type="submit" variant="destructive" disabled={pending || (!undo.matched_payment_id && !undoReason.trim())}>{m.financeBanking_undo()}</Button>
   <Button variant="outline" disabled={pending} onclick={() => { undo = undefined; }}>{m.financeBanking_cancel()}</Button>
  </div>
 </form>
{/if}

<Reconcile {tenant} {account} {writable} {approvable} {revision} oncomplete={loadRows} />
