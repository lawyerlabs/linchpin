<script lang="ts">
	import { untrack } from 'svelte';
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
	import type { WorkflowHeroAction } from '#lib/components/WorkflowHero.svelte';
	import ClipboardCheckIcon from '@lucide/svelte/icons/clipboard-check';
	import * as m from '#lib/paraglide/messages.js';
	import { HttpError } from '#lib/errors.ts';
	import { canWrite, tenantRole } from '#lib/stores/role.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// ── Edit sheet state ──────────────────────────────────────────────────────
	let editing = $state.raw<MatterWorkspaceRow | null>(null);
	let sheetOpen = $state(false);
	let members = $state<TenantUser[]>([]);
	let membersReady = $state(false);
	let saving = $state(false);
	let failure = $state('');
	let reference = $state('');
	let date = $state('');
	let lawyer = $state('');

	// ── Search / filter / sort state ─────────────────────────────────────────
	const STAGE_NONE = '__none__';
	const UNASSIGNED = '__unassigned__';
	let search = $state('');
	let filterStage = $state('');
	let filterLawyer = $state('');
	let sortBy = $state<'name' | 'next_key_date' | 'stage'>('next_key_date');

	// Reset filters and close sheet when the tenant actually changes (not on same-tenant data refresh)
	let prevTenantId = $state(untrack(() => data.tenantId));
	$effect(() => {
		const tid = data.tenantId;
		if (tid === prevTenantId) return;
		prevTenantId = tid;
		search = '';
		filterStage = '';
		filterLawyer = '';
		sheetOpen = false;
		editing = null;
	});

	// ── Derived filter options ────────────────────────────────────────────────
	let stageOptions = $derived(
		Array.from(new Set(data.matters.map((r) => r.stage ?? STAGE_NONE))).sort((a, b) => {
			if (a === STAGE_NONE) return 1;
			if (b === STAGE_NONE) return -1;
			return a.localeCompare(b);
		}),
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

	// Reset lawyer filter when the select hides (no lawyers) or selected ID disappears
	$effect(() => {
		if (!filterLawyer) return;
		const hidden = !lawyerOptions.length;
		const gone = filterLawyer !== UNASSIGNED && !lawyerOptions.some(([id]) => id === filterLawyer);
		if (hidden || gone) filterLawyer = '';
	});

	let filtered = $derived.by(() => {
		const q = search.trim().toLowerCase();
		return data.matters
			.filter((r) => {
				const rStage = r.stage ?? STAGE_NONE;
				return (
					(!q ||
						r.name.toLowerCase().includes(q) ||
						r.reference.toLowerCase().includes(q) ||
						r.client_name.toLowerCase().includes(q)) &&
					(!filterStage || rStage === filterStage) &&
					(!filterLawyer ||
						(filterLawyer === UNASSIGNED ? !r.responsible_lawyer_id : r.responsible_lawyer_id === filterLawyer))
				);
			})
			.sort((a, b) => {
				if (sortBy === 'next_key_date') {
					if (!a.next_key_date && !b.next_key_date) return 0;
					if (!a.next_key_date) return 1;
					if (!b.next_key_date) return -1;
					return a.next_key_date.localeCompare(b.next_key_date);
				}
				if (sortBy === 'stage') {
					const sa = a.stage ?? '';
					const sb = b.stage ?? '';
					if (!sa && !sb) return 0;
					if (!sa) return 1;
					if (!sb) return -1;
					return sa.localeCompare(sb);
				}
				// name is non-nullable per the API type
				return a.name.localeCompare(b.name);
			});
	});

	// ── Edit helpers ──────────────────────────────────────────────────────────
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
			if (editingCurrent(row)) sheetOpen = false;
			// editing cleared after close animation via onOpenChangeComplete
		} catch (err) {
			if (!editingCurrent(row)) return;
			if (err instanceof HttpError && err.status === 409) {
				try {
					await invalidate('workspace:matters');
					if (!editingCurrent(row)) return;
					const fresh = data.matters.find((mx) => mx.id === row.id);
					if (!fresh) {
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

	// Called by Sheet after the close animation finishes — safe to blank the panel
	function onSheetClosed() {
		editing = null;
	}

	// ignore close requests (Esc/overlay) while saving
	function setSheetOpen(open: boolean) {
		if (!open && saving) return;
		sheetOpen = open;
	}

	// Matters are created from a contact's page, so this navigates to the contacts list.
	// canWrite(null) is true while the role loads, so wait for the resolved role first.
	let createActions = $derived<WorkflowHeroAction[]>(
		$tenantRole !== null && $canWrite('contacts')
			? [
					{
						label: m.matters_chooseContact({ matter: data.labels.singular.toLowerCase() }),
						href: `/contacts?${new URLSearchParams({ tenant: data.tenantId })}`,
						variant: 'secondary',
					},
				]
			: [],
	);

	function board(row: MatterWorkspaceRow, pending = false) {
		const query = new URLSearchParams({ tenant: row.tenant_id, matter: row.id });
		if (pending) query.set('pending_review', 'true');
		return '/boards?' + query;
	}
</script>

<svelte:head><title>{data.labels.plural}</title></svelte:head>
{#if data.tenantId === page.url.searchParams.get('tenant')}
	<div class="container flex flex-col gap-4">
		<PageHeader
			title={data.labels.plural}
			description={m.matters_listCount({
				count: data.matters.length,
				matter: data.labels.singular.toLowerCase(),
				matters: data.labels.plural.toLowerCase(),
			})}
			actions={createActions}
		/>

		<!-- Search + filter + sort toolbar -->
		<div class="flex flex-wrap gap-2">
			<Input
				type="search"
				aria-label={m.matters_search({ matters: data.labels.plural.toLowerCase() })}
				placeholder={m.matters_search({ matters: data.labels.plural.toLowerCase() })}
				bind:value={search}
				class="max-w-xs"
			/>
			<NativeSelect aria-label={m.matters_filterStage()} bind:value={filterStage}>
				<option value="">{m.matters_allStages()}</option>
				{#each stageOptions as stage (stage)}
					<option value={stage}>{stage === STAGE_NONE ? m.workspace_stageNotSet() : stage}</option>
				{/each}
			</NativeSelect>
			{#if lawyerOptions.length}
				<NativeSelect aria-label={m.matters_filterLawyer()} bind:value={filterLawyer}>
					<option value="">{m.matters_allLawyers()}</option>
					<option value={UNASSIGNED}>{m.workspace_unassigned()}</option>
					{#each lawyerOptions as [id, name] (id)}
						<option value={id}>{name}</option>
					{/each}
				</NativeSelect>
			{/if}
			<NativeSelect aria-label={m.matters_sortBy()} bind:value={sortBy}>
				<option value="next_key_date">{m.workspace_keyDate()}</option>
				<option value="name">{m.matters_sortName()}</option>
				<option value="stage">{m.matters_sortStage()}</option>
			</NativeSelect>
		</div>

		<div class="max-w-full rounded-md border">
			<!-- Headers and cells wrap (shadcn defaults to nowrap) so all columns fit beside the sidebar at 1280px. -->
			<Table.Root class="table-mobile-cards">
				<Table.Caption class="sr-only">{data.labels.plural}</Table.Caption>
				<Table.Header>
					<Table.Row>
						<Table.Head class="whitespace-normal">{data.labels.singular}</Table.Head>
						<Table.Head class="whitespace-normal">{m.workspace_reference()}</Table.Head>
						<Table.Head class="whitespace-normal">{m.workspace_client()}</Table.Head>
						<Table.Head class="whitespace-normal">{m.workspace_stage()}</Table.Head>
						<Table.Head class="whitespace-normal">{m.workspace_lawyer()}</Table.Head>
						<Table.Head class="whitespace-normal">{m.workspace_keyDate()}</Table.Head>
						<Table.Head class="whitespace-normal">{m.nav_workflows()}</Table.Head>
						<Table.Head class="whitespace-normal">{m.workspace_reviews()}</Table.Head>
						{#if data.canManage}<Table.Head class="whitespace-normal"><span class="sr-only">{m.common_edit()}</span></Table.Head>{/if}
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each filtered as row (row.id)}
						<Table.Row>
							<th scope="row" data-slot="table-cell" class="matter-title-cell min-w-40 max-w-64 p-2 align-middle whitespace-normal" data-label={data.labels.singular}>
								<a class="underline underline-offset-2" href={`/matters/${row.id}?tenant=${data.tenantId}`}>{row.name}</a
								>{#if row.tags?.includes('sample')} <Badge variant="secondary">{m.workspace_sample()}</Badge>{/if}
							</th>
							<Table.Cell data-label={m.workspace_reference()}>{row.reference}</Table.Cell>
							<Table.Cell class="whitespace-normal" data-label={m.workspace_client()}>{row.client_name}</Table.Cell>
							<Table.Cell class="whitespace-normal" data-label={m.workspace_stage()}>
								{#if row.stage}
									<Badge variant="secondary">{row.stage}</Badge>
								{:else}
									<Badge variant="outline" class="text-muted-foreground">{m.workspace_stageNotSet()}</Badge>
								{/if}
							</Table.Cell>
							<Table.Cell class="whitespace-normal" data-label={m.workspace_lawyer()}>
								{row.responsible_lawyer_name ?? m.workspace_unassigned()}
							</Table.Cell>
							<Table.Cell data-label={m.workspace_keyDate()}>
								{row.next_key_date ?? m.workspace_none()}
							</Table.Cell>
							<Table.Cell class="whitespace-normal" data-label={m.nav_workflows()}>
								<a class="underline underline-offset-2" href={board(row)} aria-label={m.workspace_tasksFor({ matter: row.name })}>
									{m.workspace_tasks()}
								</a>
							</Table.Cell>
							<Table.Cell class="whitespace-normal" data-label={m.workspace_reviews()}>
								<a
									class="inline-flex items-center gap-1 underline underline-offset-2"
									href={board(row, true)}
									aria-label={m.workspace_reviewLink({ count: row.outstanding_reviews, matter: row.name })}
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
									? m.matters_noMatch({ matters: data.labels.plural.toLowerCase() })
									: m.workspace_empty({ matters: data.labels.plural.toLowerCase() })}
							</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		</div>
	</div>

	<!-- Edit sheet — escapes scroll context, clears mobile dock -->
	{#if data.canManage && editing?.tenant_id === data.tenantId}
		<Sheet.Root
			bind:open={() => sheetOpen, setSheetOpen}
			onOpenChangeComplete={(open) => { if (!open) onSheetClosed(); }}
		>
			<Sheet.Content side="right">
				<Sheet.Header>
					<Sheet.Title>{m.workspace_editRow({ matter: editing.name })}</Sheet.Title>
					<Sheet.Description>{editing.reference} · {editing.client_name ?? ''}</Sheet.Description>
				</Sheet.Header>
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
							onclick={() => { sheetOpen = false; }}
						>
							{m.common_cancel()}
						</Button>
					</Sheet.Footer>
				</form>
			</Sheet.Content>
		</Sheet.Root>
	{/if}
{/if}
