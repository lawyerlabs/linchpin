<script lang="ts">
	import { browser } from '$app/env';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import PersonalDeadlines, { type DeadlineViewTab } from '#lib/workflows/PersonalDeadlines.svelte';

	let tenantId = $derived(page.url.searchParams.get('tenant'));
	let initialTab = $derived.by((): DeadlineViewTab => {
		const raw = page.url.searchParams.get('period');
		if (raw === 'upcoming' || raw === 'complete') return raw;
		return 'overdue';
	});

	let boardsHref = $derived(tenantId ? `/boards?tenant=${encodeURIComponent(tenantId)}` : '/boards');

	function syncQuery(state: {
		period: DeadlineViewTab;
		boardId: string;
		dueAfter: string;
		dueBefore: string;
	}) {
		if (!browser) return;
		const url = new URL(page.url.href);
		const pairs: [string, string][] = [
			['period', state.period === 'overdue' ? '' : state.period],
			['board', state.boardId],
			['due_after', state.dueAfter],
			['due_before', state.dueBefore]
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
	<title>{m.deadlines_title()} - Linchpin</title>
</svelte:head>

<div class="container">
	{#key tenantId}
		<PersonalDeadlines {tenantId} {initialTab} {boardsHref} onStateChange={syncQuery} />
	{/key}
</div>
