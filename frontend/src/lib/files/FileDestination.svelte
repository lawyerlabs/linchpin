<script lang="ts">
	import { api, type FileScope } from '#lib/api.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as m from '#lib/paraglide/messages.js';

	let { tenantId, selected = $bindable(null), disabled = false }:
		{ tenantId: string; selected: FileScope | null; disabled?: boolean } = $props();
	let query = $state('');
	let choices = $state<FileScope[]>([]);
	let pending = $state(false);
	let failed = $state(false);
	const labels = { matter: m.files_matter, task: m.files_task };
	$effect(() => {
		const text = query.trim();
		const tenant = tenantId;
		let current = true;
		choices = [];
		failed = false;
		pending = false;
		if (text.length < 2 || selected) return;
		pending = true;
		const timer = setTimeout(async () => {
			try {
				const matches = await api.search(tenant, text);
				if (current) choices = [
					...matches.matters.map(x => ({ type: 'matter' as const, id: x.id, name: [x.name, x.client_name].filter(Boolean).join(' · ') })),
					...(matches.tasks ?? []).map(x => ({ type: 'task' as const, id: x.id, name: [x.title, x.matter_name, x.client_name].filter(Boolean).join(' · ') }))
				];
			} catch {
				if (current) failed = true;
			} finally {
				if (current) pending = false;
			}
		}, 180);
		return () => { current = false; clearTimeout(timer); };
	});
</script>

{#if selected}
	<div class="flex flex-wrap items-center justify-between gap-2 rounded-md border p-2 text-sm">
		<span class="min-w-0 wrap-anywhere"><strong>{labels[selected.type]()}</strong> · {selected.name}</span>
		<Button variant="ghost" size="sm" {disabled} onclick={() => { selected = null; query = ''; }}>{m.files_change()}</Button>
	</div>
{:else}
	<label class="grid gap-1.5 font-medium">
		{m.files_destination()}
		<Input type="search" maxlength={200} bind:value={query} {disabled} placeholder={m.files_findPracticeDestination()} />
	</label>
	{#if query.trim().length < 2}<p class="text-xs text-muted-foreground">{m.files_searchHint()}</p>
	{:else if pending}<p class="text-xs" role="status">{m.common_loading()}</p>
	{:else if failed}<p class="text-sm text-destructive" role="alert">{m.files_searchError()}</p>
	{:else if !choices.length}<p class="text-sm" role="status">{m.files_noDestination()}</p>
	{:else}
		<ul class="max-h-56 overflow-y-auto rounded-md border divide-y">
			{#each choices as item (item.type + item.id)}
				<li><button type="button" class="w-full p-2 text-start hover:bg-muted focus-visible:bg-muted" {disabled}
					onclick={() => selected = item}><span class="text-xs text-muted-foreground">{labels[item.type]()}</span> {item.name}</button></li>
			{/each}
		</ul>
	{/if}
{/if}
