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
		type Quote,
		type QuoteStatus,
		type CreateQuoteInput,
		type QuoteLineInput,
		type TaxCode
	} from '../api.ts';
	import { api } from '#lib/api.ts';
	import type { Contact } from '#lib/api.ts';

	// --- state ---
	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let role = $derived($tenantRole);
	let modules = $derived($writableModules);
	let canWrite = $derived(canWriteFinance(role, modules));

	let quotes = $state<Quote[]>([]);
	let contacts = $state<Contact[]>([]);
	let taxCodes = $state<TaxCode[]>([]);
	let error = $state('');
	let loading = $state(true);

	let showForm = $state(false);
	let submitting = $state(false);
	let formError = $state('');

	// form fields
	let fContactId = $state('');
	let fQuoteDate = $state('');
	let fValidUntil = $state('');
	let fNotes = $state('');
	let fLines = $state<QuoteLineInput[]>([{ description: '', quantity: '1', unit_price: '0', tax_code: 'HST13' }]);

	$effect(() => {
		tenantId;
		untrack(() => {
			quotes = [];
			contacts = [];
			taxCodes = [];
			loading = true;
			Promise.all([
				financeApi.listQuotes(tenantId),
				api.listContacts(tenantId),
				financeApi.listTaxCodes(tenantId)
			])
				.then(([q, c, t]) => {
					quotes = q;
					contacts = c;
					taxCodes = t;
				})
				.catch((e) => (error = parseApiError(e)))
				.finally(() => (loading = false));
		});
	});

	function resetForm() {
		fContactId = '';
		fQuoteDate = '';
		fValidUntil = '';
		fNotes = '';
		fLines = [{ description: '', quantity: '1', unit_price: '0', tax_code: 'HST13' }];
		formError = '';
	}

	function addLine() {
		fLines = [...fLines, { description: '', quantity: '1', unit_price: '0', tax_code: 'HST13' }];
	}

	function removeLine(i: number) {
		fLines = fLines.filter((_, idx) => idx !== i);
	}

	async function submit() {
		formError = '';
		submitting = true;
		try {
			const input: CreateQuoteInput = {
				contact_id: fContactId,
				quote_date: fQuoteDate || undefined,
				valid_until: fValidUntil || undefined,
				notes: fNotes || undefined,
				lines: fLines.map((l) => ({
					description: l.description,
					quantity: l.quantity,
					unit_price: l.unit_price,
					tax_code: l.tax_code
				}))
			};
			const q = await financeApi.createQuote(tenantId, input);
			quotes = [q, ...quotes];
			showForm = false;
			resetForm();
		} catch (e) {
			formError = parseApiError(e);
		} finally {
			submitting = false;
		}
	}

	async function action(id: string, act: string) {
		error = '';
		try {
			let updated: Quote;
			if (act === 'send') updated = await financeApi.sendQuote(tenantId, id);
			else if (act === 'accept') updated = await financeApi.acceptQuote(tenantId, id);
			else if (act === 'reject') updated = await financeApi.rejectQuote(tenantId, id);
			else return;
			quotes = quotes.map((q) => (q.id === id ? updated : q));
		} catch (e) {
			error = parseApiError(e);
		}
	}

	async function convert(id: string) {
		error = '';
		try {
			const result = await financeApi.convertQuote(tenantId, id);
			quotes = quotes.map((q) => (q.id === id ? result.quote : q));
		} catch (e) {
			error = parseApiError(e);
		}
	}

	const statusLabel: Record<QuoteStatus, string> = {
		DRAFT: 'Draft',
		SENT: 'Sent',
		ACCEPTED: 'Accepted',
		REJECTED: 'Rejected',
		EXPIRED: 'Expired',
		CONVERTED: 'Converted'
	};

	function contactName(id: string) {
		return contacts.find((c) => c.id === id)?.name ?? id;
	}
</script>

<div class="space-y-4 p-4">
	<div class="flex items-center justify-between">
		<h1 class="text-xl font-semibold">Quotes</h1>
		{#if canWrite}
			<Button onclick={() => { showForm = !showForm; if (!showForm) resetForm(); }}>
				{showForm ? 'Cancel' : 'New quote'}
			</Button>
		{/if}
	</div>

	{#if error}
		<Alert.Root variant="destructive">
			<Alert.Description>{error}</Alert.Description>
		</Alert.Root>
	{/if}

	{#if showForm}
		<div class="rounded border p-4 space-y-3">
			<h2 class="font-medium">New quote</h2>
			{#if formError}
				<Alert.Root variant="destructive">
					<Alert.Description>{formError}</Alert.Description>
				</Alert.Root>
			{/if}
			<Field.Field>
				<Field.Label for="q-contact">Contact</Field.Label>
				<NativeSelect.Root id="q-contact" bind:value={fContactId}>
					<NativeSelect.Option value="">Select contact…</NativeSelect.Option>
					{#each contacts as c (c.id)}
						<NativeSelect.Option value={c.id}>{c.name}</NativeSelect.Option>
					{/each}
				</NativeSelect.Root>
			</Field.Field>
			<Field.Field>
				<Field.Label for="q-date">Quote date</Field.Label>
				<Input id="q-date" type="date" bind:value={fQuoteDate} />
			</Field.Field>
			<Field.Field>
				<Field.Label for="q-valid">Valid until</Field.Label>
				<Input id="q-valid" type="date" bind:value={fValidUntil} />
			</Field.Field>
			<Field.Field>
				<Field.Label for="q-notes">Notes</Field.Label>
				<Input id="q-notes" bind:value={fNotes} />
			</Field.Field>

			<div class="space-y-2">
				<div class="font-medium text-sm">Lines</div>
				{#each fLines as line, i}
					<div class="flex gap-2 items-end">
						<Field.Field class="flex-1">
							{#if i === 0}<Field.Label for={`q-line-desc-${i}`}>Description</Field.Label>{/if}
							<Input id={`q-line-desc-${i}`} aria-label={`Description, line ${i + 1}`} placeholder="Description" bind:value={line.description} />
						</Field.Field>
						<Field.Field class="w-20">
							{#if i === 0}<Field.Label for={`q-line-qty-${i}`}>Qty</Field.Label>{/if}
							<Input id={`q-line-qty-${i}`} aria-label={`Qty, line ${i + 1}`} placeholder="1" bind:value={line.quantity} />
						</Field.Field>
						<Field.Field class="w-28">
							{#if i === 0}<Field.Label for={`q-line-price-${i}`}>Unit price</Field.Label>{/if}
							<Input id={`q-line-price-${i}`} aria-label={`Unit price, line ${i + 1}`} placeholder="0.00" bind:value={line.unit_price} />
						</Field.Field>
						<Field.Field class="w-28">
							{#if i === 0}<Field.Label for={`q-line-tax-${i}`}>Tax code</Field.Label>{/if}
							<NativeSelect.Root id={`q-line-tax-${i}`} aria-label={`Tax code, line ${i + 1}`} bind:value={line.tax_code}>
								{#each taxCodes as tc (tc.code)}
									<NativeSelect.Option value={tc.code}>{tc.code}</NativeSelect.Option>
								{/each}
							</NativeSelect.Root>
						</Field.Field>
						{#if fLines.length > 1}
							<Button variant="outline" size="sm" onclick={() => removeLine(i)}>✕</Button>
						{/if}
					</div>
				{/each}
				<Button variant="outline" size="sm" onclick={addLine}>+ Add line</Button>
			</div>

			<Button onclick={submit} disabled={submitting}>
				{submitting ? 'Saving…' : 'Create quote'}
			</Button>
		</div>
	{/if}

	{#if loading}
		<p class="text-muted-foreground text-sm">Loading…</p>
	{:else if quotes.length === 0}
		<p class="text-muted-foreground text-sm">No quotes yet.</p>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Number</Table.Head>
					<Table.Head>Contact</Table.Head>
					<Table.Head>Date</Table.Head>
					<Table.Head>Status</Table.Head>
					<Table.Head class="text-right">Total</Table.Head>
					{#if canWrite}<Table.Head>Actions</Table.Head>{/if}
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each quotes as q}
					<Table.Row>
						<Table.Cell class="font-mono">{q.quote_number}</Table.Cell>
						<Table.Cell>{contactName(q.contact_id)}</Table.Cell>
						<Table.Cell>{q.quote_date?.slice(0, 10)}</Table.Cell>
						<Table.Cell>{statusLabel[q.status] ?? q.status}</Table.Cell>
						<Table.Cell class="text-right">{q.currency} {q.total.toString()}</Table.Cell>
						{#if canWrite}
							<Table.Cell class="space-x-1">
								{#if q.status === 'DRAFT'}
									<Button size="sm" variant="outline" onclick={() => action(q.id, 'send')}>Send</Button>
									<Button size="sm" variant="outline" onclick={() => action(q.id, 'reject')}>Reject</Button>
								{/if}
								{#if q.status === 'SENT' || q.status === 'DRAFT'}
									<Button size="sm" variant="outline" onclick={() => action(q.id, 'accept')}>Accept</Button>
								{/if}
								{#if q.status === 'ACCEPTED'}
									<Button size="sm" onclick={() => convert(q.id)}>Convert</Button>
								{/if}
							</Table.Cell>
						{/if}
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	{/if}
</div>
