<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { api, type Contact } from '#lib/api.ts';
	import { getMemberships, tenantRole } from '#lib/stores/role.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { canManageGroups } from '../../access.ts';
	import { financeApi, type Account } from '../../api.ts';
	import { groupError, groupsApi, type ConsolidationConfig, type Group } from '../api.ts';

	const kinds = ['receivable', 'payable', 'revenue', 'expense', 'investment', 'equity'];
	const rateTypes = ['closing', 'average', 'historical'];

	let tenantId = $derived(page.url.searchParams.get('tenant') ?? '');
	let groupId = $derived(page.params.groupID ?? '');
	let canManage = $derived(canManageGroups($tenantRole, $writableModules));
	let group = $state<Group | null>(null);
	let config = $state<ConsolidationConfig | null>(null);
	let names = $state<Record<string, string>>({});
	let accounts = $state<Record<string, Account[]>>({});
	let contacts = $state<Record<string, Contact[]>>({});
	let loading = $state(false);
	let pending = $state(false);
	let error = $state('');
	let saved = $state(false);

	let mark = $state({ firm: '', account: '', kind: kinds[0] });
	let contactMap = $state({ firm: '', contact: '', counterparty: '' });
	let accountMap = $state({ firm: '', account: '', code: '' });
	let rate = $state({ from: '', type: rateTypes[0], date: '', value: '', source: '' });

	const firmName = (id: string) => names[id] ?? m.financeGroups_firmNotListed();
	const accountName = (firm: string, id: string) => { const a = accounts[firm]?.find((x) => x.id === id); return a ? `${a.code} ${a.name}` : id; };
	const contactName = (firm: string, id: string) => contacts[firm]?.find((x) => x.id === id)?.name ?? id;

	let seq = 0;
	async function load() {
		const run = ++seq;
		const tenant = tenantId, id = groupId;
		if (!tenant || !id) return;
		loading = true;
		try {
			const [g, c, memberships] = await Promise.all([groupsApi.get(tenant, id), groupsApi.consolidation(tenant, id), getMemberships()]);
			if (run !== seq) return;
			const firmIds = g.firms.map((f) => f.tenant_id);
			const [accs, cons] = await Promise.all([
				Promise.all(firmIds.map((f) => financeApi.listAccounts(f))),
				Promise.all(firmIds.map((f) => api.listContacts(f)))
			]);
			if (run !== seq) return;
			group = g;
			config = { ...c, account_maps: c.account_maps ?? [], contact_maps: c.contact_maps ?? [], intercompany_accounts: c.intercompany_accounts ?? [], rates: c.rates ?? [] };
			names = Object.fromEntries(memberships.filter((x) => firmIds.includes(x.tenant.id)).map((x) => [x.tenant.id, x.tenant.name]));
			accounts = Object.fromEntries(firmIds.map((f, i) => [f, accs[i]]));
			contacts = Object.fromEntries(firmIds.map((f, i) => [f, cons[i]]));
			error = '';
		} catch (err) {
			if (run !== seq) return;
			group = null;
			config = null;
			error = groupError(err);
		} finally {
			if (run === seq) loading = false;
		}
	}

	$effect(() => {
		tenantId;
		groupId;
		untrack(() => { group = null; config = null; error = ''; load(); });
	});

	// Every change saves the whole configuration with PUT, as the API replaces it.
	async function save(next: ConsolidationConfig) {
		pending = true;
		error = '';
		saved = false;
		try {
			await groupsApi.saveConsolidation(tenantId, groupId, {
				...next,
				rates: (next.rates ?? []).map((r) => ({ ...r, Rate: String(r.Rate) }))
			});
			config = next;
			saved = true;
			return true;
		} catch (err) {
			group = null;
			config = null;
			error = groupError(err);
			return false;
		} finally {
			pending = false;
		}
	}

	const without = <T,>(list: T[] | null, i: number) => (list ?? []).filter((_, j) => j !== i);

	async function addMark(event: SubmitEvent) {
		event.preventDefault();
		if (!config) return;
		if (await save({ ...config, intercompany_accounts: [...(config.intercompany_accounts ?? []), { TenantID: mark.firm, AccountID: mark.account, Kind: mark.kind }] })) mark = { firm: '', account: '', kind: kinds[0] };
	}
	async function addContactMap(event: SubmitEvent) {
		event.preventDefault();
		if (!config) return;
		if (await save({ ...config, contact_maps: [...(config.contact_maps ?? []), { TenantID: contactMap.firm, ContactID: contactMap.contact, CounterpartyTenantID: contactMap.counterparty }] })) contactMap = { firm: '', contact: '', counterparty: '' };
	}
	async function addAccountMap(event: SubmitEvent) {
		event.preventDefault();
		if (!config) return;
		if (await save({ ...config, account_maps: [...(config.account_maps ?? []), { TenantID: accountMap.firm, AccountID: accountMap.account, GroupCode: accountMap.code.trim() }] })) accountMap = { firm: '', account: '', code: '' };
	}
	async function addRate(event: SubmitEvent) {
		event.preventDefault();
		if (!config || !group) return;
		const r = { FromCurrency: rate.from.trim().toUpperCase(), ToCurrency: group.reporting_currency, RateType: rate.type, RateDate: rate.date, Rate: rate.value.trim(), Source: rate.source.trim() };
		if (await save({ ...config, rates: [...(config.rates ?? []), r] })) rate = { from: '', type: rateTypes[0], date: '', value: '', source: '' };
	}
</script>

{#snippet firmSelect(id: string, label: string, get: () => string, set: (v: string) => void)}
	<Field.Field class="w-auto">
		<Field.Label for={id}>{label}</Field.Label>
		<NativeSelect.Root {id} required value={get()} onchange={(e) => set(e.currentTarget.value)}>
			<NativeSelect.Option value="">{m.financeGroups_chooseFirm()}</NativeSelect.Option>
			{#each group?.firms ?? [] as f (f.tenant_id)}<NativeSelect.Option value={f.tenant_id}>{firmName(f.tenant_id)}</NativeSelect.Option>{/each}
		</NativeSelect.Root>
	</Field.Field>
{/snippet}
{#snippet accountSelect(id: string, firm: string, get: () => string, set: (v: string) => void)}
	<Field.Field class="w-auto">
		<Field.Label for={id}>{m.financeGroups_account()}</Field.Label>
		<NativeSelect.Root {id} required value={get()} onchange={(e) => set(e.currentTarget.value)}>
			<NativeSelect.Option value="">{m.financeGroups_chooseAccount()}</NativeSelect.Option>
			{#each accounts[firm] ?? [] as a (a.id)}<NativeSelect.Option value={a.id}>{a.code} {a.name}</NativeSelect.Option>{/each}
		</NativeSelect.Root>
	</Field.Field>
{/snippet}
{#snippet removeButton(label: string, onclick: () => void)}
	<Button size="sm" variant="outline" disabled={pending} aria-label={label} {onclick}>{m.financeGroups_remove()}</Button>
{/snippet}

<section class="mx-auto max-w-5xl space-y-6 px-4 py-6">
	<a class="text-sm underline" href={`/finance/groups?tenant=${encodeURIComponent(tenantId)}`}>{m.financeGroups_back()}</a>
	<h1 class="text-2xl font-semibold">{group ? m.financeGroups_settingsTitle({ name: group.name }) : m.financeGroups_settings()}</h1>

	{#if error}<Alert.Root variant="destructive"><Alert.Description>{error}</Alert.Description></Alert.Root>{/if}
	{#if saved}<p role="status" class="text-sm">{m.financeGroups_saved()}</p>{/if}

	{#if !tenantId}<p>{m.financeReports_workspace()}</p>
	{:else if loading && !config}<p role="status">{m.financeGroups_loading()}</p>
	{:else if group && config}
		<a class="text-sm underline" href={`/finance/groups/${encodeURIComponent(group.id)}/reports?tenant=${encodeURIComponent(tenantId)}`}>{m.financeGroups_reports()}</a>
		<dl class="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-sm">
			<dt class="font-medium">{m.financeGroups_currency()}</dt><dd>{group.reporting_currency}</dd>
			<dt class="font-medium">{m.financeGroups_periodDefault()}</dt><dd>{m.financeGroups_periodDefaultValue()}</dd>
			{#if config.unsupported_structure}<dt class="font-medium">{m.financeGroups_unsupported()}</dt><dd>{config.unsupported_structure_reason}</dd>{/if}
		</dl>
		{#if !canManage}<p class="text-sm text-muted-foreground">{m.financeGroups_ownerOnly()}</p>{/if}

		<h2 class="text-lg font-semibold">{m.financeGroups_marks()}</h2>
		<Table.Root aria-label={m.financeGroups_marks()}>
			<Table.Header><Table.Row><Table.Head scope="col">{m.financeGroups_firm()}</Table.Head><Table.Head scope="col">{m.financeGroups_account()}</Table.Head><Table.Head scope="col">{m.financeGroups_kind()}</Table.Head>{#if canManage}<Table.Head scope="col"><span class="sr-only">{m.common_actions()}</span></Table.Head>{/if}</Table.Row></Table.Header>
			<Table.Body>
				{#each config.intercompany_accounts ?? [] as x, i (i)}
					<Table.Row><Table.Cell>{firmName(x.TenantID)}</Table.Cell><Table.Cell>{accountName(x.TenantID, x.AccountID)}</Table.Cell><Table.Cell>{x.Kind}</Table.Cell>
						{#if canManage}<Table.Cell>{@render removeButton(m.financeGroups_removeMark({ account: accountName(x.TenantID, x.AccountID) }), () => config && save({ ...config, intercompany_accounts: without(config.intercompany_accounts, i) }))}</Table.Cell>{/if}</Table.Row>
				{:else}<Table.Row><Table.Cell colspan={4}>{m.financeGroups_none()}</Table.Cell></Table.Row>{/each}
			</Table.Body>
		</Table.Root>
		{#if canManage}
			<form class="flex flex-wrap items-end gap-3" onsubmit={addMark} aria-label={m.financeGroups_addMark()}>
				{@render firmSelect('mark-firm', m.financeGroups_firm(), () => mark.firm, (v) => (mark = { ...mark, firm: v, account: '' }))}
				{@render accountSelect('mark-account', mark.firm, () => mark.account, (v) => (mark.account = v))}
				<Field.Field class="w-auto"><Field.Label for="mark-kind">{m.financeGroups_kind()}</Field.Label>
					<NativeSelect.Root id="mark-kind" bind:value={mark.kind}>{#each kinds as k (k)}<NativeSelect.Option value={k}>{k}</NativeSelect.Option>{/each}</NativeSelect.Root></Field.Field>
				<Button type="submit" disabled={pending}>{m.financeGroups_addMark()}</Button>
			</form>
		{/if}

		<h2 class="text-lg font-semibold">{m.financeGroups_contactMaps()}</h2>
		<p class="text-sm text-muted-foreground">{m.financeGroups_oneCounterparty()}</p>
		<Table.Root aria-label={m.financeGroups_contactMaps()}>
			<Table.Header><Table.Row><Table.Head scope="col">{m.financeGroups_firm()}</Table.Head><Table.Head scope="col">{m.financeGroups_contact()}</Table.Head><Table.Head scope="col">{m.financeGroups_counterparty()}</Table.Head>{#if canManage}<Table.Head scope="col"><span class="sr-only">{m.common_actions()}</span></Table.Head>{/if}</Table.Row></Table.Header>
			<Table.Body>
				{#each config.contact_maps ?? [] as x, i (i)}
					<Table.Row><Table.Cell>{firmName(x.TenantID)}</Table.Cell><Table.Cell>{contactName(x.TenantID, x.ContactID)}</Table.Cell><Table.Cell>{firmName(x.CounterpartyTenantID)}</Table.Cell>
						{#if canManage}<Table.Cell>{@render removeButton(m.financeGroups_removeContactMap({ contact: contactName(x.TenantID, x.ContactID) }), () => config && save({ ...config, contact_maps: without(config.contact_maps, i) }))}</Table.Cell>{/if}</Table.Row>
				{:else}<Table.Row><Table.Cell colspan={4}>{m.financeGroups_none()}</Table.Cell></Table.Row>{/each}
			</Table.Body>
		</Table.Root>
		{#if canManage}
			<form class="flex flex-wrap items-end gap-3" onsubmit={addContactMap} aria-label={m.financeGroups_addContactMap()}>
				{@render firmSelect('cmap-firm', m.financeGroups_firm(), () => contactMap.firm, (v) => (contactMap = { ...contactMap, firm: v, contact: '' }))}
				<Field.Field class="w-auto"><Field.Label for="cmap-contact">{m.financeGroups_contact()}</Field.Label>
					<NativeSelect.Root id="cmap-contact" required bind:value={contactMap.contact}>
						<NativeSelect.Option value="">{m.financeReports_chooseContact()}</NativeSelect.Option>
						{#each contacts[contactMap.firm] ?? [] as c (c.id)}<NativeSelect.Option value={c.id}>{c.name}</NativeSelect.Option>{/each}
					</NativeSelect.Root></Field.Field>
				{@render firmSelect('cmap-counterparty', m.financeGroups_counterparty(), () => contactMap.counterparty, (v) => (contactMap.counterparty = v))}
				<Button type="submit" disabled={pending}>{m.financeGroups_addContactMap()}</Button>
			</form>
		{/if}

		<h2 class="text-lg font-semibold">{m.financeGroups_accountMaps()}</h2>
		<Table.Root aria-label={m.financeGroups_accountMaps()}>
			<Table.Header><Table.Row><Table.Head scope="col">{m.financeGroups_firm()}</Table.Head><Table.Head scope="col">{m.financeGroups_account()}</Table.Head><Table.Head scope="col">{m.financeGroups_groupCode()}</Table.Head>{#if canManage}<Table.Head scope="col"><span class="sr-only">{m.common_actions()}</span></Table.Head>{/if}</Table.Row></Table.Header>
			<Table.Body>
				{#each config.account_maps ?? [] as x, i (i)}
					<Table.Row><Table.Cell>{firmName(x.TenantID)}</Table.Cell><Table.Cell>{accountName(x.TenantID, x.AccountID)}</Table.Cell><Table.Cell>{x.GroupCode}</Table.Cell>
						{#if canManage}<Table.Cell>{@render removeButton(m.financeGroups_removeAccountMap({ account: accountName(x.TenantID, x.AccountID) }), () => config && save({ ...config, account_maps: without(config.account_maps, i) }))}</Table.Cell>{/if}</Table.Row>
				{:else}<Table.Row><Table.Cell colspan={4}>{m.financeGroups_none()}</Table.Cell></Table.Row>{/each}
			</Table.Body>
		</Table.Root>
		{#if canManage}
			<form class="flex flex-wrap items-end gap-3" onsubmit={addAccountMap} aria-label={m.financeGroups_addAccountMap()}>
				{@render firmSelect('amap-firm', m.financeGroups_firm(), () => accountMap.firm, (v) => (accountMap = { ...accountMap, firm: v, account: '' }))}
				{@render accountSelect('amap-account', accountMap.firm, () => accountMap.account, (v) => (accountMap.account = v))}
				<Field.Field class="w-auto"><Field.Label for="amap-code">{m.financeGroups_groupCode()}</Field.Label><Input id="amap-code" required bind:value={accountMap.code} /></Field.Field>
				<Button type="submit" disabled={pending}>{m.financeGroups_addAccountMap()}</Button>
			</form>
		{/if}

		<h2 class="text-lg font-semibold">{m.financeGroups_rates()}</h2>
		<Table.Root aria-label={m.financeGroups_rates()}>
			<Table.Header><Table.Row><Table.Head scope="col">{m.financeGroups_pair()}</Table.Head><Table.Head scope="col">{m.financeGroups_rateType()}</Table.Head><Table.Head scope="col">{m.common_date()}</Table.Head><Table.Head scope="col">{m.financeGroups_rate()}</Table.Head><Table.Head scope="col">{m.financeGroups_source()}</Table.Head>{#if canManage}<Table.Head scope="col"><span class="sr-only">{m.common_actions()}</span></Table.Head>{/if}</Table.Row></Table.Header>
			<Table.Body>
				{#each config.rates ?? [] as x, i (i)}
					<Table.Row><Table.Cell>{x.FromCurrency}/{x.ToCurrency}</Table.Cell><Table.Cell>{x.RateType}</Table.Cell><Table.Cell>{x.RateDate.slice(0, 10)}</Table.Cell><Table.Cell class="tabular-nums">{String(x.Rate)}</Table.Cell><Table.Cell>{x.Source}</Table.Cell>
						{#if canManage}<Table.Cell>{@render removeButton(m.financeGroups_removeRate({ rate: `${x.FromCurrency}/${x.ToCurrency} ${x.RateType} ${x.RateDate.slice(0, 10)}` }), () => config && save({ ...config, rates: without(config.rates, i) }))}</Table.Cell>{/if}</Table.Row>
				{:else}<Table.Row><Table.Cell colspan={6}>{m.financeGroups_none()}</Table.Cell></Table.Row>{/each}
			</Table.Body>
		</Table.Root>
		{#if canManage}
			<form class="flex flex-wrap items-end gap-3" onsubmit={addRate} aria-label={m.financeGroups_addRate()}>
				<Field.Field class="w-auto"><Field.Label for="rate-from">{m.financeGroups_fromCurrency()}</Field.Label><Input id="rate-from" required maxlength={3} bind:value={rate.from} /></Field.Field>
				<Field.Field class="w-auto"><Field.Label for="rate-type">{m.financeGroups_rateType()}</Field.Label>
					<NativeSelect.Root id="rate-type" bind:value={rate.type}>{#each rateTypes as t (t)}<NativeSelect.Option value={t}>{t}</NativeSelect.Option>{/each}</NativeSelect.Root></Field.Field>
				<Field.Field class="w-auto"><Field.Label for="rate-date">{m.common_date()}</Field.Label><Input id="rate-date" type="date" required bind:value={rate.date} /></Field.Field>
				<Field.Field class="w-auto"><Field.Label for="rate-value">{m.financeGroups_rate()}</Field.Label><Input id="rate-value" required inputmode="decimal" pattern={'\\d+(\\.\\d+)?'} bind:value={rate.value} /></Field.Field>
				<Field.Field class="w-auto"><Field.Label for="rate-source">{m.financeGroups_source()}</Field.Label><Input id="rate-source" required bind:value={rate.source} /></Field.Field>
				<Button type="submit" disabled={pending}>{m.financeGroups_addRate()}</Button>
			</form>
		{/if}

		<h2 class="text-lg font-semibold">{m.financeGroups_adjustments()}</h2>
		<p class="text-sm text-muted-foreground">{m.financeGroups_adjustmentsReadOnly()}</p>
	{/if}
</section>
