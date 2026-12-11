<script lang="ts">
	import { untrack } from 'svelte';
	import { invalidate } from '$app/navigation';
	import { page } from '$app/state';
	import type { MatterWorkspaceRow } from '#lib/api.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { NativeSelect } from '#lib/components/ui/native-select/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import * as Card from '#lib/components/ui/card/index.ts';
	import * as Empty from '#lib/components/ui/empty/index.ts';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import MatterEditSheet from '#lib/workflows/MatterEditSheet.svelte';
	import type { WorkflowHeroAction } from '#lib/components/WorkflowHero.svelte';
	import ClipboardCheckIcon from '@lucide/svelte/icons/clipboard-check';
	import * as m from '#lib/paraglide/messages.js';
	import { canWrite, tenantRole } from '#lib/stores/role.ts';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	let sheet = $state<ReturnType<typeof MatterEditSheet>>();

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

	async function refresh(id: string) {
		await invalidate('workspace:matters');
		return data.matters.find((row) => row.id === id);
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

	function clearFilters() {
		search = '';
		filterStage = '';
		filterLawyer = '';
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

		{#if !filtered.length}
			<!-- `empty-state` is an E2E hook, not a style. Shown instead of the table so the
					mobile card CSS does not re-layout the message. -->
			<Card.Root class="empty-state text-center text-muted-foreground p-4 md:p-6">
				<Empty.Root>
					<Empty.Header>
						<Empty.Title>
							{data.matters.length > 0
								? m.matters_noMatch({ matters: data.labels.plural.toLowerCase() })
								: m.workspace_empty({ matters: data.labels.plural.toLowerCase() })}
						</Empty.Title>
					</Empty.Header>
					{#if data.matters.length > 0}
						<Empty.Content>
							<Button variant="outline" onclick={clearFilters}>{m.workflows_clearFilters()}</Button>
						</Empty.Content>
					{/if}
				</Empty.Root>
			</Card.Root>
		{/if}

		{#if filtered.length}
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
								{#if row.outstanding_reviews > 0}
									<a
										class="inline-flex items-center gap-1 underline underline-offset-2"
										href={board(row, true)}
										aria-label={m.workspace_reviewLink({ count: row.outstanding_reviews, matter: row.name })}
									>
										<ClipboardCheckIcon size={14} aria-hidden="true" />
										{m.matters_reviewsPending({ count: row.outstanding_reviews })}
									</a>
								{:else}
									<span class="text-muted-foreground">{m.matters_reviewsPending({ count: row.outstanding_reviews })}</span>
								{/if}
							</Table.Cell>
							{#if data.canManage}
								<Table.Cell class="actions-cell">
									<Button
										variant="outline"
										size="sm"
										aria-label={m.workspace_editRow({ matter: row.name })}
										onclick={() => sheet?.edit(row)}
									>
										{m.common_edit()}
									</Button>
								</Table.Cell>
							{/if}
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		</div>
	{/if}
	</div>

	{#if data.canManage}<MatterEditSheet bind:this={sheet} tenantId={data.tenantId} {refresh} />{/if}
{/if}
