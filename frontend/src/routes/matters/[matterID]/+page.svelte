<script lang="ts">
	import { invalidate } from '$app/navigation';
	import { api, type MatterTask, type TaskPage } from '#lib/api.ts';
	import WorkspaceFiles from '#lib/files/WorkspaceFiles.svelte';
	import MatterActivity from '#lib/workflows/MatterActivity.svelte';
	import MatterEditSheet from '#lib/workflows/MatterEditSheet.svelte';
	import TaskCardBody from '#lib/workflows/TaskCardBody.svelte';
	import { todayInTimezone } from '#lib/workflows/labels.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Skeleton } from '#lib/components/ui/skeleton/index.ts';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { withTenant } from '#lib/components/shell/nav.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import { formatDate } from '#lib/utils/formatting.ts';
	import { recordMatterVisit } from '#lib/workflows/recentMatters.ts';
	import type { PageData } from './$types';

	const PREVIEW = 5;
	let { data }: { data: PageData } = $props();
	let matter = $derived(data.matter);
	let board = $derived(withTenant('/boards?matter=' + matter.id, data.tenantId));
	let canManage = $derived($tenantRole === 'owner' || $tenantRole === 'admin');
	let sheet = $state<ReturnType<typeof MatterEditSheet>>();
	let tasks = $state<{ status: 'loading' | 'ready' | 'failed'; page?: TaskPage }>({ status: 'loading' });

	$effect(() => recordMatterVisit(data.tenantId, matter.id));

	function loadTasks(tenant: string, id: string, isCurrent: () => boolean) {
		tasks = { status: 'loading' };
		api.listMatterTasks(tenant, id, { incomplete: true, limit: PREVIEW }).then(
			(page) => isCurrent() && (tasks = { status: 'ready', page }),
			() => isCurrent() && (tasks = { status: 'failed' }),
		);
	}
	$effect(() => {
		let current = true;
		loadTasks(data.tenantId, matter.id, () => current);
		return () => (current = false);
	});

	async function refresh() {
		await invalidate('workspace:matter');
		return data.matter;
	}
	const taskHref = (task: MatterTask) => withTenant(`/boards?matter=${task.matter_id}&task=${task.id}`, data.tenantId);
</script>

<svelte:head><title>{matter.name} · {data.labels.plural}</title></svelte:head>
<div class="container flex flex-col gap-6">
	<PageHeader
		title={matter.name}
		backHref={withTenant('/matters', data.tenantId)}
		backLabel={data.labels.plural}
		eyebrow={matter.reference}
		badgeLabel={matter.tags?.includes('sample') ? m.workspace_sample() : undefined}
	>
		{#snippet actions()}
			{#if canManage}
				<Button variant="outline" onclick={() => sheet?.edit(matter)}>{m.common_edit()}</Button>
			{/if}
		{/snippet}
	</PageHeader>

	<dl class="grid gap-x-6 gap-y-3 rounded-lg border p-4 sm:grid-cols-2 lg:grid-cols-4">
		<div class="grid gap-1">
			<dt class="text-muted-foreground text-xs">{m.workspace_client()}</dt>
			<dd>
				{#if matter.client_name}
					<a class="underline" href={withTenant(`/contacts/${matter.contact_id}/matters`, data.tenantId)}>{matter.client_name}</a>
				{:else}
					<span class="text-muted-foreground">{m.workspace_none()}</span>
				{/if}
			</dd>
		</div>
		<div class="grid gap-1">
			<dt class="text-muted-foreground text-xs">{m.workspace_stage()}</dt>
			<dd>
				{#if matter.stage}
					<Badge variant="secondary">{matter.stage}</Badge>
				{:else}
					<span class="text-muted-foreground">{m.workspace_stageNotSet()}</span>
				{/if}
			</dd>
		</div>
		<div class="grid gap-1">
			<dt class="text-muted-foreground text-xs">{m.workspace_lawyer()}</dt>
			<dd class={matter.responsible_lawyer_name ? '' : 'text-muted-foreground'}>
				{matter.responsible_lawyer_name ?? m.workspace_unassigned()}
			</dd>
		</div>
		<div class="grid gap-1">
			<dt class="text-muted-foreground text-xs">{m.workspace_keyDate()}</dt>
			<dd>
				{#if matter.next_key_date}
					<time datetime={matter.next_key_date}>{formatDate(matter.next_key_date)}</time>
				{:else}
					<span class="text-muted-foreground">{m.workspace_none()}</span>
				{/if}
			</dd>
		</div>
	</dl>

	<section aria-labelledby="matter-tasks-heading" class="flex flex-col gap-3">
		<header class="flex flex-wrap items-center justify-between gap-2">
			<h2 id="matter-tasks-heading" class="text-lg font-semibold">{m.workspace_openTasks()}</h2>
			<div class="flex flex-wrap gap-2">
				{#if matter.outstanding_reviews}
					<Button variant="outline" size="sm" href={board + '&pending_review=true'}>
						{m.workspace_reviews()} ({matter.outstanding_reviews})
					</Button>
				{/if}
				<Button variant="outline" size="sm" href={board}>{m.workspace_allTasks()}</Button>
			</div>
		</header>
		{#if tasks.status === 'loading'}
			<div class="grid gap-2" role="status" aria-label={m.common_loading()}>
				<Skeleton class="h-12 w-full" />
				<Skeleton class="h-12 w-full" />
			</div>
		{:else if tasks.status === 'failed'}
			<p role="alert" class="flex flex-wrap items-center gap-2 text-sm">
				{m.workspace_tasksFailed()}
				<Button variant="outline" size="sm" onclick={() => loadTasks(data.tenantId, matter.id, () => true)}>{m.common_retry()}</Button>
			</p>
		{:else if !tasks.page?.items.length}
			<p class="text-muted-foreground text-sm">{m.workspace_noOpenTasks({ matter: data.labels.singular.toLowerCase() })}</p>
		{:else}
			<ul class="grid gap-2">
				{#each tasks.page.items as task (task.id)}
					<li class="bg-card overflow-hidden rounded-lg border">
						<a href={taskHref(task)} class="hover:bg-accent focus-visible:ring-ring block p-2 no-underline focus-visible:ring-2">
							<TaskCardBody {task} matterName={matter.name} reference={matter.reference}
								assignee={m.workflows_unassigned()} today={todayInTimezone(data.timezone)} />
						</a>
					</li>
				{/each}
			</ul>
			{#if tasks.page.total > tasks.page.items.length}
				<a class="text-sm underline" href={board}>{m.workspace_moreTasks({ count: tasks.page.total - tasks.page.items.length })}</a>
			{/if}
		{/if}
	</section>

	{#key data.tenantId + matter.id}
		<WorkspaceFiles tenantId={data.tenantId} scope={{type: 'matter', id: matter.id, name: matter.name}} />
		<MatterActivity tenantId={data.tenantId} matterId={matter.id} />
	{/key}
</div>

{#if canManage}<MatterEditSheet bind:this={sheet} tenantId={data.tenantId} {refresh} />{/if}
