<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { api } from '#lib/api.ts';
	import { getStartOfMonth, getTodayISO } from '#lib/utils/dates.ts';
	import { saveBlob } from '#lib/utils/saveBlob.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { groupError, groupsApi, type ConsolidatedReport, type ConsolidatedSlug, type StatementRow } from '../../api.ts';

	const reports: { slug: ConsolidatedSlug; label: string; range: boolean }[] = [
		{ slug: 'consolidated-trial-balance', label: m.financeReports_trialBalance(), range: false },
		{ slug: 'consolidated-balance-sheet', label: m.financeReports_balanceSheet(), range: false },
		{ slug: 'consolidated-income-statement', label: m.financeReports_income(), range: true }
	];
	const formats = ['csv', 'xlsx', 'pdf'];
	const adrUrl = 'https://github.com/lawyerlabs/linchpin/blob/dev/docs/adr-014-group-financial-reporting.md#known-limitations-of-v1';

	let tenantId = $derived(page.url.searchParams.get('tenant') ?? '');
	let groupId = $derived(page.params.groupID ?? '');
	let slug = $state<ConsolidatedSlug>('consolidated-trial-balance');
	let selected = $derived(reports.find((r) => r.slug === slug)!);
	// Blank start lets the server default it to 1 January of the as-of year (ADR-014).
	let start = $state('');
	let periodStart = $state(getStartOfMonth());
	let asOf = $state(getTodayISO());
	let end = $state(getTodayISO());
	let query = $derived(new URLSearchParams(selected.range
		? { start_date: periodStart, end_date: end }
		: { as_of_date: asOf, ...(start ? { start_date: start } : {}) }));
	let valid = $derived(selected.range ? !!periodStart && !!end && periodStart <= end : !!asOf && (!start || start <= asOf));
	let path = $derived(tenantId && groupId && valid ? groupsApi.reportPath(tenantId, groupId, slug, query) : '');
	let report = $state<ConsolidatedReport | null>(null);
	let loading = $state(false);
	let downloading = $state('');
	let error = $state('');
	let generation = 0;

	$effect(() => {
		const current = path;
		const seq = ++generation;
		report = null;
		error = '';
		downloading = '';
		loading = !!current;
		if (current) {
			api.requestModule<ConsolidatedReport>('GET', current)
				.then((r) => { if (seq === generation) report = r; })
				.catch((err) => { if (seq === generation) error = groupError(err); })
				.finally(() => { if (seq === generation) loading = false; });
		}
		return () => { generation++; };
	});

	async function download(format: string) {
		const seq = generation;
		const current = path;
		if (!current || !report || downloading) return;
		downloading = format;
		error = '';
		try {
			const blob = await api.fetchModuleFile(current + '&format=' + format);
			if (seq === generation && path === current) saveBlob(blob, `${slug}-${report.start_date}_${report.end_date}.${format}`);
		} catch (err) {
			if (seq === generation) { report = null; error = groupError(err); }
		} finally {
			if (seq === generation) downloading = '';
		}
	}

	const firmName = (id: string | undefined) => report?.firms.find((f) => f.tenant_id === id)?.name || m.financeGroups_firmNotListed();
	// An absent firm cell is not a zero: the API did not supply an amount.
	const text = (v: unknown) => (v == null ? null : String(v));

	// Statement sections in display order. Totals are single rows; sections are arrays.
	function rows(r: ConsolidatedReport): { row: StatementRow; total: boolean }[] {
		const s = r.statement as Record<string, StatementRow | StatementRow[]>;
		const order = r.report === 'consolidated-trial-balance' ? ['rows']
			: r.report === 'consolidated-balance-sheet' ? ['assets', 'total_assets', 'liabilities', 'total_liabilities', 'equity', 'total_equity', 'total_liabilities_and_equity']
			: ['revenue', 'total_revenue', 'expenses', 'total_expenses', 'net_income'];
		return order.flatMap((k): { row: StatementRow; total: boolean }[] => (Array.isArray(s[k]) ? (s[k] as StatementRow[]).map((row) => ({ row, total: false })) : s[k] ? [{ row: s[k] as StatementRow, total: true }] : []));
	}
	const rowLabel = (row: StatementRow) => (row.kind === 'opening_retained_earnings' ? m.financeGroups_openingEarnings() : row.kind === 'cta' ? m.financeGroups_cta() : [row.code, row.name].filter(Boolean).join(' '));
</script>

{#snippet amount(value: unknown, label: string)}
	{@const v = text(value)}
	{#if v === null}<span role="img" aria-label={m.financeGroups_missingValue({ column: label })} title={m.financeGroups_missingValue({ column: label })}>—</span>{:else}{v}{/if}
{/snippet}

<section class="mx-auto max-w-7xl space-y-6 px-4 py-6">
	<a class="text-sm underline" href={`/finance/groups?tenant=${encodeURIComponent(tenantId)}`}>{m.financeGroups_back()}</a>
	<h1 class="text-2xl font-semibold">{m.financeGroups_reportsTitle()}</h1>

	<Alert.Root>
		<Alert.Title>{m.financeGroups_managementTitle()}</Alert.Title>
		<Alert.Description>{m.financeGroups_managementNote()} <a class="underline" href={adrUrl} target="_blank" rel="noreferrer">{m.financeGroups_limitationsLink()}</a></Alert.Description>
	</Alert.Root>

	<div class="flex flex-wrap items-end gap-4">
		<Field.Field class="w-auto">
			<Field.Label for="group-report-type">{m.financeReports_report()}</Field.Label>
			<NativeSelect.Root id="group-report-type" bind:value={slug}>
				{#each reports as r (r.slug)}<NativeSelect.Option value={r.slug}>{r.label}</NativeSelect.Option>{/each}
			</NativeSelect.Root>
		</Field.Field>
		{#if selected.range}
			<Field.Field class="w-auto"><Field.Label for="group-report-start">{m.common_from()}</Field.Label><Input id="group-report-start" type="date" bind:value={periodStart} /></Field.Field>
			<Field.Field class="w-auto"><Field.Label for="group-report-end">{m.matterActivity_through()}</Field.Label><Input id="group-report-end" type="date" bind:value={end} /></Field.Field>
		{:else}
			<Field.Field class="w-auto"><Field.Label for="group-report-from">{m.financeGroups_periodStart()}</Field.Label><Input id="group-report-from" type="date" bind:value={start} /></Field.Field>
			<Field.Field class="w-auto"><Field.Label for="group-report-as-of">{m.financeReports_asOf()}</Field.Label><Input id="group-report-as-of" type="date" bind:value={asOf} /></Field.Field>
		{/if}
	</div>

	{#if error}<Alert.Root variant="destructive"><Alert.Description>{error}</Alert.Description></Alert.Root>{/if}

	{#if !tenantId}<p>{m.financeReports_workspace()}</p>
	{:else if !path}<p role="status">{m.financeReports_dates()}</p>
	{:else if loading}<p role="status">{m.financeReports_loading()}</p>
	{:else if report}
		{@const issues = report.issues ?? []}
		<Alert.Root variant={report.status === 'consolidated' ? 'default' : 'destructive'} aria-live="polite">
			<Alert.Title class="text-lg">{report.status === 'consolidated' ? m.financeGroups_statusConsolidated() : m.financeGroups_statusDraft()}</Alert.Title>
			<Alert.Description>
				{#if issues.length}
					<ul class="list-disc pl-5">
						{#each issues as issue, i (i)}<li>{m.financeGroups_issue({ kind: issue.kind.replaceAll('_', ' '), detail: issue.detail })}{#if issue.firm_id} ({firmName(issue.firm_id)}){/if}</li>{/each}
					</ul>
				{:else}{m.financeGroups_noIssues()}{/if}
			</Alert.Description>
		</Alert.Root>

		<div class="flex flex-wrap items-end justify-between gap-3">
			<p class="text-sm text-muted-foreground">{report.start_date} – {report.end_date} · {report.reporting_currency}</p>
			<div class="flex gap-2" role="group" aria-label={m.financeReports_export()}>
				{#each formats as format (format)}
					<Button variant="outline" size="sm" disabled={!!downloading} onclick={() => download(format)} aria-label={m.financeReports_exportFormat({ format: format.toUpperCase() })}>{format === 'xlsx' ? 'Excel' : format.toUpperCase()}</Button>
				{/each}
			</div>
		</div>

		<div class="overflow-x-auto">
			<Table.Root aria-label={selected.label}>
				<Table.Header>
					<Table.Row>
						<Table.Head scope="col">{m.financeGroups_line()}</Table.Head>
						{#each report.firms as f (f.tenant_id)}
							<Table.Head scope="col">{m.financeGroups_sourceColumn({ firm: f.name, currency: f.base_currency })}</Table.Head>
							<Table.Head scope="col">{m.financeGroups_translatedColumn({ firm: f.name, currency: report.reporting_currency })}</Table.Head>
						{/each}
						<Table.Head scope="col">{m.financeGroups_elimination()}</Table.Head>
						<Table.Head scope="col">{m.financeGroups_adjustment()}</Table.Head>
						<Table.Head scope="col">{m.financeGroups_consolidated()}</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each rows(report) as { row, total }, i (i)}
						{@const label = rowLabel(row)}
						<Table.Row class={total ? 'font-semibold' : ''}>
							<Table.Head scope="row" class="font-normal">{label}</Table.Head>
							{#each report.firms as f (f.tenant_id)}
								<Table.Cell class="tabular-nums">{@render amount(row.source?.[f.tenant_id], `${label}, ${f.name}`)}</Table.Cell>
								<Table.Cell class="tabular-nums">{@render amount(row.translated?.[f.tenant_id], `${label}, ${f.name} ${report.reporting_currency}`)}</Table.Cell>
							{/each}
							<Table.Cell class="tabular-nums">{@render amount(row.elimination, `${label}, ${m.financeGroups_elimination()}`)}</Table.Cell>
							<Table.Cell class="tabular-nums">{@render amount(row.adjustment, `${label}, ${m.financeGroups_adjustment()}`)}</Table.Cell>
							<Table.Cell class="tabular-nums">{@render amount(row.consolidated, `${label}, ${m.financeGroups_consolidated()}`)}</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		</div>

		<h2 class="text-lg font-semibold">{m.financeGroups_firmsUsed()}</h2>
		<ul class="list-disc pl-5 text-sm">
			{#each report.firms as f (f.tenant_id)}
				<li>{f.name} ({f.base_currency}):
					<a class="underline" href={`/finance/reports?tenant=${encodeURIComponent(f.tenant_id)}&report=trial-balance&as_of_date=${encodeURIComponent(report.end_date)}`}>{m.financeGroups_firmTrialBalance({ firm: f.name })}</a>,
					<a class="underline" href={`/finance/reports?tenant=${encodeURIComponent(f.tenant_id)}&report=income-statement&start_date=${encodeURIComponent(report.start_date)}&end_date=${encodeURIComponent(report.end_date)}`}>{m.financeGroups_firmIncome({ firm: f.name })}</a>
				</li>
			{/each}
		</ul>

		<h2 class="text-lg font-semibold">{m.financeGroups_ratesUsed()}</h2>
		<Table.Root aria-label={m.financeGroups_ratesUsed()}>
			<Table.Header><Table.Row><Table.Head scope="col">{m.financeGroups_firm()}</Table.Head><Table.Head scope="col">{m.financeGroups_pair()}</Table.Head><Table.Head scope="col">{m.financeGroups_rateType()}</Table.Head><Table.Head scope="col">{m.common_date()}</Table.Head><Table.Head scope="col">{m.financeGroups_rate()}</Table.Head><Table.Head scope="col">{m.financeGroups_source()}</Table.Head><Table.Head scope="col">{m.common_status()}</Table.Head></Table.Row></Table.Header>
			<Table.Body>
				{#each report.rates ?? [] as r, i (i)}
					<Table.Row><Table.Cell>{firmName(r.firm_id)}</Table.Cell><Table.Cell>{r.from_currency}/{r.to_currency}</Table.Cell><Table.Cell>{r.rate_type}</Table.Cell><Table.Cell>{r.rate_date}</Table.Cell>
						<Table.Cell class="tabular-nums">{@render amount(r.rate, `${firmName(r.firm_id)} ${r.rate_type} ${m.financeGroups_rate()}`)}</Table.Cell><Table.Cell>{r.source ?? ''}</Table.Cell><Table.Cell>{r.status}</Table.Cell></Table.Row>
				{:else}<Table.Row><Table.Cell colspan={7}>{m.financeGroups_none()}</Table.Cell></Table.Row>{/each}
			</Table.Body>
		</Table.Root>

		<h2 class="text-lg font-semibold">{m.financeGroups_pairs()}</h2>
		<Table.Root aria-label={m.financeGroups_pairs()}>
			<Table.Header><Table.Row><Table.Head scope="col">{m.financeGroups_mapping()}</Table.Head><Table.Head scope="col">{m.financeGroups_firm()} A</Table.Head><Table.Head scope="col">{m.common_amount()} A</Table.Head><Table.Head scope="col">{m.financeGroups_firm()} B</Table.Head><Table.Head scope="col">{m.common_amount()} B</Table.Head><Table.Head scope="col">{m.financeGroups_difference()}</Table.Head><Table.Head scope="col">{m.common_status()}</Table.Head></Table.Row></Table.Header>
			<Table.Body>
				{#each report.intercompany_pairs ?? [] as p, i (i)}
					<Table.Row><Table.Cell>{p.mapping}</Table.Cell><Table.Cell>{firmName(p.firm_a)}</Table.Cell><Table.Cell class="tabular-nums">{@render amount(p.amount_a, `${p.mapping} A`)}</Table.Cell>
						<Table.Cell>{p.firm_b ? firmName(p.firm_b) : '—'}</Table.Cell><Table.Cell class="tabular-nums">{@render amount(p.amount_b, `${p.mapping} B`)}</Table.Cell><Table.Cell class="tabular-nums">{@render amount(p.difference, `${p.mapping} ${m.financeGroups_difference()}`)}</Table.Cell><Table.Cell>{p.status}</Table.Cell></Table.Row>
				{:else}<Table.Row><Table.Cell colspan={7}>{m.financeGroups_none()}</Table.Cell></Table.Row>{/each}
			</Table.Body>
		</Table.Root>

		<h2 class="text-lg font-semibold">{m.financeGroups_eliminations()}</h2>
		<Table.Root aria-label={m.financeGroups_eliminations()}>
			<Table.Header><Table.Row><Table.Head scope="col">{m.financeGroups_firm()}</Table.Head><Table.Head scope="col">{m.financeGroups_groupCode()}</Table.Head><Table.Head scope="col">{m.financeGroups_counterparty()}</Table.Head><Table.Head scope="col">{m.financeGroups_mapping()}</Table.Head><Table.Head scope="col">{m.common_amount()}</Table.Head></Table.Row></Table.Header>
			<Table.Body>
				{#each report.eliminations ?? [] as e, i (i)}
					<Table.Row><Table.Cell>{firmName(e.firm_id)}</Table.Cell><Table.Cell>{e.code}</Table.Cell><Table.Cell>{firmName(e.counterparty_firm_id)}</Table.Cell><Table.Cell>{e.mapping}</Table.Cell><Table.Cell class="tabular-nums">{String(e.amount)}</Table.Cell></Table.Row>
				{:else}<Table.Row><Table.Cell colspan={5}>{m.financeGroups_none()}</Table.Cell></Table.Row>{/each}
			</Table.Body>
		</Table.Root>

		<h2 class="text-lg font-semibold">{m.financeGroups_adjustments()}</h2>
		<Table.Root aria-label={m.financeGroups_adjustments()}>
			<Table.Header><Table.Row><Table.Head scope="col">ID</Table.Head><Table.Head scope="col">{m.financeGroups_debit()}</Table.Head><Table.Head scope="col">{m.financeGroups_credit()}</Table.Head><Table.Head scope="col">{m.common_status()}</Table.Head></Table.Row></Table.Header>
			<Table.Body>
				{#each report.adjustments ?? [] as a (a.id)}
					<Table.Row><Table.Cell>{a.id}</Table.Cell><Table.Cell class="tabular-nums">{String(a.debit)}</Table.Cell><Table.Cell class="tabular-nums">{String(a.credit)}</Table.Cell><Table.Cell>{a.status}</Table.Cell></Table.Row>
				{:else}<Table.Row><Table.Cell colspan={4}>{m.financeGroups_none()}</Table.Cell></Table.Row>{/each}
			</Table.Body>
		</Table.Root>
	{/if}
</section>
