<script lang="ts">
	/**
	 * App navigation (ADR-009): practice links, add-on groups, plugin pages, and Settings
	 * pinned to the bottom. Desktop: a sidebar that collapses to icons (Ctrl+B), with flyout menus
	 * while collapsed. Mobile navigation is rendered by MobileTopBar.
	 *
	 * The content is the "Primary navigation" landmark.
	 */
	import { page } from '$app/state';
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import LogOut from '@lucide/svelte/icons/log-out';
	import Search from '@lucide/svelte/icons/search';
	import * as Collapsible from '#lib/components/ui/collapsible/index.ts';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.ts';
	import * as Sidebar from '#lib/components/ui/sidebar/index.ts';
	import TenantSelector from '#lib/components/TenantSelector.svelte';

	import * as m from '#lib/paraglide/messages.js';
	import { isActivePath, withTenant, type NavGroup, type Navigation } from './nav';

	let { nav, onSearch, onLogout, oncreate }: { nav: Navigation; onSearch: () => void; onLogout: () => void; oncreate?: () => void } = $props();

	const sidebar = Sidebar.useSidebar();

	let pathname = $derived(page.url.pathname);
	let tenantId = $derived(page.url.searchParams.get('tenant'));
	let flyouts = $derived(sidebar.state === 'collapsed');

	const groupActive = (group: NavGroup) => group.items.some((item) => isActivePath(pathname, item));

	// Expanded groups: after each navigation only the group holding the current page is open
	// (as in the legacy shell); the person can toggle any group.
	let groups = $derived([...nav.addons, ...(nav.plugins ? [nav.plugins] : []), nav.settings]);
	let openGroups = $derived<Record<string, boolean>>(
		Object.fromEntries(groups.filter(groupActive).map((group) => [group.id, true]))
	);

</script>

{#snippet navGroup(group: NavGroup, withLogout = false)}
	<Sidebar.MenuItem>
		{#if flyouts}
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Sidebar.MenuButton {...props} isActive={groupActive(group)} aria-label={group.label()}>
							<group.icon aria-hidden="true" />
							<span>{group.label()}</span>
						</Sidebar.MenuButton>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content side="right" align={withLogout ? 'end' : 'start'} class="min-w-52">
					<DropdownMenu.Label>{group.label()}</DropdownMenu.Label>
					{#each group.items as item (item.href)}
						<DropdownMenu.Item>
							{#snippet child({ props })}
								<a {...props} href={withTenant(item.href, tenantId)} aria-current={isActivePath(pathname, item) ? 'page' : undefined}>
									{#if item.icon}<item.icon aria-hidden="true" class="size-4 shrink-0" />{/if}
									<span>{item.label()}</span>
								</a>
							{/snippet}
						</DropdownMenu.Item>
					{/each}
					{#if withLogout}
						<DropdownMenu.Separator />
						<DropdownMenu.Item variant="destructive" onSelect={onLogout}>
							<LogOut aria-hidden="true" />
							{m.nav_logout()}
						</DropdownMenu.Item>
					{/if}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		{:else}
			<Collapsible.Root
				bind:open={() => openGroups[group.id] ?? false, (v) => (openGroups = { ...openGroups, [group.id]: v })}
				class="group/collapsible"
			>
				<Collapsible.Trigger>
					{#snippet child({ props })}
						<Sidebar.MenuButton {...props} isActive={groupActive(group)}>
							<group.icon aria-hidden="true" />
							<span>{group.label()}</span>
							<ChevronRight
								aria-hidden="true"
								class="ms-auto transition-transform duration-200 group-data-[state=open]/collapsible:rotate-90 motion-reduce:transition-none"
							/>
						</Sidebar.MenuButton>
					{/snippet}
				</Collapsible.Trigger>
				<!-- Closed groups are not rendered (bits keeps closed content in the DOM as hidden). -->
				{#if openGroups[group.id]}
					<Collapsible.Content>
						<Sidebar.MenuSub>
							{#each group.items as item (item.href)}
								<Sidebar.MenuSubItem>
									<Sidebar.MenuSubButton
										href={withTenant(item.href, tenantId)}
										isActive={isActivePath(pathname, item)}
										aria-current={isActivePath(pathname, item) ? 'page' : undefined}
									>
										{#if item.icon}<item.icon aria-hidden="true" />{/if}
										<span>{item.label()}</span>
									</Sidebar.MenuSubButton>
								</Sidebar.MenuSubItem>
							{/each}
							{#if withLogout}
								<Sidebar.MenuSubItem>
									<Sidebar.MenuSubButton>
										{#snippet child({ props })}
											<button
												{...props}
												type="button"
												onclick={onLogout}
												class="{props.class} text-destructive hover:text-destructive w-full"
											>
												<LogOut aria-hidden="true" />
												<span>{m.nav_logout()}</span>
											</button>
										{/snippet}
									</Sidebar.MenuSubButton>
								</Sidebar.MenuSubItem>
							{/if}
						</Sidebar.MenuSub>
					</Collapsible.Content>
				{/if}
			</Collapsible.Root>
		{/if}
	</Sidebar.MenuItem>
{/snippet}

{#if !sidebar.isMobile}
<Sidebar.Root collapsible="icon" id="sidebar">
	<Sidebar.Header>
		<div class="flex h-8 items-center gap-1">
			<a
				href={withTenant('/dashboard', tenantId)}
				class="text-primary min-w-0 flex-1 truncate px-2 text-lg font-extrabold tracking-tight group-data-[collapsible=icon]:hidden"
			>
				Linchpin
			</a>
			{#if !sidebar.isMobile}
				<Sidebar.Trigger
					aria-label={sidebar.open ? m.common_hideSidebar() : m.common_showSidebar()}
					aria-keyshortcuts="Control+B Meta+B"
					title={sidebar.open ? m.common_hideSidebarShortcut() : m.common_showSidebarShortcut()}
					aria-expanded={sidebar.open}
					aria-controls="sidebar"
				/>
			{/if}
		</div>
		<TenantSelector {oncreate} />
		{#if !sidebar.isMobile}
			<Sidebar.MenuButton variant="outline" aria-label={m.nav_searchWorkspace()} aria-haspopup="dialog"
				aria-keyshortcuts="Control+K Meta+K" tooltipContent={m.nav_searchWorkspace()} onclick={onSearch}>
				<Search aria-hidden="true" />
				<span class="group-data-[collapsible=icon]:hidden">{m.nav_searchWorkspace()}</span>
			</Sidebar.MenuButton>
		{/if}
	</Sidebar.Header>

	<!-- One navigation landmark holds the scrolling links and the pinned Settings group. -->
	<nav class="flex min-h-0 flex-1 flex-col" aria-label="Primary navigation">
		<Sidebar.Content>
			<Sidebar.Group>
				<Sidebar.Menu>
					{#each nav.practice as link (link.href)}
						<Sidebar.MenuItem>
							<Sidebar.MenuButton isActive={isActivePath(pathname, link)} tooltipContent={link.label()}>
								{#snippet child({ props })}
									<a
										href={withTenant(link.href, tenantId)}
										aria-current={isActivePath(pathname, link) ? 'page' : undefined}
										{...props}
									>
										<link.icon aria-hidden="true" />
										<span>{link.label()}</span>
									</a>
								{/snippet}
							</Sidebar.MenuButton>
						</Sidebar.MenuItem>
					{/each}
				</Sidebar.Menu>
			</Sidebar.Group>

			{#each nav.addons as group (group.id)}
				<Sidebar.Group><Sidebar.Menu>{@render navGroup(group)}</Sidebar.Menu></Sidebar.Group>
			{/each}
			{#if nav.plugins}
				<Sidebar.Group>
					<Sidebar.Menu>
						{@render navGroup(nav.plugins)}
					</Sidebar.Menu>
				</Sidebar.Group>
			{/if}
		</Sidebar.Content>

		<Sidebar.Footer>
			<Sidebar.Menu>
				{@render navGroup(nav.settings, true)}
			</Sidebar.Menu>
		</Sidebar.Footer>
	</nav>

	<Sidebar.Rail />
</Sidebar.Root>
{/if}
