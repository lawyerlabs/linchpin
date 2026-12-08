<script lang="ts">
	import { page } from '$app/state';
	import Decimal from 'decimal.js';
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
	import { financeApi, type FixedAsset, type CreateAssetInput } from '../api.ts';

	// --- State ---
	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let assets = $state<FixedAsset[]>([]);
	let error = $state('');
	let isLoading = $state(true);
	let canEdit = $derived(canWriteFinance($tenantRole, $writableModules));
	let showCreateForm = $state(false);

	// Create form
	let createName = $state('');
	let createDate = $state(new Date().toISOString().slice(0, 10));
	let createCost = $state('');
	let createLife = $state('60');
	let createMethod = $state('STRAIGHT_LINE');
	let createError = $state('');
	let createLoading = $state(false);

	// --- Load ---
	$effect(() => {
		if (!tenantId) return;
		isLoading = true;
		financeApi
			.listAssets(tenantId)
			.then((data) => {
				assets = data;
			})
			.catch((e) => {
				error = parseApiError(e);
			})
			.finally(() => {
				isLoading = false;
			});
	});

	// --- Handlers ---
	async function handleCreate() {
		createError = '';
		createLoading = true;
		try {
			const input: CreateAssetInput = {
				name: createName.trim(),
				purchase_date: createDate,
				purchase_cost: createCost,
				useful_life_months: parseInt(createLife, 10) || 60,
				depreciation_method: createMethod as CreateAssetInput['depreciation_method']
			};
			const created = await financeApi.createAsset(tenantId, input);
			assets = [created, ...assets];
			showCreateForm = false;
			createName = '';
			createDate = new Date().toISOString().slice(0, 10);
			createCost = '';
			createLife = '60';
			createMethod = 'STRAIGHT_LINE';
		} catch (e) {
			createError = parseApiError(e);
		} finally {
			createLoading = false;
		}
	}

	async function handleActivate(id: string) {
		error = '';
		try {
			const updated = await financeApi.activateAsset(tenantId, id);
			assets = assets.map((a) => (a.id === id ? updated : a));
		} catch (e) {
			error = parseApiError(e);
		}
	}

	function formatCurrency(v: Decimal | string): string {
		const d = v instanceof Decimal ? v : new Decimal(v);
		return d.toFixed(2);
	}
</script>

<div class="space-y-6 p-4">
	<div class="flex items-center justify-between">
		<h1 class="text-xl font-semibold">Fixed Assets</h1>
		{#if canEdit}
			<Button onclick={() => (showCreateForm = !showCreateForm)}>
				{showCreateForm ? 'Cancel' : 'Add Asset'}
			</Button>
		{/if}
	</div>

	{#if error}
		<Alert.Root variant="destructive">
			<Alert.Description>{error}</Alert.Description>
		</Alert.Root>
	{/if}

	{#if showCreateForm}
		<form
			class="rounded border p-4 space-y-4"
			onsubmit={(e) => {
				e.preventDefault();
				handleCreate();
			}}
		>
			<h2 class="font-medium">New Asset</h2>
			{#if createError}
				<Alert.Root variant="destructive">
					<Alert.Description>{createError}</Alert.Description>
				</Alert.Root>
			{/if}

			<Field.Field>
				<Field.Label for="asset-name">Name</Field.Label>
				<Input id="asset-name" bind:value={createName} placeholder="e.g. Office Laptop" required />
			</Field.Field>

			<Field.Field>
				<Field.Label for="asset-date">Purchase Date</Field.Label>
				<Input id="asset-date" type="date" bind:value={createDate} required />
			</Field.Field>

			<Field.Field>
				<Field.Label for="asset-cost">Purchase Cost</Field.Label>
				<Input id="asset-cost" bind:value={createCost} placeholder="1000.00" required />
			</Field.Field>

			<Field.Field>
				<Field.Label for="asset-life">Useful Life (months)</Field.Label>
				<Input id="asset-life" type="number" min="1" bind:value={createLife} />
			</Field.Field>

			<Field.Field>
				<Field.Label for="asset-method">Depreciation Method</Field.Label>
				<NativeSelect.Root id="asset-method" bind:value={createMethod}>
					<NativeSelect.Option value="STRAIGHT_LINE">Straight line</NativeSelect.Option>
					<NativeSelect.Option value="DECLINING_BALANCE">Declining balance</NativeSelect.Option>
				</NativeSelect.Root>
			</Field.Field>

			<Button type="submit" disabled={createLoading}>
				{createLoading ? 'Saving…' : 'Create'}
			</Button>
		</form>
	{/if}

	{#if isLoading}
		<p class="text-sm text-muted-foreground">Loading…</p>
	{:else if assets.length === 0}
		<p class="text-sm text-muted-foreground">No fixed assets yet.</p>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Number</Table.Head>
					<Table.Head>Name</Table.Head>
					<Table.Head>Status</Table.Head>
					<Table.Head>Purchase Date</Table.Head>
					<Table.Head>Cost</Table.Head>
					<Table.Head>Book Value</Table.Head>
					{#if canEdit}
						<Table.Head></Table.Head>
					{/if}
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each assets as asset (asset.id)}
					<Table.Row>
						<Table.Cell>{asset.asset_number}</Table.Cell>
						<Table.Cell>{asset.name}</Table.Cell>
						<Table.Cell>{asset.status}</Table.Cell>
						<Table.Cell>{asset.purchase_date.slice(0, 10)}</Table.Cell>
						<Table.Cell>{formatCurrency(asset.purchase_cost)}</Table.Cell>
						<Table.Cell>{formatCurrency(asset.book_value)}</Table.Cell>
						{#if canEdit}
							<Table.Cell>
								{#if asset.status === 'DRAFT'}
									<Button
										variant="outline"
										size="sm"
										onclick={() => handleActivate(asset.id)}
									>
										Activate
									</Button>
								{/if}
							</Table.Cell>
						{/if}
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	{/if}
</div>
