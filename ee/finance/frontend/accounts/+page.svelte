<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
	import { canWriteFinance } from '../access.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { financeApi, type Account, type AccountInput, type AccountType, type TaxCode, type TaxCodeDefaults } from '../api.ts';

	const types: AccountType[] = ['ASSET', 'LIABILITY', 'EQUITY', 'REVENUE', 'EXPENSE'];
	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let accounts = $state<Account[]>([]);
	let taxCodes = $state<TaxCode[]>([]);
	let error = $state('');
	let isLoading = $state(true);
	let editingId = $state<string | null>(null);
	let form = $state<AccountInput>({ code: '', name: '', account_type: 'ASSET' });
	let defaults = $state<TaxCodeDefaults['accounts']>({});
	let editTaxCodeId = $state('');
	let originalTaxCodeId = '';
	// Server checks every write. Expired receipts are readable, so hide controls unless the module is writable.
	let canEdit = $derived(canWriteFinance($tenantRole, $writableModules));

	// Each load gets a sequence number; a response for an older request or tenant is dropped.
	let loadSeq = 0;
	async function load() {
		const seq = ++loadSeq;
		const tenant = tenantId;
		if (!tenant) return;
		isLoading = true;
		try {
			const [next, codes, tcDefaults] = await Promise.all([
				financeApi.listAccounts(tenant),
				financeApi.listTaxCodes(tenant),
				financeApi.getTaxCodeDefaults(tenant)
			]);
			if (seq !== loadSeq) return;
			accounts = next;
			taxCodes = codes;
			defaults = tcDefaults.accounts ?? {};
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
			// A tenant switch drops the previous tenant's rows, selected account and draft, so a save cannot target it.
			accounts = [];
			taxCodes = [];
			defaults = {};
			editingId = null;
			form = { code: '', name: '', account_type: 'ASSET' };
			editTaxCodeId = '';
			error = '';
			load();
		});
	});

	function startEdit(account: Account) {
		editingId = account.id;
		form = { code: account.code, name: account.name, account_type: account.account_type, description: account.description ?? '' };
		originalTaxCodeId = editTaxCodeId = defaults[account.id] ?? '';
	}

	function reset() {
		editingId = null;
		form = { code: '', name: '', account_type: 'ASSET' };
		editTaxCodeId = '';
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		try {
			if (editingId) {
				await financeApi.updateAccount(tenantId, editingId, form);
				if (editTaxCodeId !== originalTaxCodeId) {
					await financeApi.setAccountTaxCode(tenantId, editingId, editTaxCodeId || null);
				}
			} else {
				await financeApi.createAccount(tenantId, form);
			}
			reset();
			await load();
		} catch (err) {
			error = parseApiError(err);
		}
	}

	async function remove(account: Account) {
		try {
			await financeApi.deleteAccount(tenantId, account.id);
			await load();
		} catch (err) {
			error = parseApiError(err);
		}
	}
</script>

<section class="mx-auto max-w-5xl px-4 py-6">
	<h1 class="mb-6 text-2xl font-semibold">Chart of accounts</h1>

	{#if error}
		<Alert.Root variant="destructive" class="mb-6">
			<Alert.Description>{error}</Alert.Description>
		</Alert.Root>
	{/if}

	{#if canEdit}
		<form class="mb-8 grid gap-4 sm:grid-cols-2" onsubmit={save} aria-labelledby="account-form-title">
			<h2 id="account-form-title" class="text-lg font-medium sm:col-span-2">{editingId ? 'Edit account' : 'New account'}</h2>
			<Field.Field>
				<Field.Label for="account-code">Code</Field.Label>
				<Input id="account-code" required bind:value={form.code} />
			</Field.Field>
			<Field.Field>
				<Field.Label for="account-name">Name</Field.Label>
				<Input id="account-name" required bind:value={form.name} />
			</Field.Field>
			<Field.Field>
				<Field.Label for="account-type">Type</Field.Label>
				<NativeSelect.Root id="account-type" bind:value={form.account_type}>
					{#each types as type (type)}
						<NativeSelect.Option value={type}>{type}</NativeSelect.Option>
					{/each}
				</NativeSelect.Root>
			</Field.Field>
			{#if editingId}
				<Field.Field>
					<Field.Label for="account-tax-code">Default tax code</Field.Label>
					<NativeSelect.Root id="account-tax-code" bind:value={editTaxCodeId}>
						<NativeSelect.Option value="">None</NativeSelect.Option>
						{#each taxCodes.filter((tc) => tc.is_active) as tc (tc.id)}
							<NativeSelect.Option value={tc.id}>{tc.code} — {tc.name}</NativeSelect.Option>
						{/each}
					</NativeSelect.Root>
				</Field.Field>
			{/if}
			<div class="flex items-end gap-2">
				<Button type="submit">{editingId ? 'Save account' : 'Add account'}</Button>
				{#if editingId}<Button type="button" variant="outline" onclick={reset}>Cancel</Button>{/if}
			</div>
		</form>
	{/if}

	{#if isLoading}
		<p role="status">Loading accounts…</p>
	{:else if accounts.length === 0}
		<p>No accounts yet.</p>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Code</Table.Head>
					<Table.Head>Name</Table.Head>
					<Table.Head>Type</Table.Head>
					<Table.Head>Status</Table.Head>
					{#if canEdit}<Table.Head><span class="sr-only">Actions</span></Table.Head>{/if}
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each accounts as account (account.id)}
					<Table.Row>
						<Table.Cell>{account.code}</Table.Cell>
						<Table.Cell>{account.name}</Table.Cell>
						<Table.Cell>{account.account_type}</Table.Cell>
						<Table.Cell>{account.is_active ? 'Active' : 'Inactive'}</Table.Cell>
						{#if canEdit}
							<Table.Cell>
								{#if !account.is_system}
									<Button size="sm" variant="outline" onclick={() => startEdit(account)}>Edit {account.code}</Button>
									<Button size="sm" variant="outline" onclick={() => remove(account)}>Delete {account.code}</Button>
								{/if}
							</Table.Cell>
						{/if}
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	{/if}
</section>
