<script lang="ts">
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { runTone } from '#lib/components/statusTones.ts';
	import * as Sheet from '#lib/components/ui/sheet/index.ts';
	import type { MatterTask } from '#lib/api.ts';
	import { formatDate } from '#lib/utils/formatting.ts';
	import * as m from '#lib/paraglide/messages.js';

	let { task, matterName, reference, assignee, today, completed = false, detail = false, matterLabel }: {
		task: MatterTask; matterName: string; reference?: string; assignee: string; today: string; completed?: boolean; detail?: boolean; matterLabel?: string;
	} = $props();
	function relativeDue(date: string, current: string) {
		const days = (Date.parse(date) - Date.parse(current)) / 86400000;
		if (days === 0) return m.taskCard_dueToday();
		if (days === 1) return m.taskCard_dueTomorrow();
		if (days === -1) return m.taskCard_oneOverdue();
		if (days < 0) return m.taskCard_overdue({ days: String(-days) });
		return null;
	}
	const runLabels = {
		queued: m.handoff_queued, claimed: m.handoff_claimed, failed: m.handoff_failed,
		finished: m.handoff_finished, cancelled: m.handoff_cancelled
	};
	let relative = $derived(task.due_date && !completed ? relativeDue(task.due_date, today) : null);
</script>

<div class="grid min-w-0 grid-cols-[minmax(0,3fr)_minmax(0,2fr)] items-baseline gap-x-2 gap-y-1 text-left wrap-anywhere">
	{#if detail}
		<Sheet.Title class="min-w-0 text-lg leading-snug">{task.title}</Sheet.Title>
	{:else}
		<strong class={task.due_date ? 'text-sm leading-snug' : 'col-span-2 text-sm leading-snug'}>{task.title}</strong>
	{/if}
	{#if task.due_date}
		<time class="text-muted-foreground text-right text-xs" datetime={task.due_date}>
			{relative ?? m.workflows_duePrefix({ date: formatDate(task.due_date) })}
			{#if detail && relative}<span class="block">{formatDate(task.due_date)}</span>{/if}
		</time>
	{:else if detail}
		<span class="text-muted-foreground text-right text-xs">{m.workflows_noDueDate()}</span>
	{/if}
	<span class="text-muted-foreground text-xs">{#if matterLabel}<span class="sr-only">{matterLabel}: </span>{/if}{#if reference}{reference} · {/if}<span>{matterName}</span></span>
	<span class="text-muted-foreground text-right text-xs">{#if detail}<span class="sr-only">{m.workflows_assigneeLabel()}: </span>{/if}{task.assignee_name || assignee}</span>
	{#if task.run_status && runLabels[task.run_status]}
		<span class="col-span-2 flex items-center gap-2 text-xs font-medium">
			<Badge variant={runTone[task.run_status]}>{runLabels[task.run_status]()}</Badge>
			{#if task.run_status === 'failed' && !detail}<span class="underline">{m.handoff_viewFailure()}</span>{/if}
		</span>
		{#if detail && (task.run_progress || task.run_status === 'failed')}
			<p class="col-span-2 whitespace-pre-wrap text-xs">{task.run_progress || m.handoff_noFailureDetails()}</p>
		{/if}
	{/if}
</div>
