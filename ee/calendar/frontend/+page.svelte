<script lang="ts">
	import { Calendar } from '@svar-ui/svelte-calendar';
	import SvarRoot from '#lib/components/svar/SvarRoot.svelte';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { page } from '$app/state';
	import { readableModules } from '#lib/stores/moduleWrite.ts';
	import { apiWorkflowGateway, fetchAllTaskPages, type WorkflowGateway } from '#lib/workflows/gateway.ts';
	import type { MatterTask } from '#lib/api.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { formatDate, calendarDateZone } from '#lib/utils/formatting.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import * as Empty from '#lib/components/ui/empty/index.ts';
	import { Skeleton } from '#lib/components/ui/skeleton/index.ts';

	let {
		gateway = apiWorkflowGateway
	}: {
		gateway?: WorkflowGateway;
	} = $props();

	let tenantId = $derived(page.url.searchParams.get('tenant'));
	let deadlinesHref = $derived(tenantId ? `/boards/deadlines?tenant=${encodeURIComponent(tenantId)}` : '/boards/deadlines');

	let isEntitled = $derived($readableModules.has('calendar'));

	let currentView = $state<'month' | 'week' | 'agenda'>('month');
	let currentDate = $state(new Date());

	let loading = $state(true);
	let loadError = $state('');
	let tasks = $state<MatterTask[]>([]);

	let loadGeneration = 0;

	export function parseTaskDate(dateStr?: string | null): Date | null {
		if (!dateStr) return null;
		const trimmed = dateStr.trim();
		if (calendarDateZone(trimmed).timeZone === 'UTC') {
			const [y, m, d] = trimmed.slice(0, 10).split('-').map(Number);
			if (!isNaN(y) && !isNaN(m) && !isNaN(d)) {
				return new Date(y, m - 1, d);
			}
		}
		const parsed = new Date(trimmed);
		return isNaN(parsed.getTime()) ? null : parsed;
	}

	$effect(() => {
		const currentTenant = tenantId;
		const entitled = isEntitled;
		const generation = ++loadGeneration;

		if (!currentTenant) {
			loading = false;
			tasks = [];
			loadError = '';
			return;
		}

		if (!entitled) {
			loading = false;
			tasks = [];
			loadError = '';
			return;
		}

		loading = true;
		loadError = '';
		tasks = [];

		(async () => {
			try {
				const [overdueRes, upcomingRes] = await Promise.all([
					fetchAllTaskPages((p) => gateway.listDeadlines(currentTenant, 'overdue', p), {}),
					fetchAllTaskPages((p) => gateway.listDeadlines(currentTenant, 'upcoming', p), {})
				]);
				if (generation !== loadGeneration) return;

				const map = new Map<string, MatterTask>();
				for (const t of overdueRes.items) {
					if (t.due_date) map.set(t.id, t);
				}
				for (const t of upcomingRes.items) {
					if (t.due_date) map.set(t.id, t);
				}
				tasks = Array.from(map.values()).sort((a, b) => (a.due_date ?? '').localeCompare(b.due_date ?? ''));
			} catch (err) {
				if (generation !== loadGeneration) return;
				loadError = parseApiError(err);
				tasks = [];
			} finally {
				if (generation === loadGeneration) {
					loading = false;
				}
			}
		})();
	});

	let events = $derived(
		tasks.flatMap((task) => {
			const d = parseTaskDate(task.due_date);
			if (!d) return [];
			const start = d;
			const end = new Date(start);
			end.setDate(end.getDate() + 1);
			return [{
				id: task.id,
				start,
				end,
				text: task.title,
				allDay: true,
				task
			}];
		})
	);
</script>

<svelte:head>
	<title>Calendar - Linchpin</title>
</svelte:head>

<section class="mx-auto max-w-6xl space-y-6 px-4 py-6">
	<div class="flex items-center justify-between">
		<div>
			<h1 class="text-2xl font-semibold">Calendar</h1>
			<p class="text-sm text-muted-foreground">Personal deadlines.</p>
		</div>
		<div class="flex items-center gap-2">
			<Button variant="outline" href={deadlinesHref}>Deadlines list</Button>
		</div>
	</div>

	{#if loadError}
		<ErrorAlert message={loadError} />
	{/if}

	<div class="flex items-center gap-2 border-b pb-4">
		<Button variant={currentView === 'month' ? 'default' : 'outline'} size="sm" aria-pressed={currentView === 'month'} onclick={() => (currentView = 'month')}>Month</Button>
		<Button variant={currentView === 'week' ? 'default' : 'outline'} size="sm" aria-pressed={currentView === 'week'} onclick={() => (currentView = 'week')}>Week</Button>
		<Button variant={currentView === 'agenda' ? 'default' : 'outline'} size="sm" aria-pressed={currentView === 'agenda'} onclick={() => (currentView = 'agenda')}>Agenda</Button>
	</div>

	{#if loading}
		<div class="space-y-3 p-4">
			<Skeleton class="h-8 w-full" />
			<Skeleton class="h-64 w-full" />
		</div>
	{:else if !tenantId}
		<Empty.Root>
			<Empty.Description>Select a tenant to view personal deadlines.</Empty.Description>
		</Empty.Root>
	{:else if !isEntitled}
		<Empty.Root>
			<Empty.Description>Calendar module is not enabled for this workspace.</Empty.Description>
		</Empty.Root>
	{:else if events.length === 0 && !loadError}
		<Empty.Root>
			<Empty.Description>No personal deadlines found.</Empty.Description>
		</Empty.Root>
	{:else if currentView === 'agenda'}
		<div class="rounded-lg border bg-card p-4">
			<ul class="divide-y" role="list">
				{#each tasks as task (task.id)}
					<li class="py-3 flex items-center justify-between">
						<div>
							<span class="font-medium">{task.title}</span>
						</div>
						{#if task.due_date}
							<time class="text-sm text-muted-foreground" datetime={task.due_date}>
								{formatDate(task.due_date)}
							</time>
						{/if}
					</li>
				{/each}
			</ul>
		</div>
	{:else}
		<div class="h-[36rem] rounded-lg border bg-card p-4">
			<SvarRoot>
				<Calendar {events} date={currentDate} view={currentView} views={['month', 'week']} readonly />
			</SvarRoot>
		</div>
	{/if}
</section>
