<script lang="ts">
	import { onMount } from 'svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
	import { canApproveFinance, canWriteFinance } from '../access.ts';
	import { bankingApi, type BankAccount } from './api.ts';
	import AccountBanking from './AccountBanking.svelte';
 import { Button } from '#lib/components/ui/button/index.ts';
 import { financeApi, type Account } from '../api.ts';

	let { tenant }: { tenant: string } = $props();
	let accounts = $state<BankAccount[]>([]);
	let accountId = $state('');
	let account = $derived(accounts.find((item) => item.id === accountId));
	let loading = $state(true);
	let error = $state('');
	let writable = $derived(canWriteFinance($tenantRole, $writableModules));
	let approvable = $derived(canApproveFinance($tenantRole, $writableModules));
 let adding = $state(false);
 let saving = $state(false);
 let name = $state('');
 let number = $state('');
 let currency = $state('');
 let gl = $state('');
 let ledger = $state<Account[]>([]);
 let ledgerError = $state('');
 let saveError = $state('');

 async function add() {
  adding = true;
  ledgerError = '';
  saveError = '';
  try {
   ledger = (await financeApi.listAccounts(tenant)).filter((value) => value.is_active && value.account_type === 'ASSET');
  } catch {
   ledgerError = m.financeBanking_noLedgerOptions();
  }
 }

 async function save(event: SubmitEvent) {
  event.preventDefault();
  if (!writable || saving || !name.trim() || !number.trim()) return;
  saving = true;
  saveError = '';
  try {
   const row = await bankingApi.createAccount(tenant, {
    name: name.trim(), account_number: number.trim(), currency: currency.trim().toUpperCase(),
    ...(gl ? { gl_account_id: gl } : {})
   });
   accounts = [...accounts, row];
   accountId = row.id;
   name = number = currency = gl = '';
   adding = false;
  } catch (err) {
   saveError = parseApiError(err);
  } finally {
   saving = false;
  }
 }

	onMount(async () => {
		try {
			if (!tenant) return;
			accounts = (await bankingApi.accounts(tenant)) ?? [];
			accountId = (accounts.find((item) => item.is_active) ?? accounts[0])?.id ?? '';
		} catch (err) {
			error = parseApiError(err);
		} finally {
			loading = false;
		}
	});
</script>

<section class="mx-auto max-w-6xl space-y-5 px-4 py-6">
	<div class="flex flex-wrap items-center justify-between gap-3">
  <h1 class="text-2xl font-semibold">{m.financeBanking_title()}</h1>
  {#if writable && tenant && !loading && !error && !adding}
   <Button variant="outline" onclick={add}>{m.financeBanking_addAccount()}</Button>
  {/if}
 </div>
 {#if adding && writable}
  <form class="grid gap-3 rounded-lg border p-4 sm:grid-cols-2" onsubmit={save} aria-label={m.financeBanking_addAccount()}>
   {#if saveError}<p role="alert" class="text-destructive sm:col-span-2">{saveError}</p>{/if}
   <label class="grid gap-1 text-sm">{m.financeBanking_accountName()}
    <input class="rounded-md border bg-background px-3 py-2" bind:value={name} maxlength={100} required disabled={saving} />
   </label>
   <label class="grid gap-1 text-sm">{m.financeBanking_accountNumber()}
    <input class="rounded-md border bg-background px-3 py-2" bind:value={number} maxlength={50} required disabled={saving} />
   </label>
   <label class="grid gap-1 text-sm">{m.financeBanking_currency()}
    <input class="rounded-md border bg-background px-3 py-2" bind:value={currency} maxlength={3} pattern={'[A-Za-z]{3}'} disabled={saving} />
   </label>
   <label class="grid gap-1 text-sm">{m.financeBanking_ledgerAccount()}
    <select class="rounded-md border bg-background px-3 py-2" bind:value={gl} disabled={saving} aria-label={m.financeBanking_ledgerAccount()}>
     <option value="">{m.financeBanking_choose()}</option>
     {#each ledger as item (item.id)}
      <option value={item.id}>{item.code} · {item.name}</option>
     {/each}
    </select>
   </label>
   {#if ledgerError}<p role="status" class="text-sm sm:col-span-2">{ledgerError}</p>{/if}
   <div class="flex gap-2 sm:col-span-2">
    <Button type="submit" disabled={saving}>{m.financeBanking_createAccount()}</Button>
    <Button variant="outline" disabled={saving} onclick={() => { adding = false; }}>{m.financeBanking_cancel()}</Button>
   </div>
  </form>
 {/if}
	{#if loading}
		<p role="status">{m.financeBanking_loading()}</p>
	{:else if error}
		<p role="alert" class="text-destructive">{error}</p>
	{:else if accounts.length === 0}
		<p>{m.financeBanking_noAccounts()}</p>
	{:else}
		<label class="grid max-w-sm gap-1 text-sm font-medium">
			{m.financeBanking_account()}
			<select class="rounded-md border bg-background px-3 py-2" bind:value={accountId} aria-label={m.financeBanking_account()}>
				{#each accounts as option (option.id)}
					<option value={option.id}>{option.name} · {option.currency}</option>
				{/each}
			</select>
		</label>
		{#if account}
			{#key account.id}
				<AccountBanking {tenant} {account} {writable} {approvable} />
			{/key}
		{/if}
	{/if}
</section>
