<script lang="ts">
	/** Search popover that picks a record to attach to an assistant message. Uses workspace search. */
	import { Command, Popover } from 'bits-ui';
	import Paperclip from '@lucide/svelte/icons/paperclip';
	import { buttonVariants } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { api, type AIChatAttachment } from '#lib/api.ts';

	type Kind = AIChatAttachment['type'];
	let { tenantId, types, disabled = false, onpick }: { tenantId: string; types: Kind[]; disabled?: boolean; onpick: (record: AIChatAttachment) => void } = $props();
	// Server limit (ai.maxAttachmentLabel); matter names may be longer. Slices by code point.
	const label = (text: string) => Array.from(text).slice(0, 200).join('');
	let open = $state(false);
	let query = $state('');
	let records = $state<(AIChatAttachment & { detail: string; kind: string })[]>([]);
	let searching = $state(false);
	let failed = $state(false);
	let latest = 0;

	$effect(() => {
		const text = query.trim();
		const tenant = tenantId;
		const request = ++latest;
		records = [];
		failed = false;
		searching = false;
		if (!open || !tenant || text.length < 2) return;
		searching = true;
		const timer = setTimeout(async () => {
			try {
				const r = await api.search(tenant, text);
				if (request !== latest) return;
				records = [
					...r.matters.map((i) => ({ type: 'matter' as const, id: i.id, label: label(i.name), detail: i.client_name, kind: m.matters_matter() })),
					...r.tasks.map((i) => ({ type: 'task' as const, id: i.id, label: label(i.title), detail: i.matter_name, kind: m.nav_task() }))
				].filter((record) => types.includes(record.type));
			} catch {
				if (request === latest) failed = true;
			} finally {
				if (request === latest) searching = false;
			}
		}, 150);
		return () => clearTimeout(timer);
	});

	function pick(record: AIChatAttachment) {
		onpick({ type: record.type, id: record.id, label: record.label });
		open = false;
		query = '';
	}
</script>

<Popover.Root bind:open onOpenChange={(value) => { if (!value) query = ''; }}>
	<Popover.Trigger {disabled} aria-label={m.assist_attach()} title={m.assist_attach()}
		class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}>
		<Paperclip aria-hidden="true" />
	</Popover.Trigger>
	<Popover.Content align="start" side="top" sideOffset={8} aria-label={m.assist_attach()} class="chat-popover w-80">
		<Command.Root label={m.assist_attach()} shouldFilter={false} class="grid gap-1">
			<Command.Input bind:value={query}>
				{#snippet child({ props })}
					<Input {...props} type="search" bind:value={query} placeholder={m.assist_attachSearch()} />
				{/snippet}
			</Command.Input>
			<Command.List class="max-h-60 overflow-y-auto" aria-label={m.assist_attach()}>
				<Command.Viewport>
				{#each records as record (record.type + record.id)}
					<Command.Item value={record.type + record.id} onSelect={() => pick(record)}
						class="data-selected:bg-accent flex cursor-pointer items-center justify-between gap-3 rounded-md px-2 py-1.5 text-sm">
						<span class="grid min-w-0">
							<span class="truncate">{record.label}</span>
							{#if record.detail}<span class="truncate text-xs text-muted-foreground">{record.detail}</span>{/if}
						</span>
						<span class="shrink-0 text-xs text-muted-foreground">{record.kind}</span>
					</Command.Item>
				{/each}
				</Command.Viewport>
			</Command.List>
			<p role="status" class="min-h-4 px-1 text-xs text-muted-foreground">
				{#if searching}{m.nav_searchingRecords()}{:else if failed}{m.nav_recordSearchFailed()}{:else if query.trim().length >= 2 && !records.length}{m.assist_attachNone()}{/if}
			</p>
		</Command.Root>
	</Popover.Content>
</Popover.Root>
