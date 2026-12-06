<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Command } from 'bits-ui';
	import X from '@lucide/svelte/icons/x';
	import * as Dialog from '#lib/components/ui/dialog/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { api, type SearchResults } from '#lib/api.ts';
	import { deadlinesLink, navigationLinks, withTenant, type Navigation } from './nav';

	let { nav }: { nav: Navigation } = $props();
	let destinations = $derived([...navigationLinks(nav), deadlinesLink]);
	let open = $state(false);
	let query = $state('');
	let input = $state<HTMLInputElement | null>(null);
	let opener: HTMLElement | null;
	let tenantId = $derived(page.url.searchParams.get('tenant'));
	// Results are keyed by tenant so a tenant switch hides them immediately.
	let remote = $state<{ tenant: string; results: SearchResults } | null>(null);
	let searching = $state(false);
	let failed = $state(false);
	let latest = 0;
	let results = $derived(remote && remote.tenant === tenantId ? remote.results : null);
	const itemClass =
		'data-selected:bg-accent data-selected:text-accent-foreground flex min-h-11 cursor-pointer items-center justify-between gap-3 rounded-md px-3';

	function openRecord(path: string) {
		open = false;
		goto(withTenant(path, tenantId));
	}

	$effect(() => {
		const tenant = tenantId;
		const text = query.trim();
		const request = ++latest;
		remote = null;
		failed = false;
		searching = false;
		if (!open || !tenant || text.length < 2) return;
		searching = true;
		const timer = setTimeout(async () => {
			try {
				const result = await api.search(tenant, text);
				if (request === latest) remote = { tenant, results: result };
			} catch {
				if (request === latest) failed = true;
			} finally {
				if (request === latest) searching = false;
			}
		}, 150);
		return () => clearTimeout(timer);
	});

	export function openSearch() {
		if (open) return true;
		const otherDialog = 'dialog[open], :is([role="dialog"], [role="alertdialog"]):not([hidden], [data-state="closed"])';
		if (document.querySelector(otherDialog)) return false;
		query = '';
		opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
		open = true;
		return true;
	}

	function shortcut(event: KeyboardEvent) {
		if (event.defaultPrevented || event.isComposing || event.altKey || event.shiftKey) return;
		if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
			if (openSearch()) event.preventDefault();
		}
	}
</script>

<svelte:window onkeydown={shortcut} />

<Dialog.Root bind:open>
	<Dialog.Content
		class="max-h-[calc(100dvh-2rem)] min-w-0 overflow-y-auto sm:max-w-lg"
		showCloseButton={false}
		onOpenAutoFocus={(event) => {
			event.preventDefault();
			input?.focus();
		}}
		onCloseAutoFocus={(event) => {
			event.preventDefault();
			if (opener?.isConnected && opener !== document.body) opener.focus();
			else document.querySelector<HTMLElement>('button[aria-keyshortcuts="Control+K Meta+K"]')?.focus();
		}}
	>
		<Dialog.Title class="pe-12">{m.nav_searchWorkspace()}</Dialog.Title>
		<Command.Root
			label={m.nav_searchPages()}
			vimBindings={false}
			class="grid min-w-0 gap-2"
			filter={(_value, query, keywords) =>
				keywords?.[1] === 'server'
					? 1
					: Number((keywords?.[0] ?? '').toLocaleLowerCase().includes(query.trim().toLocaleLowerCase()))}
		>
			<Command.Input bind:ref={input} bind:value={query}>
				{#snippet child({ props })}
					<Input {...props} bind:value={query} aria-controls="workspace-search-results" placeholder={m.nav_searchPages()} />
				{/snippet}
			</Command.Input>
			<Command.List id="workspace-search-results" aria-label={m.nav_searchPages()} class="max-h-[min(42dvh,20rem)] overflow-y-auto">
				<Command.Viewport>
					{#each destinations as item (item)}
						<Command.Item
							value={JSON.stringify([item.href, item.label()])}
							keywords={[item.label()]}
							class="data-selected:bg-accent data-selected:text-accent-foreground flex min-h-11 cursor-pointer items-center justify-between gap-3 rounded-md px-3"
							onSelect={() => {
								open = false;
								goto(withTenant(item.href, page.url.searchParams.get('tenant')));
							}}
						>
							<span class="min-w-0 break-words">{item.label()}</span>
							<span class="text-muted-foreground text-xs">{m.nav_page()}</span>
						</Command.Item>
					{/each}
					{#each results?.matters ?? [] as matter (matter.id)}
						<Command.Item
							value={JSON.stringify(['matter', matter.id])}
							keywords={[matter.name, 'server']}
							class={itemClass}
							onSelect={() => openRecord(`/contacts/${matter.contact_id}/matters?matter=${matter.id}`)}
						>
							<span class="grid min-w-0">
								<span class="break-words">{matter.name}</span>
								<span class="text-muted-foreground break-words text-xs">{matter.client_name}</span>
							</span>
							<span class="text-muted-foreground text-xs">{m.matters_matter()}</span>
						</Command.Item>
					{/each}
					{#each results?.contacts ?? [] as contact (contact.id)}
						<Command.Item
							value={JSON.stringify(['contact', contact.id])}
							keywords={[contact.name, 'server']}
							class={itemClass}
							onSelect={() => openRecord(`/contacts/${contact.id}/matters`)}
						>
							<span class="grid min-w-0">
								<span class="break-words">{contact.name}</span>
								{#if contact.email}<span class="text-muted-foreground break-words text-xs">{contact.email}</span>{/if}
							</span>
							<span class="text-muted-foreground text-xs">{m.nav_contact()}</span>
						</Command.Item>
					{/each}
					{#each results?.tasks ?? [] as task (task.id)}
						<Command.Item
							value={JSON.stringify(['task', task.id])}
							keywords={[task.title, 'task']}
							class={itemClass}
							onSelect={() => openRecord(`/boards?matter=${task.matter_id}&task=${task.id}`)}
						>
							<span class="grid min-w-0">
								<span class="break-words">{task.title}</span>
								<span class="text-muted-foreground break-words text-xs">{task.matter_name} · {task.client_name}</span>
							</span>
							<span class="text-muted-foreground text-xs">{m.nav_task()}</span>
						</Command.Item>
					{/each}
					<Command.Empty role="status" class="text-muted-foreground p-3"
						>{m.nav_noMatchingPages()}</Command.Empty
					>
				</Command.Viewport>
			</Command.List>
			<p role="status" class="text-muted-foreground min-h-5 text-xs">
				{#if searching}{m.nav_searchingRecords()}{:else if failed}{m.nav_recordSearchFailed()}{/if}
			</p>
		</Command.Root>
		<Button
			variant="ghost"
			size="icon"
			class="absolute end-2 top-1 size-11"
			aria-label={m.common_close()}
			onclick={() => (open = false)}
		>
			<X aria-hidden="true" />
		</Button>
	</Dialog.Content>
</Dialog.Root>
