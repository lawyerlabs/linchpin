<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { getMemberships, tenantRole } from '#lib/stores/role.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
	import { confirmAction } from '#lib/stores/confirm.svelte.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { canManageGroups } from '../access.ts';
	import { groupError, groupsApi, type Group } from './api.ts';

	let tenantId = $derived(page.url.searchParams.get('tenant') ?? '');
	let canManage = $derived(canManageGroups($tenantRole, $writableModules));
	// Only firms the API lists for this person, and only those they own: groups need an owner of every firm.
	let firms = $state<{ id: string; name: string }[]>([]);
	let groups = $state<Group[]>([]);
	let loading = $state(false);
	let error = $state('');
	let pending = $state(false);
	let name = $state('');
	let currency = $state('CAD');
	let members = $state<string[]>([]);
	let editing = $state<{ id: string; name: string; members: string[] } | null>(null);

	const firmName = (id: string) => firms.find((f) => f.id === id)?.name ?? m.financeGroups_firmNotListed();
	const query = (id: string) => `${encodeURIComponent(id)}?tenant=${encodeURIComponent(tenantId)}`;

	let seq = 0;
	async function load() {
		const run = ++seq;
		const tenant = tenantId;
		if (!tenant) return;
		loading = true;
		try {
			const [list, memberships] = await Promise.all([groupsApi.list(tenant), getMemberships()]);
			if (run !== seq) return;
			groups = list ?? [];
			firms = memberships.filter((x) => x.role === 'owner').map((x) => ({ id: x.tenant.id, name: x.tenant.name }));
			error = '';
		} catch (err) {
			if (run === seq) {
				groups = [];
				firms = [];
				editing = null;
				error = groupError(err);
			}
		} finally {
			if (run === seq) loading = false;
		}
	}

	$effect(() => {
		tenantId;
		untrack(() => {
			groups = [];
			editing = null;
			error = '';
			load();
		});
	});

	async function act(fn: () => Promise<unknown>) {
		pending = true;
		error = '';
		try {
			await fn();
			await load();
			return true;
		} catch (err) {
			groups = [];
			firms = [];
			editing = null;
			error = groupError(err);
			return false;
		} finally {
			pending = false;
		}
	}

	async function create(event: SubmitEvent) {
		event.preventDefault();
		if (members.length < 2) { error = m.financeGroups_needTwo(); return; }
		if (await act(() => groupsApi.create(tenantId, { name: name.trim(), reporting_currency: currency.trim().toUpperCase(), firm_ids: members }))) {
			name = '';
			members = [];
		}
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		const edit = editing;
		if (!edit) return;
		if (edit.members.length < 2) { error = m.financeGroups_needTwo(); return; }
		if (await act(() => groupsApi.update(tenantId, edit.id, { name: edit.name.trim(), firm_ids: edit.members }))) editing = null;
	}

	async function remove(group: Group) {
		if (!(await confirmAction({ title: m.financeGroups_delete(), body: m.financeGroups_confirmDelete({ name: group.name }), confirmLabel: m.financeGroups_delete(), destructive: true }))) return;
		await act(() => groupsApi.remove(tenantId, group.id));
	}
</script>

{#snippet firmPicker(idPrefix: string, selected: string[], set: (next: string[]) => void)}
	<fieldset class="space-y-1">
		<legend class="text-sm font-medium">{m.financeGroups_members()}</legend>
		{#each firms as firm (firm.id)}
			<label class="flex items-center gap-2 text-sm" for={`${idPrefix}-${firm.id}`}>
				<input id={`${idPrefix}-${firm.id}`} type="checkbox" checked={selected.includes(firm.id)}
					onchange={(e) => set(e.currentTarget.checked ? [...selected, firm.id] : selected.filter((x) => x !== firm.id))} />
				{firm.name}
			</label>
		{:else}<p class="text-sm text-muted-foreground">{m.financeGroups_noFirms()}</p>{/each}
	</fieldset>
{/snippet}

<section class="mx-auto max-w-5xl space-y-6 px-4 py-6">
	<h1 class="text-2xl font-semibold">{m.financeGroups_title()}</h1>
	<p class="text-sm text-muted-foreground">{m.financeGroups_intro()}</p>

	{#if error}<Alert.Root variant="destructive"><Alert.Description>{error}</Alert.Description></Alert.Root>{/if}

	{#if !tenantId}<p>{m.financeReports_workspace()}</p>
	{:else if loading && !groups.length}<p role="status">{m.financeGroups_loading()}</p>
	{:else}
		{#if groups.length}
			<Table.Root aria-label={m.financeGroups_title()}>
				<Table.Header><Table.Row>
					<Table.Head scope="col">{m.common_name()}</Table.Head>
					<Table.Head scope="col">{m.financeGroups_currency()}</Table.Head>
					<Table.Head scope="col">{m.financeGroups_members()}</Table.Head>
					<Table.Head scope="col"><span class="sr-only">{m.common_actions()}</span></Table.Head>
				</Table.Row></Table.Header>
				<Table.Body>
					{#each groups as group (group.id)}
						<Table.Row>
							<Table.Cell>{group.name}</Table.Cell>
							<Table.Cell>{group.reporting_currency}</Table.Cell>
							<Table.Cell>{group.firms.map((f) => firmName(f.tenant_id)).join(', ')}</Table.Cell>
							<Table.Cell class="space-x-2 whitespace-nowrap">
								<a class="text-sm underline" href={`/finance/groups/${query(group.id)}`}>{m.financeGroups_settingsLink({ name: group.name })}</a>
								<a class="text-sm underline" href={`/finance/groups/${encodeURIComponent(group.id)}/reports?tenant=${encodeURIComponent(tenantId)}`}>{m.financeGroups_reportsLink({ name: group.name })}</a>
								{#if canManage}
									<Button size="sm" variant="outline" disabled={pending} onclick={() => (editing = { id: group.id, name: group.name, members: group.firms.map((f) => f.tenant_id) })}>{m.financeGroups_edit({ name: group.name })}</Button>
									<Button size="sm" variant="destructive" disabled={pending} onclick={() => remove(group)}>{m.financeGroups_deleteNamed({ name: group.name })}</Button>
								{/if}
							</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		{:else}<p>{m.financeGroups_empty()}</p>{/if}

		{#if canManage && editing}
			<form class="space-y-3 rounded-lg border p-4" onsubmit={save} aria-label={m.financeGroups_editTitle()}>
				<h2 class="text-lg font-semibold">{m.financeGroups_editTitle()}</h2>
				<Field.Field><Field.Label for="group-edit-name">{m.common_name()}</Field.Label><Input id="group-edit-name" required bind:value={editing.name} /></Field.Field>
				{@render firmPicker('group-edit', editing.members, (next) => { if (editing) editing.members = next; })}
				<div class="flex gap-2"><Button type="submit" disabled={pending}>{m.common_save()}</Button><Button type="button" variant="outline" onclick={() => (editing = null)}>{m.common_cancel()}</Button></div>
			</form>
		{/if}

		{#if canManage}
			<form class="space-y-3 rounded-lg border p-4" onsubmit={create} aria-label={m.financeGroups_create()}>
				<h2 class="text-lg font-semibold">{m.financeGroups_create()}</h2>
				<Field.Field><Field.Label for="group-name">{m.common_name()}</Field.Label><Input id="group-name" required bind:value={name} /></Field.Field>
				<Field.Field><Field.Label for="group-currency">{m.financeGroups_currency()}</Field.Label><Input id="group-currency" required maxlength={3} bind:value={currency} /></Field.Field>
				{@render firmPicker('group-new', members, (next) => (members = next))}
				<Button type="submit" disabled={pending}>{m.financeGroups_create()}</Button>
			</form>
		{:else}<p class="text-sm text-muted-foreground">{m.financeGroups_ownerOnly()}</p>{/if}
	{/if}
</section>
