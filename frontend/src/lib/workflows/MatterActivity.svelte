<script lang="ts">
	import { describeHandoff } from './labels';
	import { onMount } from 'svelte';
	import { api, type MatterActivity } from '#lib/api.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { NativeSelect } from '#lib/components/ui/native-select/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { stageTone } from '#lib/components/statusTones.ts';
	let { tenantId, matterId }: { tenantId: string; matterId?: string } =
		$props();
	let rows = $state<MatterActivity[]>([]);
	let busy = $state(true),
		failed = $state(false),
		open = $state(false),
		limit = $state(50);
	let active = true;
	async function load() {
		busy = true;
		failed = false;
		try {
			const result: MatterActivity[] = [];
			let before: number | undefined;
			while (active) {
				const batch = await api.listMatterActivity(tenantId, matterId, before);
				if (!active) return;
				result.push(...batch);
				if (batch.length < 200) break;
				before = batch[batch.length - 1].id;
			}
			if (active) rows = result;
		} catch {
			if (active) failed = true;
		} finally {
			if (active) busy = false;
		}
	}
	onMount(() => {
		void load();
		return () => {
			active = false;
		};
	});
	const types = {
		creation: m.matterActivity_creation,
		handoff: m.handoff_title,
		column: m.matterActivity_column,
		assignee: m.matterActivity_assigneeChange,
		due_date: m.matterActivity_due_date,
		whole_matter: m.matterActivity_whole_matter,
		high_priority: m.matterActivity_high_priority,
	};
	const labels = {
		assignee: m.matterActivity_assignee,
		status: m.matterActivity_status,
		type: m.matterActivity_type,
		matter: m.matterActivity_matter,
		from: m.matterActivity_from,
		through: m.matterActivity_through,
	};
	type Key = keyof typeof labels;
	let filters = $state<Record<Key, string>>({
		assignee: '',
		status: '',
		type: '',
		matter: '',
		from: '',
		through: '',
	});
	function person(r: MatterActivity) {
		return (
			r.assignee_name ||
			r.assignee_id ||
			(r.assignee_known
				? m.matterActivity_unassigned()
				: m.matterActivity_unknown())
		);
	}
	function unique(pairs: string[][]) {
		return Array.from(new Map(pairs.map(([k, v]) => [k, v] as const))).sort(
			(a, b) => a[1].localeCompare(b[1]),
		);
	}
	let options = $derived({
		assignee: [
			['me', m.matterActivity_me()],
			['unassigned', m.matterActivity_unassigned()],
			...unique(
				rows
					.filter((r) => r.assignee_id)
					.map((r) => [r.assignee_id, person(r)]),
			),
		],
		status: unique(
			rows.filter((r) => r.status).map((r) => [r.status, r.status]),
		),
		type: unique(rows.map((r) => [r.field, types[r.field]()])),
		matter: unique(rows.map((r) => [r.matter_id, r.matter_name])),
	});
	const keys: Key[] = [
		'assignee',
		'status',
		'type',
		'matter',
		'from',
		'through',
	];
	function clearFilters() {
		for (const k of keys) filters[k] = '';
	}
	function dateKey(iso: string) {
		const d = new Date(iso);
		return [
			d.getFullYear(),
			String(d.getMonth() + 1).padStart(2, '0'),
			String(d.getDate()).padStart(2, '0'),
		].join('-');
	}
	let matches = $derived(
		rows.filter((r) => {
			const f = filters,
				day = dateKey(r.occurred_at);
			return (
				(!f.assignee ||
					(f.assignee === 'me'
						? r.mine
						: f.assignee === 'unassigned'
							? r.assignee_known && !r.assignee_id
							: r.assignee_id === f.assignee)) &&
				(!f.status || r.status === f.status) &&
				(!f.type || r.field === f.type) &&
				(!f.matter || r.matter_id === f.matter) &&
				(!f.from || day >= f.from) &&
				(!f.through || day <= f.through)
			);
		}),
	);
	function value(v: unknown) {
		if (v == null) return m.matterActivity_none();
		if (typeof v === 'object' && 'name' in v) return String(v.name);
		if (typeof v === 'boolean')
			return v ? m.matterActivity_yes() : m.matterActivity_no();
		return String(v);
	}
	function description(r: MatterActivity) {
		if (r.field === 'handoff') return describeHandoff(r.new_value);
		if (r.field === 'creation') return r.status || m.matterActivity_creation();
		if (r.field === 'assignee') return person(r);
		return value(r.old_value) + ' → ' + value(r.new_value);
	}
</script>

<section aria-label={m.matterActivity_activity()} class="space-y-3">
	<header class="flex items-center justify-between gap-2">
		<h2 class="text-lg font-semibold">{m.matterActivity_activity()}</h2>
		<Button
			variant="outline"
			aria-expanded={open}
			onclick={() => (open = !open)}>{m.matterActivity_filters()}</Button
		>
	</header>
	{#if open}
		<div class="flex flex-wrap gap-3">
			{#each keys.filter((k) => k !== 'matter' || !matterId) as k (k)}
				<Field.Field>
					<Field.Label for="ma-filter-{k}">{labels[k]()}</Field.Label>
					{#if k === 'from' || k === 'through'}
						<Input id="ma-filter-{k}" type="date" bind:value={filters[k]} />
					{:else}
						<NativeSelect id="ma-filter-{k}" aria-label={labels[k]()} bind:value={filters[k]}>
							<option value="">{m.matterActivity_all()}</option>
							{#each options[k] as [id, name] (id)}<option value={id}>{name}</option>{/each}
						</NativeSelect>
					{/if}
				</Field.Field>
			{/each}
		</div>
	{/if}
	<div class="flex flex-wrap gap-2">
		{#each keys.filter((k) => filters[k]) as k (k)}
			<Button
				variant="outline"
				size="sm"
				aria-label={m.matterActivity_removed({ label: labels[k]() })}
				onclick={() => (filters[k] = '')}
			>
				{labels[k]()} · {k === 'from' || k === 'through'
					? filters[k]
					: options[k].find(([id]) => id === filters[k])?.[1]} ×
			</Button>
		{/each}
	</div>
	{#if busy}<p role="status">{m.matterActivity_loading()}</p>
	{:else if failed}<p role="alert">
			{m.matterActivity_failure()}
			<Button variant="outline" onclick={load}
				>{m.matterActivity_retry()}</Button
			>
		</p>
	{:else if !matches.length}
		{#if !rows.length}<p>{m.matterActivity_empty()}</p>
		{:else}
			<p>{m.matterActivity_no_results()}</p>
			<Button variant="outline" onclick={clearFilters}
				>{m.matterActivity_clear_filters()}</Button
			>
		{/if}
	{:else}
		<div class:report={!matterId}>
			<div class="line headings text-muted-foreground text-xs">
				<span>{m.matterActivity_date()}</span><span
					>{m.matterActivity_type()}</span
				>{#if !matterId}<span>{m.matterActivity_matter()}</span>{/if}<span
					>{m.matterActivity_activity()}</span
				><span>{m.matterActivity_assignee()}</span><span
					>{m.matterActivity_status()}</span
				>
			</div>
			{#each matches.slice(0, limit) as r (r.id)}
				<details class="border-b">
					<summary class="line hover:bg-muted cursor-pointer">
						<time datetime={r.occurred_at} class="text-muted-foreground text-xs"
							>{new Date(r.occurred_at).toLocaleString(undefined, {
								dateStyle: 'short',
								timeStyle: 'short',
							})}</time
						>
						<span class="text-xs">{types[r.field]()}</span>
						{#if !matterId}<span>{r.matter_name}</span>{/if}
						<strong>{r.task_title}</strong><span class="assignee"
							>{person(r)}</span
						>
						<span
							>{#if r.status}<Badge
									title={r.completed ? m.matterActivity_completed() : r.status}
									variant={stageTone(r.completed)}
									>{r.status}</Badge
								>{:else}—{/if}</span
						>
						<span class="chevron" aria-hidden="true">›</span>
					</summary>
					<div class="bg-muted space-y-2 rounded-md p-3 text-sm">
						<dl class="grid grid-cols-[auto_1fr] gap-x-4">
							<dt>{m.matterActivity_description()}</dt>
							<dd>{description(r)}</dd>
							<dt>{m.matterActivity_actor()}</dt>
							<dd>{r.actor_name || r.actor_user_id}</dd>
							<dt>{m.matterActivity_assignee()}</dt>
							<dd>{person(r)}</dd>
						</dl>
						<a
							class="underline"
							href={'/boards?' +
								new URLSearchParams({
									tenant: tenantId,
									matter: r.matter_id,
									board: r.board_id,
									task: r.task_id,
								})}>{m.matterActivity_source()}</a
						>
					</div>
				</details>
			{/each}
		</div>
		{#if matches.length > limit}<Button
				variant="outline"
				onclick={() => (limit += 50)}>{m.matterActivity_more()}</Button
			>{/if}
	{/if}
</section>

<style>
	.line {
		display: grid;
		grid-template-columns: 6rem 6rem minmax(0, 1fr) minmax(5rem, 0.6fr) minmax(
				6rem,
				0.5fr
			) 1rem;
		gap: 0.65rem;
		align-items: baseline;
		padding: 0.65rem 0.25rem;
		overflow-wrap: anywhere;
	}
	.report .line {
		grid-template-columns: 6rem 6rem minmax(5rem, 0.7fr) minmax(0, 1fr) minmax(
				5rem,
				0.6fr
			) minmax(6rem, 0.5fr) 1rem;
	}
	summary::-webkit-details-marker {
		display: none;
	}
	details[open] .chevron {
		transform: rotate(90deg);
	}
	@media (max-width: 48rem) {
		.line,
		.report .line {
			grid-template-columns: minmax(0, 1fr) auto 1rem;
		}
		.headings,
		.assignee {
			display: none;
		}
		.line strong {
			grid-column: 1;
		}
		.chevron {
			grid-column: 3;
			grid-row: 1/3;
		}
		.report summary > span:nth-child(3) {
			grid-column: 1/-1;
		}
	}
</style>
