<script lang="ts">
	import { invalidate } from '$app/navigation';
	import { api, type Contact, type MatterTask, type TaskPage } from '#lib/api.ts';
	import WorkspaceFiles from '#lib/files/WorkspaceFiles.svelte';
	import MatterActivity from '#lib/workflows/MatterActivity.svelte';
	import MatterEditSheet from '#lib/workflows/MatterEditSheet.svelte';
	import TaskCardBody from '#lib/workflows/TaskCardBody.svelte';
	import { todayInTimezone } from '#lib/workflows/labels.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Skeleton } from '#lib/components/ui/skeleton/index.ts';
	import * as Tabs from '#lib/components/ui/tabs/index.ts';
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
	let upcoming = $state<{ status: 'loading' | 'ready' | 'failed'; page?: TaskPage }>({ status: 'loading' });

	$effect(() => recordMatterVisit(data.tenantId, matter.id));

	let taskRequest = 0;
	function loadTasks(tenant: string, id: string) {
		const request = ++taskRequest;
		const isCurrent = () => request === taskRequest && tenant === data.tenantId && id === matter.id;
		tasks = { status: 'loading' };
		api.listMatterTasks(tenant, id, { incomplete: true, limit: PREVIEW }).then(
			(page) => isCurrent() && (tasks = { status: 'ready', page }),
			() => isCurrent() && (tasks = { status: 'failed' }),
		);
	}

	// Separate date floor keeps overdue tasks from crowding upcoming dates out of the preview.
	let upcomingRequest = 0;
	function loadUpcoming(tenant: string, id: string, today: string) {
		const request = ++upcomingRequest;
		const isCurrent = () => request === upcomingRequest && tenant === data.tenantId && id === matter.id;
		upcoming = { status: 'loading' };
		api.listMatterTasks(tenant, id, { incomplete: true, due_after: today, limit: PREVIEW }).then(
			(page) => isCurrent() && (upcoming = { status: 'ready', page }),
			() => isCurrent() && (upcoming = { status: 'failed' }),
		);
	}
	$effect(() => {
		loadTasks(data.tenantId, matter.id);
		loadUpcoming(data.tenantId, matter.id, todayInTimezone(data.timezone));
		return () => { taskRequest++; upcomingRequest++; };
	});

	let activeTab = $state('matter');
	type ClientState =
		| { status: 'idle' | 'loading' | 'failed'; key: string }
		| { status: 'ready'; key: string; contact: Contact };
	let client = $state<ClientState>({ status: 'idle', key: '' });

	let clientRequest = 0;
	function loadClient(tenant: string, contactId: string) {
		const key = tenant + ':' + contactId;
		const request = ++clientRequest;
		const isCurrent = () => request === clientRequest && tenant === data.tenantId && contactId === matter.contact_id;
		client = { status: 'loading', key };
		api.getContact(tenant, contactId).then(
			(contact) => isCurrent() && (client = { status: 'ready', key, contact }),
			() => isCurrent() && (client = { status: 'failed', key }),
		);
	}
	// Lazy: fetch the linked client the first time the Client details tab opens for this tenant+contact.
	$effect(() => {
		if (activeTab !== 'client' || !matter.contact_id) return;
		if (client.key !== data.tenantId + ':' + matter.contact_id) loadClient(data.tenantId, matter.contact_id);
	});
	let clientCurrent = $derived(client.key === data.tenantId + ':' + matter.contact_id);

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

<div class="grid items-start gap-6 lg:grid-cols-2">
	<Tabs.Root bind:value={activeTab}>
		<Tabs.List aria-label={m.workspace_detailsTabs()}>
			<Tabs.Trigger value="matter">{m.workspace_detailsTab()}</Tabs.Trigger>
			<Tabs.Trigger value="client">{m.workspace_clientTab()}</Tabs.Trigger>
		</Tabs.List>

		<Tabs.Content value="matter">
			<dl class="grid gap-x-6 gap-y-3 rounded-lg border p-4 sm:grid-cols-2">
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
		</Tabs.Content>

		<Tabs.Content value="client">
			{#if !matter.contact_id}
				<p class="text-muted-foreground text-sm">{m.workspace_noClient({ matter: data.labels.singular.toLowerCase() })}</p>
			{:else if client.status === 'ready' && clientCurrent}
				<dl class="grid gap-x-6 gap-y-3 rounded-lg border p-4 sm:grid-cols-2">
					<div class="grid gap-1">
						<dt class="text-muted-foreground text-xs">{m.workspace_client()}</dt>
						<dd><a class="underline" href={withTenant(`/contacts/${client.contact.id}/matters`, data.tenantId)}>{client.contact.name}</a></dd>
					</div>
					{#if client.contact.email}
						<div class="grid gap-1">
							<dt class="text-muted-foreground text-xs">{m.common_email()}</dt>
							<dd><a class="underline" href={`mailto:${client.contact.email}`}>{client.contact.email}</a></dd>
						</div>
					{/if}
					{#if client.contact.phone}
						<div class="grid gap-1">
							<dt class="text-muted-foreground text-xs">{m.common_phone()}</dt>
							<dd>{client.contact.phone}</dd>
						</div>
					{/if}
					{#if client.contact.address_line1 || client.contact.address_line2 || client.contact.city || client.contact.postal_code}
						<div class="grid gap-1">
							<dt class="text-muted-foreground text-xs">{m.common_address()}</dt>
							<dd class="whitespace-pre-line">{[client.contact.address_line1, client.contact.address_line2, [client.contact.city, client.contact.postal_code].filter(Boolean).join(' '), client.contact.country_code].filter(Boolean).join('\n')}</dd>
						</div>
					{/if}
					{#if client.contact.notes}
						<div class="grid gap-1 sm:col-span-2">
							<dt class="text-muted-foreground text-xs">{m.documents_notesLabel()}</dt>
							<dd class="whitespace-pre-line">{client.contact.notes}</dd>
						</div>
					{/if}
				</dl>
			{:else if client.status === 'failed' && clientCurrent}
				<p role="alert" class="flex flex-wrap items-center gap-2 text-sm">
					{m.workspace_clientFailed()}
					<Button variant="outline" size="sm" onclick={() => loadClient(data.tenantId, matter.contact_id)}>{m.common_retry()}</Button>
				</p>
			{:else}
				<div class="grid gap-2" role="status" aria-label={m.common_loading()}>
					<Skeleton class="h-12 w-full" />
					<Skeleton class="h-12 w-full" />
				</div>
			{/if}
		</Tabs.Content>
	</Tabs.Root>

	<div class="flex flex-col gap-6">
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
				<Button variant="outline" size="sm" onclick={() => loadTasks(data.tenantId, matter.id)}>{m.common_retry()}</Button>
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

	<section aria-labelledby="matter-upcoming-heading" class="flex flex-col gap-2">
		<header class="flex flex-wrap items-center justify-between gap-2">
			<h2 id="matter-upcoming-heading" class="text-lg font-semibold">{m.workspace_upcomingTitle()}</h2>
			<a class="text-sm underline" href={board}>{m.workspace_allTasks()}</a>
		</header>
		<p class="text-muted-foreground text-xs">{m.workspace_upcomingHint()}</p>
		{#if upcoming.status === 'loading'}
			<div class="grid gap-2" role="status" aria-label={m.common_loading()}>
				<Skeleton class="h-8 w-full" />
				<Skeleton class="h-8 w-full" />
			</div>
		{:else if upcoming.status === 'failed'}
			<p role="alert" class="flex flex-wrap items-center gap-2 text-sm">
				{m.workspace_upcomingFailed()}
				<Button variant="outline" size="sm" onclick={() => loadUpcoming(data.tenantId, matter.id, todayInTimezone(data.timezone))}>{m.common_retry()}</Button>
			</p>
		{:else if !upcoming.page?.items.length}
			<p class="text-muted-foreground text-sm">{m.workspace_upcomingEmpty()}</p>
		{:else}
			<ul class="grid gap-1">
				{#each upcoming.page.items as task (task.id)}
					<li class="flex items-baseline justify-between gap-2 text-sm">
						<a class="min-w-0 underline-offset-2 hover:underline" href={taskHref(task)}>{task.title}</a>
						{#if task.due_date}
							<time class="text-muted-foreground shrink-0 text-xs" datetime={task.due_date}>{formatDate(task.due_date)}</time>
						{/if}
					</li>
				{/each}
			</ul>
			{#if upcoming.page.total > upcoming.page.items.length}
				<a class="text-sm underline" href={board}>{m.workspace_moreTasks({ count: upcoming.page.total - upcoming.page.items.length })}</a>
			{/if}
		{/if}
	</section>
	</div>
</div>

{#key data.tenantId + matter.id}
		<WorkspaceFiles tenantId={data.tenantId} scope={{type: 'matter', id: matter.id, name: matter.name}} />
		<MatterActivity tenantId={data.tenantId} matterId={matter.id} />
	{/key}
</div>

{#if canManage}<MatterEditSheet bind:this={sheet} tenantId={data.tenantId} {refresh} />{/if}
