<script lang="ts">
	import { afterNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import Sparkles from '@lucide/svelte/icons/sparkles';
	import Search from '@lucide/svelte/icons/search';
	import Menu from '@lucide/svelte/icons/menu';
	import LogOut from '@lucide/svelte/icons/log-out';
	import * as m from '#lib/paraglide/messages.js';
	import * as Sidebar from '#lib/components/ui/sidebar/index.ts';
	import { Popover } from 'bits-ui';
	import X from '@lucide/svelte/icons/x';
	import TenantSelector from '#lib/components/TenantSelector.svelte';
	import { canWrite } from '#lib/stores/role.ts';
	import { isActivePath, withTenant, type Navigation, type NavLink } from './nav';
	import QuickAddSheet from './QuickAddSheet.svelte';

	let { nav, onSearch, onLogout, onAsk, askOpen, oncreate }: { nav: Navigation; onAsk?: () => void; askOpen: boolean; onSearch: () => void; onLogout: () => void; oncreate?: () => void } = $props();
	const sidebar = Sidebar.useSidebar();
	let tenantId = $derived(page.url.searchParams.get('tenant'));
	let pathname = $derived(page.url.pathname);
	let quickAddOpen = $state(false);
	let dockLinks = $derived(nav.practice.filter((link) => link.href === '/dashboard' || link.href === '/boards'));
	let secondary = $derived(nav.practice.filter((link) => !dockLinks.includes(link)));
	let groups = $derived([...nav.addons, ...(nav.plugins ? [nav.plugins] : []), nav.settings]);
	afterNavigate(() => sidebar.setOpenMobile(false));
</script>

{#snippet grid(links: NavLink[])}
	<ul class="m-0 grid list-none grid-cols-3 gap-2 p-0">
		{#each links as link (link.href)}
			<li class="min-w-0">
				<a
					href={withTenant(link.href, tenantId)}
					aria-current={isActivePath(pathname, link) ? 'page' : undefined}
					onclick={() => sidebar.setOpenMobile(false)}
					class="hover:bg-accent focus-visible:ring-ring aria-[current=page]:bg-accent flex h-full min-h-[60px] flex-col items-center justify-center gap-1 rounded-lg border px-1 py-2 text-center text-xs [overflow-wrap:anywhere] no-underline focus-visible:ring-2"
				>
					{#if link.icon}<link.icon class="size-4 shrink-0" aria-hidden="true" />{/if}
					<span>{link.label()}</span>
				</a>
			</li>
		{/each}
	</ul>
{/snippet}

{#if sidebar.isMobile}
	<Popover.Root bind:open={() => sidebar.openMobile, (open) => sidebar.setOpenMobile(open)}>
		<nav id="mobile-dock" class="dock bg-background" aria-label={m.workspace_mobileNavigation()}>
			{#each dockLinks as link (link.href)}
				<a class="dock-item" href={withTenant(link.href, tenantId)} aria-current={isActivePath(pathname, link) ? 'page' : undefined}>
					<link.icon class="size-5" aria-hidden="true" />
					<span>{link.href === '/boards' ? m.workspace_board() : link.label()}</span>
				</a>
			{/each}
			{#if onAsk}
				<button class="dock-item" type="button" aria-expanded={askOpen} aria-controls="chat-panel" onclick={onAsk}>
					<span class="ask-icon"><Sparkles class="size-5" aria-hidden="true" /></span>
					<span>{m.workspace_ask()}</span>
				</button>
			{/if}
			<button class="dock-item" type="button" aria-label={m.nav_searchWorkspace()} aria-haspopup="dialog" aria-keyshortcuts="Control+K Meta+K" onclick={onSearch}>
				<Search class="size-5" aria-hidden="true" />
				<span>{m.common_search()}</span>
			</button>
			<Popover.Trigger class="dock-item" aria-label={sidebar.openMobile ? m.common_close() : m.workspace_openNavigation()} aria-controls="mobile-navigation">
				{#if sidebar.openMobile}<X class="size-5" aria-hidden="true" />{:else}<Menu class="size-5" aria-hidden="true" />{/if}
				<span>{sidebar.openMobile ? m.common_close() : m.workspace_menu()}</span>
			</Popover.Trigger>
		</nav>
		<Popover.Content
			customAnchor="#mobile-dock"
			side="top"
			sideOffset={12}
			aria-label={m.workspace_menuTitle()}
			id="mobile-navigation"
			class="bg-background z-50 grid max-h-[min(70dvh,38rem)] w-[min(32rem,calc(100vw_-_1rem))] gap-2 overflow-y-auto rounded-2xl border p-4 shadow-lg"
		>
			<h2 class="text-base font-semibold">{m.workspace_menuTitle()}</h2>
			<TenantSelector {oncreate} />
			{#if tenantId && $canWrite('tasks')}
				<button type="button" class="min-h-11 rounded-lg border" onclick={() => { sidebar.setOpenMobile(false); quickAddOpen = true; }}>{m.quickAdd_title()}</button>
			{/if}
			{@render grid(secondary)}
			{#each groups as group (group.id)}
				<section aria-label={group.label()} class="mt-2 space-y-2">
					<h3 class="text-muted-foreground text-xs font-semibold">{group.label()}</h3>
					{@render grid(group.items)}
				</section>
			{/each}
			<button type="button" class="text-destructive flex min-h-11 items-center gap-2 self-start rounded-md px-2" onclick={onLogout}>
				<LogOut class="size-4" aria-hidden="true" />{m.nav_logout()}
			</button>
		</Popover.Content>
	</Popover.Root>
	{#if tenantId}
		<QuickAddSheet bind:open={quickAddOpen} {tenantId} />
	{/if}
{/if}

<style>
	.dock {
		position: fixed;
		inset-inline: max(8px, env(safe-area-inset-left)) max(8px, env(safe-area-inset-right));
		bottom: calc(8px + env(safe-area-inset-bottom));
		z-index: var(--z-dock);
		max-width: 32rem;
		margin-inline: auto;
		height: 60px;
		display: grid;
		grid-template-columns: repeat(5, minmax(0, 1fr));
		padding: 3px 0;
		border: 1px solid var(--border);
		border-radius: var(--radius-panel);
		box-shadow: var(--shadow-soft);
	}
	.dock :global(.dock-item) {
		display: flex;
		flex: 1;
		min-width: 0;
		min-height: 3.25rem;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: .17rem;
		border: 0;
		border-radius: var(--radius-panel);
		background: transparent;
		color: var(--muted-foreground);
		font-size: var(--legacy-text-xs);
		font-weight: var(--font-weight-semibold);
		text-decoration: none;
	}
	.dock :global(.dock-item:focus-visible) {
		outline: var(--focus-ring-width) solid var(--ring);
		outline-offset: calc(-1 * var(--focus-ring-offset));
	}
	.dock :global(.dock-item:hover),
	.dock :global(.dock-item[aria-current='page']),
	.dock :global(.dock-item[aria-expanded='true']) {
		background: var(--accent);
		color: var(--accent-foreground);
	}
	.ask-icon {
		display: grid;
		place-items: center;
		width: 40px;
		height: 40px;
		margin-top: -.85rem;
		border: 2px solid var(--background);
		border-radius: 50%;
		color: var(--primary-foreground);
		background: var(--primary);
		box-shadow: var(--shadow-soft);
	}
</style>
