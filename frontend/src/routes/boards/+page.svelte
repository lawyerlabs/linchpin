<script lang="ts">
	import { browser } from '$app/env';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import { Button } from '#lib/components/ui/button/index.ts';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import WorkflowBoard, { type WorkflowFilterState } from '#lib/workflows/WorkflowBoard.svelte';

	let tenantId = $derived(page.url.searchParams.get('tenant'));
	let boardRef = $state<ReturnType<typeof WorkflowBoard> | null>(null);
	let refreshing = $state(false);
	let initialBoardId = $derived(page.url.searchParams.get('board') || '');
	let initialMatterId = $derived(page.url.searchParams.get('matter') || '');
	let initialColumnId = $derived(page.url.searchParams.get('column') || '');
	let initialAssignee = $derived(page.url.searchParams.get('assignee') || '');
	let initialDueAfter = $derived(page.url.searchParams.get('due_after') || '');
	let initialDueBefore = $derived(page.url.searchParams.get('due_before') || '');
	let createRequested = $derived(page.url.searchParams.get('create') === 'task');
	let initialReview = $derived(page.url.searchParams.get('needs_my_review') === 'true' ? 'mine' : page.url.searchParams.get('pending_review') === 'true' ? 'pending' : '');
	let initialTaskId = $derived(page.url.searchParams.get('task') || '');

	let deadlinesHref = $derived(
		tenantId ? `/boards/deadlines?tenant=${encodeURIComponent(tenantId)}` : '/boards/deadlines'
	);

	// Set once history.back() is committed; later replaces would overwrite the dashboard entry.
	let returningToOrigin = false;

	function syncQuery(state: WorkflowFilterState) {
		if (!browser || returningToOrigin) return;
		const url = new URL(page.url.href);
		const pairs: [string, string][] = [
			['board', state.boardId],
			['matter', state.matterId],
			['column', state.columnId],
			['assignee', state.assignee],
			['due_after', state.dueAfter],
			['due_before', state.dueBefore],
			['needs_my_review', state.review === 'mine' ? 'true' : ''],
			['pending_review', state.review === 'pending' ? 'true' : ''],
			['task', state.taskId]
		];
		let changed = false;
		for (const [key, value] of pairs) {
			const prev = url.searchParams.get(key) ?? '';
			if (prev === value) continue;
			changed = true;
			if (value) url.searchParams.set(key, value);
			else url.searchParams.delete(key);
		}
		if (changed) void goto(url, { shallow: true, replace: true, state: page.state });
	}
</script>

<svelte:head>
	<title>{m.workflows_title()} - Linchpin</title>
</svelte:head>

<div class="container flex flex-col gap-5">
{#snippet headerActions()}
	{#if deadlinesHref}
		<Button variant="outline" href={deadlinesHref}>{m.workflows_deadlinesLink()}</Button>
	{/if}
	<Button variant="outline" onclick={() => boardRef?.triggerRefresh()} disabled={refreshing} data-testid="workflow-refresh">
		<RefreshCw class="size-4 {refreshing ? 'animate-spin' : ''}" aria-hidden="true" />
		{m.workflows_refresh()}
	</Button>
{/snippet}

	<PageHeader title={m.workflows_title()} description={m.boards_boardsDesc()} actions={headerActions} />
	{#key tenantId}
		<WorkflowBoard
			bind:this={boardRef}
			bind:refreshing
			{tenantId}
			{initialBoardId}
			{initialMatterId}
			{initialColumnId}
			{initialAssignee}
			{initialDueAfter}
			{initialDueBefore}
			{initialTaskId}
			{initialReview}
			{createRequested}
			onConsumeCreate={() => {
				if (returningToOrigin) return;
				const url = new URL(page.url.href);
				url.searchParams.delete('create');
				void goto(url, { shallow: true, replace: true, state: page.state });
			}}
			{deadlinesHref}
			onReturnToOrigin={(taskId) => {
				if (page.state.fromTodayTask !== taskId) return false;
				returningToOrigin = true;
				window.history.back();
				return true;
			}}
			onStateChange={syncQuery}
		/>
	{/key}
</div>
