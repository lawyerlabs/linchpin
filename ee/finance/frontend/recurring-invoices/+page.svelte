<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
	import { canWriteFinance } from '../access.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { financeApi, type RecurringInvoice, type RecurringGenerationResult } from '../api.ts';

	// --- State ---
	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let items = $state<RecurringInvoice[]>([]);
	let error = $state('');
	let isLoading = $state(true);
	let canEdit = $derived(canWriteFinance($tenantRole, $writableModules));

	// Per-row action state: one operation open at a time.
	let actionId = $state('');
	let actionError = $state('');
	let actionLoading = $state(false);
	let lastResult = $state<RecurringGenerationResult | null>(null);

	// --- Load ---
	let loadSeq = 0;
	async function load() {
		const seq = ++loadSeq;
		const tenant = tenantId;
		if (!tenant) return;
		isLoading = true;
		try {
			const next = await financeApi.listRecurring(tenant);
			if (seq !== loadSeq) return;
			items = next;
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
			items = [];
			actionId = '';
			actionError = '';
			lastResult = null;
			load();
		});
	});

	// --- Actions ---
	async function pause(id: string) {
		if (!canEdit) return;
		actionId = id;
		actionLoading = true;
		actionError = '';
		try {
			await financeApi.pauseRecurring(tenantId, id);
			await load();
		} catch (err) {
			actionError = parseApiError(err);
		} finally {
			actionLoading = false;
			actionId = '';
		}
	}

	async function resume(id: string) {
		if (!canEdit) return;
		actionId = id;
		actionLoading = true;
		actionError = '';
		try {
			await financeApi.resumeRecurring(tenantId, id);
			await load();
		} catch (err) {
			actionError = parseApiError(err);
		} finally {
			actionLoading = false;
			actionId = '';
		}
	}

	async function generate(id: string) {
		if (!canEdit) return;
		actionId = id;
		actionLoading = true;
		actionError = '';
		lastResult = null;
		try {
			const result = await financeApi.generateRecurring(tenantId, id);
			lastResult = result;
			await load();
		} catch (err) {
			actionError = parseApiError(err);
		} finally {
			actionLoading = false;
			actionId = '';
		}
	}

	function freqLabel(f: string) {
		return { WEEKLY: 'Weekly', BIWEEKLY: 'Bi-weekly', MONTHLY: 'Monthly', QUARTERLY: 'Quarterly', YEARLY: 'Yearly' }[f] ?? f;
	}
</script>

<section class="mx-auto max-w-6xl px-4 py-6">
	<div class="mb-6 flex items-center justify-between">
		<h1 class="text-2xl font-semibold">Recurring invoices</h1>
	</div>

	{#if error}
		<Alert.Root variant="destructive" class="mb-6">
			<Alert.Description>{error}</Alert.Description>
		</Alert.Root>
	{/if}

	{#if lastResult}
		<Alert.Root class="mb-6">
			<Alert.Description>
				{#if lastResult.status === 'generated'}
					Generated invoice {lastResult.generated_invoice_number}.
				{:else}
					Generation status: {lastResult.status}{lastResult.error ? ' — ' + lastResult.error : ''}.
				{/if}
			</Alert.Description>
		</Alert.Root>
	{/if}

	{#if actionError}
		<Alert.Root variant="destructive" class="mb-6">
			<Alert.Description>{actionError}</Alert.Description>
		</Alert.Root>
	{/if}

	{#if isLoading}
		<p role="status">Loading…</p>
	{:else if items.length === 0}
		<p>No recurring invoice templates found.</p>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Name</Table.Head>
					<Table.Head>Contact</Table.Head>
					<Table.Head>Frequency</Table.Head>
					<Table.Head>Next date</Table.Head>
					<Table.Head>Generated</Table.Head>
					<Table.Head>Status</Table.Head>
					<Table.Head><span class="sr-only">Actions</span></Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each items as ri (ri.id)}
					<Table.Row>
						<Table.Cell>{ri.name}</Table.Cell>
						<Table.Cell>{ri.contact_name || ri.contact_id}</Table.Cell>
						<Table.Cell>{freqLabel(ri.frequency)}</Table.Cell>
						<Table.Cell>{ri.next_generation_date.slice(0, 10)}</Table.Cell>
						<Table.Cell>{ri.generated_count}</Table.Cell>
						<Table.Cell>{ri.is_active ? 'Active' : 'Paused'}</Table.Cell>
						<Table.Cell>
							{#if canEdit}
								<div class="flex gap-2">
									<Button
										variant="outline"
										size="sm"
										disabled={actionLoading && actionId === ri.id}
										aria-label={`Generate invoice for ${ri.name}`}
										onclick={() => generate(ri.id)}
									>
										Generate
									</Button>
									{#if ri.is_active}
										<Button
											variant="outline"
											size="sm"
											disabled={actionLoading && actionId === ri.id}
											aria-label={`Pause ${ri.name}`}
											onclick={() => pause(ri.id)}
										>
											Pause
										</Button>
									{:else}
										<Button
											variant="outline"
											size="sm"
											disabled={actionLoading && actionId === ri.id}
											aria-label={`Resume ${ri.name}`}
											onclick={() => resume(ri.id)}
										>
											Resume
										</Button>
									{/if}
								</div>
							{/if}
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	{/if}
</section>
