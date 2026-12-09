<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { api, type Contact } from '#lib/api.ts';
	import { financeBase } from '../api.ts';
	import { getStartOfMonth, getTodayISO } from '#lib/utils/dates.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { saveBlob } from '#lib/utils/saveBlob.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';

	const reports = [
		{ slug: 'aged-receivables', label: m.financeReports_receivables(), range: false },
		{ slug: 'aged-payables', label: m.financeReports_payables(), range: false },
		{ slug: 'cash-flow', label: m.financeReports_cashFlow(), range: true },
		{ slug: 'cash-forecast', label: m.financeReports_cashForecast(), range: false },
		{ slug: 'trial-balance', label: m.financeReports_trialBalance(), range: false },
		{ slug: 'balance-sheet', label: m.financeReports_balanceSheet(), range: false },
		{ slug: 'income-statement', label: m.financeReports_income(), range: true },
		{ slug: 'general-ledger', label: m.financeReports_ledger(), range: true },
		{ slug: 'contact-balances', label: m.financeReports_contactBalances(), range: false },
		{ slug: 'contact-statement', label: m.financeReports_contactStatement(), range: true, contact: true },
		{ slug: 'balance-confirmation', label: m.financeReports_balanceConfirmation(), range: false, contact: true }
	] as { slug: string; label: string; range: boolean; contact?: boolean }[];
	interface ReportTable { title?: string; columns: string[]; rows: string[][]; period?: string; currency?: string }

	let tenant = $derived(page.url.searchParams.get('tenant'));
	// The contacts list opens a statement with ?report=contact-statement&contact=<id>.
	let slug = $state(reports.find((report) => report.slug === page.url.searchParams.get('report'))?.slug ?? reports[0].slug);
	let contact = $state(page.url.searchParams.get('contact') ?? '');
	let contacts = $state<Contact[]>([]);
	let selected = $derived(reports.find((report) => report.slug === slug)!);
	let start = $state(page.url.searchParams.get('start_date') ?? getStartOfMonth());
	let asOf = $state(page.url.searchParams.get('as_of_date') ?? getTodayISO());
	let through = $state(page.url.searchParams.get('end_date') ?? getTodayISO());
	let end = $derived(selected.range ? through : asOf);
	let query = $derived(new URLSearchParams(selected.range ? { start_date: start, end_date: end } : { as_of_date: end }));
	let resource = $derived(selected.contact ? `contacts/${encodeURIComponent(contact)}/${slug === 'contact-statement' ? 'statement' : slug}` : `reports/${slug}`);
	let path = $derived(tenant && end && (!selected.range || (start && start <= end)) && (!selected.contact || contact)
		? `${financeBase(tenant)}/${resource}?${query}` : '');
	let table = $state<ReportTable | null>(null);
	let loading = $state(false);
	let downloading = $state('');
	let error = $state('');
	let generation = 0;

	$effect(() => {
		const firm = tenant;
		contacts = [];
		if (firm) api.listContacts(firm).then((list) => { if (tenant === firm) contacts = list; }).catch(() => {});
	});

	$effect(() => {
		const current = path;
		const seq = ++generation;
		table = null;
		error = '';
		downloading = '';
		loading = !!current;
		if (current) {
			api.requestModule<ReportTable>('GET', current + '&format=table')
				.then((result) => { if (seq === generation) table = result; })
				.catch((err) => { if (seq === generation) error = parseApiError(err); })
				.finally(() => { if (seq === generation) loading = false; });
		}
		return () => { generation++; };
	});

	async function download(format: string) {
		const seq = generation;
		const current = path;
		if (!current || !table || downloading) return;
		downloading = format;
		error = '';
		try {
			const blob = await api.fetchModuleFile(current + '&format=' + format);
			if (seq === generation && path === current) {
				saveBlob(blob, `${slug}-${selected.contact ? contact + '-' : ''}${selected.range ? start + '_' : ''}${end}.${format}`);
			}
		} catch (err) {
			if (seq === generation) error = parseApiError(err);
		} finally {
			if (seq === generation) downloading = '';
		}
	}
</script>

<section class="mx-auto max-w-6xl space-y-6 px-4 py-6">
	<h1 class="text-2xl font-semibold">{m.financeReports_title()}</h1>
	<div class="flex flex-wrap items-end gap-4">
		<Field.Field class="w-auto">
			<Field.Label for="report-type">{m.financeReports_report()}</Field.Label>
			<NativeSelect.Root id="report-type" bind:value={slug}>
				{#each reports as report (report.slug)}<NativeSelect.Option value={report.slug}>{report.label}</NativeSelect.Option>{/each}
			</NativeSelect.Root>
		</Field.Field>
		{#if selected.contact}
			<Field.Field class="w-auto">
				<Field.Label for="report-contact">{m.financeReports_contact()}</Field.Label>
				<NativeSelect.Root id="report-contact" bind:value={contact}>
					<NativeSelect.Option value="">{m.financeReports_chooseContact()}</NativeSelect.Option>
					{#if contact && !contacts.some((c) => c.id === contact)}<NativeSelect.Option value={contact}>{m.financeReports_selectedContact()}</NativeSelect.Option>{/if}
					{#each contacts as c (c.id)}<NativeSelect.Option value={c.id}>{c.name}</NativeSelect.Option>{/each}
				</NativeSelect.Root>
			</Field.Field>
		{/if}
		{#if selected.range}
			<Field.Field class="w-auto"><Field.Label for="report-start">{m.common_from()}</Field.Label><Input id="report-start" type="date" bind:value={start} /></Field.Field>
			<Field.Field class="w-auto"><Field.Label for="report-end">{m.matterActivity_through()}</Field.Label><Input id="report-end" type="date" bind:value={through} /></Field.Field>
		{:else}
			<Field.Field class="w-auto"><Field.Label for="report-as-of">{m.financeReports_asOf()}</Field.Label><Input id="report-as-of" type="date" bind:value={asOf} /></Field.Field>
		{/if}
	</div>
	{#if error}<p role="alert" class="text-destructive">{error}</p>{/if}
	{#if !tenant}<p>{m.financeReports_workspace()}</p>
	{:else if selected.contact && !contact}<p role="status">{m.financeReports_chooseContact()}</p>
	{:else if !path}<p role="status">{m.financeReports_dates()}</p>
	{:else if loading}<p role="status">{m.financeReports_loading()}</p>
	{:else if table}
		<div class="flex flex-wrap items-end justify-between gap-3">
			<div>
				<h2 class="text-lg font-semibold">{table.title || selected.label}</h2>
				<p class="text-sm text-muted-foreground">{[table.period, table.currency].filter(Boolean).join(' · ')}</p>
			</div>
			<div class="flex gap-2" role="group" aria-label={m.financeReports_export()}>
				{#each ['csv', 'pdf', 'xlsx'] as format (format)}
					<Button variant="outline" size="sm" disabled={!!downloading} onclick={() => download(format)} aria-label={m.financeReports_exportFormat({ format: format.toUpperCase() })}>{format === 'xlsx' ? 'Excel' : format.toUpperCase()}</Button>
				{/each}
			</div>
		</div>
		{#if table.rows.length}
			<Table.Root aria-label={selected.label}>
				<Table.Header><Table.Row>{#each table.columns as column (column)}<Table.Head scope="col">{column}</Table.Head>{/each}</Table.Row></Table.Header>
				<Table.Body>
					{#each table.rows as row}
						<Table.Row>{#each row as cell}<Table.Cell class="tabular-nums">{cell}</Table.Cell>{/each}</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		{:else}<p>{m.financeReports_empty()}</p>{/if}
	{/if}
</section>
