<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { financeApi, type TrialBalance } from '../api.ts';

	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let asOfDate = $state(new Date().toISOString().slice(0, 10));
	let report = $state<TrialBalance | null>(null);
	let error = $state('');
	let isLoading = $state(false);

	// Sequence guard: only the newest request may write state, so a late response for an old tenant or date is dropped.
	let runSeq = 0;
	async function run(event?: SubmitEvent) {
		event?.preventDefault();
		const seq = ++runSeq;
		const tenant = tenantId;
		const asOf = asOfDate;
		if (!tenant) return;
		isLoading = true;
		try {
			const next = await financeApi.trialBalance(tenant, asOf);
			if (seq !== runSeq) return;
			report = next;
			error = '';
		} catch (err) {
			if (seq !== runSeq) return;
			report = null;
			error = parseApiError(err);
		} finally {
			if (seq === runSeq) isLoading = false;
		}
	}

	// Depends only on tenantId; reads inside run() are untracked so state writes cannot re-trigger it.
	$effect(() => {
		tenantId;
		untrack(() => {
			report = null;
			run();
		});
	});
</script>

<section class="mx-auto max-w-5xl px-4 py-6">
	<h1 class="mb-6 text-2xl font-semibold">Trial balance</h1>

	<form class="mb-6 flex items-end gap-4" onsubmit={run}>
		<Field.Field>
			<Field.Label for="as-of-date">As of</Field.Label>
			<Input id="as-of-date" type="date" required bind:value={asOfDate} />
		</Field.Field>
		<Button type="submit" disabled={isLoading}>Run report</Button>
	</form>

	{#if error}
		<Alert.Root variant="destructive" class="mb-6">
			<Alert.Description>{error}</Alert.Description>
		</Alert.Root>
	{/if}

	{#if isLoading}
		<p role="status">Running report…</p>
	{:else if report}
		{#if !report.is_balanced}
			<Alert.Root variant="destructive" class="mb-6">
				<Alert.Description>Debits and credits do not balance as of {report.as_of_date.slice(0, 10)}.</Alert.Description>
			</Alert.Root>
		{/if}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Code</Table.Head>
					<Table.Head>Account</Table.Head>
					<Table.Head>Debit</Table.Head>
					<Table.Head>Credit</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each report.accounts as row (row.account_id)}
					<Table.Row>
						<Table.Cell>{row.account_code}</Table.Cell>
						<Table.Cell>{row.account_name}</Table.Cell>
						<Table.Cell>{row.debit_balance.toFixed(2)}</Table.Cell>
						<Table.Cell>{row.credit_balance.toFixed(2)}</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
			<Table.Footer>
				<Table.Row>
					<Table.Cell colspan={2}>Total</Table.Cell>
					<Table.Cell>{report.total_debits.toFixed(2)}</Table.Cell>
					<Table.Cell>{report.total_credits.toFixed(2)}</Table.Cell>
				</Table.Row>
			</Table.Footer>
		</Table.Root>
	{/if}
</section>
