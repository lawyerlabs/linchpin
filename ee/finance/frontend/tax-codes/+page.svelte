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
	import {
		financeApi,
		type TaxCode,
		type TaxCodeCreateInput,
		type TaxCodeUpdateInput,
		type TaxCodeKind,
		type TaxCodeAppliesTo
	} from '../api.ts';

	const kinds: TaxCodeKind[] = ['TAXABLE', 'ZERO_RATED', 'EXEMPT', 'OUT_OF_SCOPE'];
	const appliesToOptions: TaxCodeAppliesTo[] = ['SALES', 'PURCHASE', 'BOTH'];

	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let taxCodes = $state<TaxCode[]>([]);
	let error = $state('');
	let isLoading = $state(true);
	let editingId = $state<string | null>(null);
	let canEdit = $derived(canWriteFinance($tenantRole, $writableModules));

	// Create form
	let createForm = $state<TaxCodeCreateInput>({
		code: '',
		name: '',
		kind: 'TAXABLE',
		rate: '',
		applies_to: 'BOTH',
		itc_percent: ''
	});

	// Edit form (fields that can change post-creation)
	let editForm = $state<TaxCodeUpdateInput & { currentRate: string }>({
		name: '',
		rate: '',
		rate_effective_from: '',
		applies_to: 'BOTH',
		itc_percent: '',
		is_active: true,
		currentRate: ''
	});

	let loadSeq = 0;
	async function load() {
		const seq = ++loadSeq;
		const tenant = tenantId;
		if (!tenant) return;
		isLoading = true;
		try {
			const next = await financeApi.listTaxCodes(tenant, true);
			if (seq !== loadSeq) return;
			taxCodes = next;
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
			taxCodes = [];
			editingId = null;
			resetCreate();
			error = '';
			load();
		});
	});

	function resetCreate() {
		createForm = { code: '', name: '', kind: 'TAXABLE', rate: '', applies_to: 'BOTH', itc_percent: '' };
	}

	function startEdit(tc: TaxCode) {
		editingId = tc.id;
		editForm = {
			name: tc.name,
			rate: tc.rate.toString(),
			rate_effective_from: '',
			applies_to: tc.applies_to,
			itc_percent: tc.itc_percent.toString(),
			is_active: tc.is_active,
			currentRate: tc.rate.toString()
		};
	}

	function cancelEdit() {
		editingId = null;
	}

	async function create(event: SubmitEvent) {
		event.preventDefault();
		error = '';
		try {
			const input: TaxCodeCreateInput = {
				...createForm,
				itc_percent: createForm.itc_percent || undefined
			};
			await financeApi.createTaxCode(tenantId, input);
			resetCreate();
			await load();
		} catch (err) {
			error = parseApiError(err);
		}
	}

	async function update(event: SubmitEvent) {
		event.preventDefault();
		if (!editingId) return;
		error = '';
		try {
			const rateChanged = editForm.rate !== editForm.currentRate;
			const input: TaxCodeUpdateInput = {
				name: editForm.name,
				applies_to: editForm.applies_to,
				itc_percent: editForm.itc_percent || undefined,
				is_active: editForm.is_active,
				...(rateChanged
					? { rate: editForm.rate, rate_effective_from: editForm.rate_effective_from || undefined }
					: {})
			};
			await financeApi.updateTaxCode(tenantId, editingId, input);
			editingId = null;
			await load();
		} catch (err) {
			error = parseApiError(err);
		}
	}

	let rateChanged = $derived(editingId !== null && editForm.rate !== editForm.currentRate);
</script>

<section class="mx-auto max-w-5xl px-4 py-6">
	<h1 class="mb-6 text-2xl font-semibold">Tax codes</h1>

	{#if error}
		<Alert.Root variant="destructive" class="mb-6">
			<Alert.Description>{error}</Alert.Description>
		</Alert.Root>
	{/if}

	{#if canEdit && !editingId}
		<form class="mb-8 grid gap-4 sm:grid-cols-2" onsubmit={create} aria-labelledby="tc-create-title">
			<h2 id="tc-create-title" class="text-lg font-medium sm:col-span-2">New tax code</h2>
			<Field.Field>
				<Field.Label for="tc-code">Code</Field.Label>
				<Input id="tc-code" required bind:value={createForm.code} />
			</Field.Field>
			<Field.Field>
				<Field.Label for="tc-name">Name</Field.Label>
				<Input id="tc-name" required bind:value={createForm.name} />
			</Field.Field>
			<Field.Field>
				<Field.Label for="tc-kind">Kind</Field.Label>
				<NativeSelect.Root id="tc-kind" bind:value={createForm.kind}>
					{#each kinds as k (k)}
						<NativeSelect.Option value={k}>{k}</NativeSelect.Option>
					{/each}
				</NativeSelect.Root>
			</Field.Field>
			<Field.Field>
				<Field.Label for="tc-rate">Rate (%)</Field.Label>
				<Input id="tc-rate" inputmode="decimal" bind:value={createForm.rate}
					placeholder={createForm.kind === 'TAXABLE' ? 'e.g. 13' : '0'} />
			</Field.Field>
			<Field.Field>
				<Field.Label for="tc-applies">Applies to</Field.Label>
				<NativeSelect.Root id="tc-applies" bind:value={createForm.applies_to}>
					{#each appliesToOptions as opt (opt)}
						<NativeSelect.Option value={opt}>{opt}</NativeSelect.Option>
					{/each}
				</NativeSelect.Root>
			</Field.Field>
			<Field.Field>
				<Field.Label for="tc-itc">ITC % (optional)</Field.Label>
				<Input id="tc-itc" inputmode="decimal" bind:value={createForm.itc_percent} placeholder="0" />
			</Field.Field>
			<div class="sm:col-span-2">
				<Button type="submit">Add tax code</Button>
			</div>
		</form>
	{/if}

	{#if editingId}
		<form class="mb-8 grid gap-4 sm:grid-cols-2" onsubmit={update} aria-labelledby="tc-edit-title">
			<h2 id="tc-edit-title" class="text-lg font-medium sm:col-span-2">Edit tax code</h2>
			<Field.Field>
				<Field.Label for="tc-edit-name">Name</Field.Label>
				<Input id="tc-edit-name" required bind:value={editForm.name} />
			</Field.Field>
			<Field.Field>
				<Field.Label for="tc-edit-rate">Rate (%)</Field.Label>
				<Input id="tc-edit-rate" inputmode="decimal" bind:value={editForm.rate} />
			</Field.Field>
			{#if rateChanged}
				<Field.Field>
					<Field.Label for="tc-edit-effective">New rate effective from (YYYY-MM-DD)</Field.Label>
					<Input id="tc-edit-effective" type="date" bind:value={editForm.rate_effective_from}
						aria-describedby="tc-edit-effective-hint" />
					<p id="tc-edit-effective-hint" class="text-sm text-muted-foreground mt-1">
						Documents before this date keep the old rate.
					</p>
				</Field.Field>
			{/if}
			<Field.Field>
				<Field.Label for="tc-edit-applies">Applies to</Field.Label>
				<NativeSelect.Root id="tc-edit-applies" bind:value={editForm.applies_to}>
					{#each appliesToOptions as opt (opt)}
						<NativeSelect.Option value={opt}>{opt}</NativeSelect.Option>
					{/each}
				</NativeSelect.Root>
			</Field.Field>
			<Field.Field>
				<Field.Label for="tc-edit-itc">ITC %</Field.Label>
				<Input id="tc-edit-itc" inputmode="decimal" bind:value={editForm.itc_percent} />
			</Field.Field>
			<div class="flex items-center gap-2 sm:col-span-2">
				<input id="tc-edit-active" type="checkbox" bind:checked={editForm.is_active} />
				<label for="tc-edit-active">Active</label>
			</div>
			<div class="flex gap-2 sm:col-span-2">
				<Button type="submit">Save tax code</Button>
				<Button type="button" variant="outline" onclick={cancelEdit}>Cancel</Button>
			</div>
		</form>
	{/if}

	{#if isLoading}
		<p role="status">Loading tax codes…</p>
	{:else if taxCodes.length === 0}
		<p>No tax codes yet.</p>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Code</Table.Head>
					<Table.Head>Name</Table.Head>
					<Table.Head>Kind</Table.Head>
					<Table.Head>Rate</Table.Head>
					<Table.Head>Applies to</Table.Head>
					<Table.Head>Status</Table.Head>
					{#if canEdit}<Table.Head><span class="sr-only">Actions</span></Table.Head>{/if}
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each taxCodes as tc (tc.id)}
					<Table.Row>
						<Table.Cell>{tc.code}</Table.Cell>
						<Table.Cell>{tc.name}</Table.Cell>
						<Table.Cell>{tc.kind}</Table.Cell>
						<Table.Cell>{tc.rate.toString()}%</Table.Cell>
						<Table.Cell>{tc.applies_to}</Table.Cell>
						<Table.Cell>{tc.is_active ? 'Active' : 'Inactive'}</Table.Cell>
						{#if canEdit}
							<Table.Cell>
								{#if !tc.is_system}
									<Button size="sm" variant="outline" onclick={() => startEdit(tc)}>Edit {tc.code}</Button>
								{/if}
							</Table.Cell>
						{/if}
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	{/if}
</section>
