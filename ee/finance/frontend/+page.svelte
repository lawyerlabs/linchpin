<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { formatCurrency } from '#lib/utils/formatting.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import * as Card from '#lib/components/ui/card/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import FinanceChart from './FinanceChart.svelte';
	import { financeApi, type CashForecast, type FinanceDashboard, type Money } from './api.ts';

	let tenant = $derived(page.url.searchParams.get('tenant'));
	let data = $state<FinanceDashboard | null>(null);
	let loading = $state(false);
	let error = $state('');
	let forecast = $state<CashForecast | null>(null);
	let forecastError = $state('');
	let generation = 0;

	$effect(() => {
		const current = tenant;
		const seq = ++generation;
		data = null;
		error = '';
		forecast = null;
		forecastError = '';
		loading = !!current;
		if (current) {
			financeApi.dashboard(current)
				.then((result) => {
					if (seq !== generation) return;
					data = result;
					// Same cutoff as the cards; a refusal hides only the forecast.
					financeApi.cashForecast(current, result.as_of_date)
						.then((f) => { if (seq === generation) forecast = f; })
						.catch((err) => { if (seq === generation) forecastError = parseApiError(err); });
				})
				.catch((err) => { if (seq === generation) error = parseApiError(err); })
				.finally(() => { if (seq === generation) loading = false; });
		}
		return () => { generation++; };
	});

	const money = (value: Money | number) => formatCurrency(String(value), { currency: data?.currency || undefined });
	let labels = $derived(data?.months.map((month) => month.partial
		? m.financeDashboard_partial({ month: month.month, date: month.end_date }) : month.month) ?? []);
	let partialAt = $derived(data?.months.findIndex((month) => month.partial) ?? -1);
	let forecastLabels = $derived(forecast ? [m.financeDashboard_forecastNow({ date: forecast.as_of_date }), ...forecast.weeks.map((w) => w.end_date)] : []);
	let cards = $derived(data ? [
		[m.financeDashboard_cash(), data.cards.cash],
		[m.financeDashboard_receivables(), data.cards.receivables],
		[m.financeDashboard_overdue(), data.cards.overdue_receivables],
		[m.financeDashboard_payables(), data.cards.payables],
		[m.financeDashboard_netIncomeMTD(), data.cards.net_income_mtd]
	] as const : []);
</script>

<section class="mx-auto max-w-6xl space-y-6 px-4 py-6">
	<div>
		<h1 class="text-2xl font-semibold">{m.financeDashboard_title()}</h1>
		{#if data}<p class="text-sm text-muted-foreground">{m.financeDashboard_asOf({ date: data.as_of_date, currency: data.currency })}</p>{/if}
	</div>
	{#if error}<p role="alert" class="text-destructive">{error}</p>{/if}
	{#snippet withheld()}<p class="text-sm text-muted-foreground">{m.financeDashboard_restricted()}</p>{/snippet}
	{#if !tenant}<p>{m.financeDashboard_workspace()}</p>
	{:else if loading}<p role="status">{m.financeDashboard_loading()}</p>
	{:else if data}
		<ul class="grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
			{#each cards as [label, value] (label)}
				<li><Card.Root><Card.Header><Card.Description>{label}</Card.Description>{#if value === null}<Card.Title class="text-base font-normal text-muted-foreground">{m.financeDashboard_restrictedShort()}</Card.Title>{:else}<Card.Title class="tabular-nums">{money(value)}</Card.Title>{/if}</Card.Header></Card.Root></li>
			{/each}
		</ul>
		<div class="grid gap-6 lg:grid-cols-2">
			{#if data.restricted.includes('income')}<div class="space-y-2"><h2 class="text-lg font-semibold">{m.financeDashboard_revenueExpense()}</h2>{@render withheld()}</div>
			{:else}<FinanceChart kind="bar" title={m.financeDashboard_revenueExpense()} tableLabel={m.financeDashboard_showTable()} {labels} format={money}
				series={[
					{ name: m.financeDashboard_revenue(), color: 'var(--primary)', values: data.months.map((month) => Number(month.revenue)) },
					{ name: m.financeDashboard_expenses(), color: 'var(--destructive)', values: data.months.map((month) => Number(month.expenses)) }
				]} />{/if}
			{#if data.restricted.includes('cash')}<div class="space-y-2"><h2 class="text-lg font-semibold">{m.financeDashboard_netCash()}</h2>{@render withheld()}</div>
			{:else}<FinanceChart kind="line" title={m.financeDashboard_netCash()} tableLabel={m.financeDashboard_showTable()} {labels} format={money}
				series={[{ name: m.financeDashboard_netCashSeries(), color: 'var(--primary)', values: data.months.map((month) => Number(month.net_cash)), dashedFrom: partialAt < 0 ? undefined : partialAt }]} />{/if}
		</div>
		{#if forecast}
			<FinanceChart kind="line" title={m.financeDashboard_forecast()} tableLabel={m.financeDashboard_showTable()} labels={forecastLabels} format={money}
				series={[
					{ name: m.financeDashboard_forecastBooked(), color: 'var(--primary)', values: [Number(forecast.opening_cash), ...forecast.weeks.map((w) => Number(w.closing_cash))], dashedFrom: 1 },
					{ name: m.financeDashboard_forecastExpected(), color: 'var(--muted-foreground)', values: [Number(forecast.opening_cash), ...forecast.weeks.map((w) => Number(w.closing_with_expected))], dashedFrom: 1 }
				]} />
		{:else if forecastError}<p role="status" class="text-sm text-muted-foreground">{m.financeDashboard_forecastUnavailable({ error: forecastError })}</p>{/if}
		<div class="grid gap-6 lg:grid-cols-2">
			<div class="space-y-2">
				<h2 class="text-lg font-semibold">{m.financeDashboard_topCustomers()}</h2>
				<p class="text-sm text-muted-foreground">{m.financeDashboard_topCustomersPeriod({ start: data.start_date, end: data.as_of_date })}</p>
				{#if !data.top_customers}{@render withheld()}
				{:else if data.top_customers.length}
					<Table.Root aria-label={m.financeDashboard_topCustomers()}>
						<Table.Header><Table.Row><Table.Head scope="col">{m.financeDashboard_customer()}</Table.Head><Table.Head scope="col">{m.financeDashboard_sales()}</Table.Head></Table.Row></Table.Header>
						<Table.Body>
							{#each data.top_customers as customer (customer.contact_id)}
								<Table.Row><Table.Cell>{customer.contact_name}</Table.Cell><Table.Cell class="tabular-nums">{money(customer.sales)}</Table.Cell></Table.Row>
							{/each}
						</Table.Body>
					</Table.Root>
				{:else}<p>{m.financeDashboard_noCustomers()}</p>{/if}
			</div>
			<div class="space-y-2">
				<h2 class="text-lg font-semibold">{m.financeDashboard_recentActivity()}</h2>
				{#if !data.recent_activity}{@render withheld()}
				{:else if data.recent_activity.length}
					<Table.Root aria-label={m.financeDashboard_recentActivity()}>
						<Table.Header><Table.Row>
							<Table.Head scope="col">{m.financeDashboard_date()}</Table.Head>
							<Table.Head scope="col">{m.financeDashboard_entry()}</Table.Head>
							<Table.Head scope="col">{m.financeDashboard_description()}</Table.Head>
							<Table.Head scope="col">{m.financeDashboard_amount()}</Table.Head>
						</Table.Row></Table.Header>
						<Table.Body>
							{#each data.recent_activity as entry (entry.entry_id)}
								<Table.Row>
									<Table.Cell>{entry.entry_date}</Table.Cell>
									<Table.Cell>{entry.entry_number}</Table.Cell>
									<Table.Cell>{entry.description}</Table.Cell>
									<Table.Cell class="tabular-nums">{money(entry.amount)}</Table.Cell>
								</Table.Row>
							{/each}
						</Table.Body>
					</Table.Root>
				{:else}<p>{m.financeDashboard_noActivity()}</p>{/if}
			</div>
		</div>
	{/if}
</section>
