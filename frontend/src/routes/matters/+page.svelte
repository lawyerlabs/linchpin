<script lang="ts">
	import { invalidate } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type MatterWorkspaceRow, type TenantUser } from '#lib/api.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { NativeSelect } from '#lib/components/ui/native-select/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import * as Sheet from '#lib/components/ui/sheet/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import StatusBadge from '#lib/components/StatusBadge.svelte';
	import ClipboardCheckIcon from '@lucide/svelte/icons/clipboard-check';
	import * as m from '#lib/paraglide/messages.js';
	import { HttpError } from '#lib/errors.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
	let editing = $state.raw<MatterWorkspaceRow | null>(null);
	let sheetOpen = $state(false);
	let members = $state<TenantUser[]>([]);
	let membersReady = $state(false);
	let saving = $state(false);
	let failure = $state('');
	let reference = $state('');
	let date = $state('');
	let lawyer = $state('');

	// Search / filter / sort state
	let search = $state('');
	let filterStage = $state('');
	let filterLawyer = $state('');
	let sortBy = $state<'name' | 'next_key_date' | 'stage'>('next_key_date');

	// Derived filter options
	let stageOptions = $derived(
		Array.from(new Set(data.matters.map((r) => r.stage ?? ''))).sort(),
	);
	let lawyerOptions = $derived(
		Array.from(
			new Map(
				data.matters
					.filter((r) => r.responsible_lawyer_id)
					.map((r) => [r.responsible_lawyer_id!, r.responsible_lawyer_name ?? r.responsible_lawyer_id!]),
			).entries(),
		).sort((a, b) => a[1].localeCompare(b[1])),
	);

	let filtered = $derived.by(() => {
		const q = search.trim().toLowerCase();
		return data.matters
			.filter(
				(r) =>
					(!q ||
						r.name.toLowerCase().includes(q) ||
						r.reference.toLowerCase().includes(q) ||
						(r.client_name ?? '').toLowerCase().includes(q)) &&
					(!filterStage || (r.stage ?? '') === filterStage) &&
					(!filterLawyer || r.responsible_lawyer_id === filterLawyer),
			)
			.sort((a, b) => {
				if (sortBy === 'next_key_date') {
					// nulls last
					if (!a.next_key_date && !b.next_key_date) return 0;
					if (!a.next_key_date) return 1;
					if (!b.next_key_date) return -1;
					return a.next_key_date.localeCompare(b.next_key_date);
				}
				if (sortBy === 'stage') return (a.stage ?? '').localeCompare(b.stage ?? '');
				return a.name.localeCompare(b.name);
			});
	});

	function editingCurrent(row: MatterWorkspaceRow) {
		return editing === row && row.tenant_id === data.tenantId;
	}

	async function edit(row: MatterWorkspaceRow) {
		editing = row;
		reference = row.reference;
		date = row.next_key_date ?? '';
		lawyer = row.responsible_lawyer_id ?? '';
		failure = '';
		membersReady = false;
		members = [];
		sheetOpen = true;
		try {
			const [users, access] = await Promise.all([
				api.listTenantUsers(row.tenant_id),
				api.getMatterAccess(row.tenant_id, row.id),
			]);
			if (!editingCurrent(row)) return;
			members = users.filter(
				(u) =>
					u.is_active &&
					u.role !== 'viewer' &&
					u.role !== 'agent' &&
					(!access.restricted || u.role === 'owner' || access.user_ids.includes(u.user_id)),
			);
			membersReady = true;
		} catch (err) {
			if (editingCurrent(row)) failure = parseApiError(err);
		}
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (!editing || !membersReady || editing.tenant_id !== data.tenantId || saving) return;
		const row = editing;
		saving = true;
		failure = '';
		try {
			await api.setMatterMetadata(row.tenant_id, row.id, {
				reference,
				next_key_date: date || null,
				responsible_lawyer_id: lawyer || null,
				practice_area: row.practice_area,
				expected: {
					reference: row.reference,
					next_key_date: row.next_key_date,
					responsible_lawyer_id: row.responsible_lawyer_id,
					practice_area: row.practice_area,
				},
			});
			if (!editingCurrent(row)) return;
			await invalidate('workspace:matters');
			if (editingCurrent(row)) {
				editing = null;
				sheetOpen = false;
			}
		} catch (err) {
			if (!editingCurrent(row)) return;
			if (err instanceof HttpError && err.status === 409) {
				try {
					await invalidate('workspace:matters');
					if (!editingCurrent(row)) return;
					const fresh = data.matters.find((mx) => mx.id === row.id);
					if (!fresh) {
						editing = null;
						sheetOpen = false;
						return;
					}
					if (
						fresh.reference !== row.reference ||
						fresh.responsible_lawyer_id !== row.responsible_lawyer_id ||
						fresh.next_key_date !== row.next_key_date ||
						fresh.practice_area !== row.practice_area
					) {
						await edit(fresh);
						if (editingCurrent(fresh) && membersReady) failure = parseApiError(err);
						return;
					}
				} catch (refreshError) {
					membersReady = false;
					failure = parseApiError(refreshError);
					return;
				}
			}
			if (editingCurrent(row)) failure = parseApiError(err);
		} finally {
			saving = false;
		}
	}

	function board(row: MatterWorkspaceRow, pending = false) {
		const query = new URLSearchParams({ tenant: row.tenant_id, matter: row.id });
		if (pending) query.set('pending_review', 'true');
		return '/boards?' + query;
	}

	function closeSheet() {
		if (!saving) {
			sheetOpen = false;
			editing = null;
		}
	}
</script>

<svelte:head><title>{data.labels.plural}</title></svelte:head>
{#if data.tenantId === page.url.searchParams.get('tenant')}
	<div class="container flex flex-col gap-4">
		<PageHeader
			title={data.labels.plural}
			description={m.matters_listCount({ count: data.matters.length, matters: data.labels.plural.toLowerCase() })}
		/>

		<!-- Search + filter + sort toolbar -->
		<div class="flex flex-wrap gap-2">
			<Input
				type="search"
				aria-label={m.matters_search()}
				placeholder={m.matters_search()}
				bind:value={search}
				class="max-w-xs"
			/>
			<NativeSelect aria-label={m.matters_filterStage()} bind:value={filterStage}>
				<option value="">{m.matters_allStages()}</option>
				{#each stageOptions as stage (stage)}
					<option value={stage}>{stage || m.workspace_none()}</option>
				{/each}
			</NativeSelect>
			{#if lawyerOptions.length}
				<NativeSelect aria-label={m.matters_filterLawyer()} bind:value={filterLawyer}>
					<option value="">{m.matters_allLawyers()}</option>
					{#each lawyerOptions as [id, name] (id)}
						<option value={id}>{name}</option>
					{/each}
				</NativeSelect>
			{/if}
			<NativeSelect aria-label={m.matters_sortBy()} bind:value={sortBy}>
				<option value="next_key_date">{m.matters_sortKeyDate()}</option>
				<option value="name">{m.matters_sortName()}</option>
				<option value="stage">{m.matters_sortStage()}</option>
			</NativeSelect>
		</div>

		<div class="max-w-full rounded-md border">
			<Table.Root class="table-mobile-cards">
				<Table.Caption class="sr-only">{data.labels.plural}</Table.Caption>
				<Table.Header>
					<Table.Row>
						<Table.Head>{data.labels.singular}</Table.Head>
						<Table.Head>{m.workspace_reference()}</Table.Head>
						<Table.Head>{m.workspace_client()}</Table.Head>
						<Table.Head>{m.workspace_stage()}</Table.Head>
						<Table.Head>{m.workspace_lawyer()}</Table.Head>
						<Table.Head>{m.workspace_keyDate()}</Table.Head>
						<Table.Head>{m.nav_workflows()}</Table.Head>
						<Table.Head>{m.workspace_reviews()}</Table.Head>
						{#if data.canManage}<Table.Head><span class="sr-only">{m.common_edit()}</span></Table.Head>{/if}
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each filtered as row (row.id)}
						<Table.Row>
							<Table.Cell data-label={data.labels.singular}>
								<a href={`/matters/${row.id}?tenant=${data.tenantId}`}>{row.name}</a
								>{#if row.tags?.includes('sample')} <Badge variant="secondary">{m.workspace_sample()}</Badge>{/if}
							</Table.Cell>
							<Table.Cell data-label={m.workspace_reference()}>{row.reference}</Table.Cell>
							<Table.Cell data-label={m.workspace_client()}>{row.client_name}</Table.Cell>
							<Table.Cell data-label={m.workspace_stage()}>
								{#if row.stage}
									<StatusBadge status={row.stage} config={{ [row.stage]: { variant: 'info', label: row.stage } }} />
								{:else}
									<StatusBadge status={m.workspace_none()} config={{}} />
								{/if}
							</Table.Cell>
							<Table.Cell data-label={m.workspace_lawyer()}>
								{row.responsible_lawyer_name ?? m.workspace_unassigned()}
							</Table.Cell>
							<Table.Cell data-label={m.workspace_keyDate()}>
								{row.next_key_date ?? '—'}
							</Table.Cell>
							<Table.Cell data-label={m.nav_workflows()}>
								<a href={board(row)} aria-label={m.workspace_tasksFor({ matter: row.name })}>
									{m.workspace_tasks()}
								</a>
							</Table.Cell>
							<Table.Cell data-label={m.workspace_reviews()}>
								<a
									href={board(row, true)}
									aria-label={m.workspace_reviewLink({ count: row.outstanding_reviews, matter: row.name })}
									class="inline-flex items-center gap-1"
								>
									<ClipboardCheckIcon size={14} aria-hidden="true" />
									{m.matters_reviewsPending({ count: row.outstanding_reviews })}
								</a>
							</Table.Cell>
							{#if data.canManage}
								<Table.Cell class="actions-cell">
									<Button
										variant="outline"
										size="sm"
										aria-label={m.workspace_editRow({ matter: row.name })}
										onclick={() => edit(row)}
									>
										{m.common_edit()}
									</Button>
								</Table.Cell>
							{/if}
						</Table.Row>
					{:else}
						<Table.Row>
							<Table.Cell colspan={data.canManage ? 9 : 8}>
								{data.matters.length > 0
									? m.matters_noMatch()
									: m.workspace_empty({ matters: data.labels.plural.toLowerCase() })}
							</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		</div>
	</div>

	<!-- Edit sheet — escapes scroll context, clears mobile dock -->
	{#if data.canManage}
		<Sheet.Root
			open={sheetOpen}
			onOpenChange={(open) => { if (!open) closeSheet(); }}
		>
			<Sheet.Content side="right">
				<Sheet.Header>
					<Sheet.Title>{editing ? m.matters_editTitle({ matter: editing.name }) : ''}</Sheet.Title>
				</Sheet.Header>
				{#if editing}
					<form class="flex flex-col gap-4 p-4" onsubmit={save}>
						<Field.Field>
							<Field.Label for="matter-reference">{m.workspace_reference()}</Field.Label>
							<Input
								id="matter-reference"
								required
								maxlength={64}
								bind:value={reference}
							/>
						</Field.Field>
						<Field.Field>
							<Field.Label for="matter-lawyer">{m.workspace_lawyer()}</Field.Label>
							<NativeSelect
								id="matter-lawyer"
								bind:value={lawyer}
								disabled={!membersReady}
							>
								<option value="">{m.workspace_unassigned()}</option>
								{#each members as member (member.user_id)}
									<option value={member.user_id}>{member.name || member.user_id}</option>
								{/each}
							</NativeSelect>
						</Field.Field>
						<Field.Field>
							<Field.Label for="matter-date">{m.workspace_keyDate()}</Field.Label>
							<Input
								id="matter-date"
								type="date"
								bind:value={date}
							/>
						</Field.Field>
						{#if failure}<p role="alert" class="text-sm text-destructive">{failure}</p>{/if}
						<Sheet.Footer>
							<Button type="submit" disabled={saving || !membersReady}>{m.common_save()}</Button>
							<Button
								type="button"
								variant="outline"
								disabled={saving}
								onclick={closeSheet}
							>
								{m.common_cancel()}
							</Button>
						</Sheet.Footer>
					</form>
				{/if}
			</Sheet.Content>
		</Sheet.Root>
	{/if}
{/if}
