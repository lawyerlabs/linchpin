<script lang="ts">
	/**
	 * Today's personal panels (ADR-009): my due and overdue tasks, drafts waiting for my review,
	 * and the matters I opened last. Every list and count comes from the API's access-checked
	 * queries, so nothing counts records the viewer cannot see (#127).
	 */
	import { api, type MatterTask, type MatterWorkspaceRow, type TaskPage } from '#lib/api.ts';
	import DashboardRail from '#lib/components/DashboardRail.svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import TaskCardBody from './TaskCardBody.svelte';
	import TaskCardFooter, { type CardMark } from './TaskCardFooter.svelte';
	import { todayInTimezone } from './labels';
	import { can } from '#lib/utils/permissions.ts';
	import * as Card from '#lib/components/ui/card/index.ts';
	import { Skeleton } from '#lib/components/ui/skeleton/index.ts';
	import { withTenant } from '#lib/components/shell/nav.ts';
	import { tenantMatterLabels } from '#lib/stores/role.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import CheckCircle2 from '@lucide/svelte/icons/check-circle-2';
	import FolderOpen from '@lucide/svelte/icons/folder-open';
	import Inbox from '@lucide/svelte/icons/inbox';

	import * as m from '#lib/paraglide/messages.js';
	import { recentMatterIds } from './recentMatters';

	const PREVIEW = 5;
	const emptyPage: TaskPage = { items: [], total: 0, limit: PREVIEW, offset: 0 };

	let { tenantId, timezone, role, focusId, onOpenTask, onFocusRestored }: {
		tenantId: string;
		timezone?: string | null;
		role?: string;
		focusId?: string;
		onOpenTask?: (href: string, taskId: string, focusId: string) => void;
		onFocusRestored?: () => void;
	} = $props();

	type Panel<T> = { status: 'loading' | 'ready' | 'error'; data: T };
	let deadlines = $state<Panel<{ overdue: TaskPage; upcoming: TaskPage }>>({
		status: 'loading',
		data: { overdue: emptyPage, upcoming: emptyPage }
	});
	let reviews = $state<Panel<TaskPage>>({ status: 'loading', data: emptyPage });
	let matters = $state<Panel<MatterWorkspaceRow[]>>({ status: 'loading', data: [] });

	let mattersById = $derived(new Map(matters.data.map((matter) => [matter.id, matter])));
	let recent = $derived(
		recentMatterIds(tenantId)
			.map((id) => mattersById.get(id))
			.filter((matter): matter is MatterWorkspaceRow => Boolean(matter))
	);
	let pluralLower = $derived($tenantMatterLabels.plural.toLocaleLowerCase());

	async function settle<T>(request: () => Promise<T>, set: (panel: Panel<T>) => void, fallback: T) {
		try {
			set({ status: 'ready', data: await request() });
		} catch {
			set({ status: 'error', data: fallback });
		}
	}

	$effect(() => {
		const tenant = tenantId;
		let current = true;
		const guard =
			<T,>(set: (panel: Panel<T>) => void) =>
			(panel: Panel<T>) => {
				if (current) set(panel);
			};
		settle(
			() =>
				Promise.all([
					api.listDeadlines(tenant, 'overdue', { limit: PREVIEW }),
					api.listDeadlines(tenant, 'upcoming', { limit: PREVIEW })
				]).then(([overdue, upcoming]) => ({ overdue, upcoming })),
			guard((panel) => (deadlines = panel)),
			{ overdue: emptyPage, upcoming: emptyPage }
		);
		settle(
			() => api.listTasks(tenant, { needs_my_review: true, limit: PREVIEW }),
			guard((panel) => (reviews = panel)),
			emptyPage
		);
		settle(() => api.listWorkspaceMatters(tenant), guard((panel) => (matters = panel)), []);
		return () => {
			current = false;
		};
	});

	$effect(() => {
		if (!focusId || deadlines.status === 'loading' || reviews.status === 'loading') return;
		const heading = focusId.startsWith('today-review-') ? 'today-review-heading' : 'today-due-heading';
		(document.getElementById(focusId) ?? document.getElementById(heading))?.focus();
		onFocusRestored?.();
	});

	const taskHref = (task: MatterTask) => withTenant(`/boards?matter=${task.matter_id}&task=${task.id}`, tenantId);
	const pendingMarks = new SvelteSet<string>();
	async function applyMark(task: MatterTask, field: CardMark, value: boolean) {
		const tenant = tenantId;
		const key = tenant + '/' + task.id;
		if (pendingMarks.has(key)) return;
		pendingMarks.add(key);
		try {
			if (field === 'pinned') await api.setTaskPin(tenant, task.id, value);
			else await api.patchTask(tenant, task.id, { high_priority: value });
			if (tenant !== tenantId) return;
			for (const page of [deadlines.data.overdue, deadlines.data.upcoming, reviews.data]) {
				for (const row of page.items) if (row.id === task.id) row[field] = value;
			}
		} finally {
			pendingMarks.delete(key);
		}
	}
</script>

{#snippet taskRow(task: MatterTask, section: string)}
	{@const id = `today-${section}-${task.id}`}
	{@const matter = mattersById.get(task.matter_id)}
	<li class="bg-card border-border overflow-hidden rounded-lg border">
		<a {id} href={taskHref(task)} onclick={(event) => {
			if (!onOpenTask || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
			event.preventDefault();
			onOpenTask(taskHref(task), task.id, id);
		}} class="hover:bg-accent focus-visible:ring-ring block p-2 no-underline focus-visible:ring-2">
			<TaskCardBody {task} matterName={matter?.name ?? ''} reference={matter?.reference}
				assignee={task.assignee_user_id ? 'Member (' + task.assignee_user_id.slice(0, 8) + ')' : m.workflows_unassigned()} today={todayInTimezone(timezone)} />
		</a>
		<TaskCardFooter card={{ task, canFlag: !!role && can(role, 'tasks'), busy: pendingMarks.has(tenantId + '/' + task.id), inReview: reviews.data.items.some((r) => r.id === task.id), applyMark }} />
	</li>
{/snippet}

{#snippet loading()}
	<div class="grid gap-2" role="status" aria-label={m.common_loading()}>
		<Skeleton class="h-10 w-full" />
		<Skeleton class="h-10 w-full" />
	</div>
{/snippet}

{#snippet failed()}
	<p class="text-destructive text-sm" role="alert">{m.today_panelFailed()}</p>
{/snippet}

<div class="mb-7 grid grid-cols-1 gap-4 md:grid-cols-2" data-testid="today-panels">
	<Card.Root class="min-w-0 gap-3 p-4" role="region" aria-labelledby="today-due-heading">
		<div class="flex flex-wrap items-baseline justify-between gap-2">
			<h2 tabindex="-1" id="today-due-heading" class="text-base font-semibold">{m.today_dueOverdue()}</h2>
			{#if deadlines.status === 'ready'}
				<span class="text-muted-foreground text-xs" data-testid="today-due-counts">
					{m.today_overdueCount({ count: deadlines.data.overdue.total })} · {m.today_upcomingCount({
						count: deadlines.data.upcoming.total
					})}
				</span>
			{/if}
		</div>
		{#if deadlines.status === 'loading'}
			{@render loading()}
		{:else if deadlines.status === 'error'}
			{@render failed()}
		{:else if deadlines.data.overdue.items.length + deadlines.data.upcoming.items.length === 0}
			<EmptyState compact icon={CheckCircle2} title={m.today_nothingDue()} description={m.today_nothingDueDesc()}
				action={{ label: m.today_nothingDueCta(), href: withTenant('/matters', tenantId) }} />
		{:else}
			<ul class="m-0 grid list-none gap-1 p-0">
				{#each deadlines.data.overdue.items as task (task.id)}{@render taskRow(task, 'due')}{/each}
				{#each deadlines.data.upcoming.items.slice(0, Math.max(0, PREVIEW - deadlines.data.overdue.items.length)) as task (task.id)}
					{@render taskRow(task, 'due')}
				{/each}
			</ul>
		{/if}
		<a class="text-primary inline-flex items-center text-sm font-medium max-md:min-h-11" href={withTenant('/boards/deadlines', tenantId)}>{m.today_allDeadlines()}</a>
	</Card.Root>

	<Card.Root class="min-w-0 gap-3 p-4" role="region" aria-labelledby="today-review-heading">
		<div class="flex flex-wrap items-baseline justify-between gap-2">
			<h2 tabindex="-1" id="today-review-heading" class="text-base font-semibold">{m.today_waitingOnMe()}</h2>
			{#if reviews.status === 'ready'}
				<span class="text-muted-foreground text-xs" data-testid="today-review-count">
					{m.today_waitingCount({ count: reviews.data.total })}
				</span>
			{/if}
		</div>
		{#if reviews.status === 'loading'}
			{@render loading()}
		{:else if reviews.status === 'error'}
			{@render failed()}
		{:else if reviews.data.items.length === 0}
			<div class="text-muted-foreground flex flex-wrap items-center gap-2 p-4 text-sm">
				<Inbox class="size-4 shrink-0" aria-hidden="true" />
				<span>{m.today_nothingWaitingDesc()}</span>
				<a class="text-primary font-medium underline underline-offset-2 max-md:min-h-11 max-md:inline-flex max-md:items-center" href={withTenant('/boards?needs_my_review=true', tenantId)}>{m.boards_reviewQueue()}</a>
			</div>
		{:else}
			<ul class="m-0 grid list-none gap-1 p-0">
				{#each reviews.data.items as task (task.id)}{@render taskRow(task, 'review')}{/each}
			</ul>
		{/if}
	</Card.Root>

	<Card.Root class="min-w-0 gap-3 p-4 md:col-span-2" role="region" aria-labelledby="today-recent-heading">
		<h2 id="today-recent-heading" class="text-base font-semibold">{m.today_recentMatters({ matters: pluralLower })}</h2>
		{#if matters.status === 'loading'}
			{@render loading()}
		{:else if matters.status === 'error'}
			{@render failed()}
		{:else if recent.length === 0}
			<EmptyState compact icon={FolderOpen} title={m.today_noRecentMatters({ matters: $tenantMatterLabels.plural })} description={m.today_noRecentMattersDesc()}
				action={{ label: m.today_noRecentMattersCta(), href: withTenant('/matters', tenantId) }} />
		{:else}
			<DashboardRail label={m.today_recentMatters({ matters: pluralLower })} itemCount={recent.length} desktopColumns="md:grid-cols-3">
				{#each recent as matter (matter.id)}
					<a
						href={withTenant(`/matters/${matter.id}`, tenantId)}
						class="hover:bg-accent focus-visible:ring-ring flex min-h-14 flex-col justify-center rounded-lg border px-3 py-2 text-sm no-underline focus-visible:ring-2 focus-visible:outline-none"
					>
						<span class="font-medium [overflow-wrap:anywhere]">{matter.name}</span>
						<span class="text-muted-foreground text-xs [overflow-wrap:anywhere]">{matter.client_name}</span>
					</a>
				{/each}
			</DashboardRail>
		{/if}
		<a class="text-primary text-sm font-medium" href={withTenant('/matters', tenantId)}>
			{m.today_allMatters({ matters: pluralLower })}
		</a>
	</Card.Root>
</div>
