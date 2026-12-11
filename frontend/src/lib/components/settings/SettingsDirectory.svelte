<!--
	Every settings destination in one filterable list (#234). Workspace groups come first under the workspace's
	name, then the person's own settings under "Just you", so the list always says whose settings each page changes.
	`compact` is the desktop side navigation; otherwise each row also shows its description (the Settings landing page).
-->
<script lang="ts">
	import { page } from '$app/state';
	import Search from '@lucide/svelte/icons/search';
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import { tenantDisplayName, tenantRole } from '#lib/stores/role.ts';
	import { instanceOperator } from '#lib/stores/instanceOperator.ts';
	import { activeSettingsLink, filterSettingsGroups, visibleSettingsGroups, type SettingsScope } from './nav';
	import * as m from '#lib/paraglide/messages.js';

	let { compact = false }: { compact?: boolean } = $props();

	let query = $state('');
	let tenantId = $derived(page.url.searchParams.get('tenant') ?? '');
	let groups = $derived(filterSettingsGroups(visibleSettingsGroups($tenantRole, undefined, $instanceOperator), query));
	let active = $derived(activeSettingsLink(page.url.pathname));

	const href = (path: string) => (tenantId ? `${path}?tenant=${encodeURIComponent(tenantId)}` : path);
	const scopeLabel = (scope: SettingsScope) =>
		scope === 'personal'
			? m.settings_scopePersonal()
			: $tenantDisplayName
				? m.settings_scopeWorkspace({ name: $tenantDisplayName })
				: m.settings_scopeWorkspaceUnnamed();
</script>

<nav aria-label={m.settings_pagesNav()} class="flex flex-col {compact ? 'gap-3' : 'gap-5'}">
	<label class="relative block">
		<span class="sr-only">{m.settings_filterLabel()}</span>
		<Search class="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
		<input
			bind:value={query}
			type="search"
			placeholder={m.settings_filterLabel()}
			onkeydown={(event) => event.key === 'Escape' && (query = '')}
			class="h-9 w-full rounded-lg border border-input bg-background pl-8 pr-2 text-sm outline-none focus-visible:border-ring max-md:h-11 max-md:text-base"
		/>
	</label>

	{#each groups as group, index (group.id)}
		{#if group.scope !== groups[index - 1]?.scope}
			<p class="m-0 text-sm font-semibold text-foreground {index > 0 ? 'border-t pt-3' : ''}">{scopeLabel(group.scope)}</p>
		{/if}
		<!-- A labelled group, not an h2: the app's legacy global heading styles would override this eyebrow style. -->
		<div role="group" aria-labelledby="settings-group-{group.id}{compact ? '-nav' : ''}">
			<p
				id="settings-group-{group.id}{compact ? '-nav' : ''}"
				class="m-0 px-2.5 pb-1 text-xs font-semibold uppercase tracking-(--letter-spacing-caps) text-muted-foreground"
			>
				{group.label()}
			</p>
			{#if compact}
				{#each group.links as link (link.href)}
					{@const Icon = link.icon}
					<a
						href={href(link.href)}
						onclick={() => (query = '')}
						aria-current={active?.href === link.href ? 'page' : undefined}
						class="flex items-center gap-2 rounded-lg px-2.5 py-1.5 text-sm no-underline
							{active?.href === link.href
							? 'bg-accent font-medium text-foreground'
							: 'text-muted-foreground hover:bg-accent hover:text-foreground'}"
					>
						<Icon class="size-4 shrink-0" aria-hidden="true" />
						{link.label()}
					</a>
				{/each}
			{:else}
				<ul class="m-0 list-none divide-y rounded-xl p-0 ring-1 ring-foreground/10">
					{#each group.links as link (link.href)}
						{@const Icon = link.icon}
						<li>
							<a href={href(link.href)} class="flex min-h-14 items-center gap-3 px-4 py-3 no-underline hover:bg-accent">
								<Icon class="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
								<span class="min-w-0 flex-1">
									<span class="block text-sm font-medium text-foreground">{link.label()}</span>
									<span class="block text-sm text-muted-foreground">{link.description()}</span>
								</span>
								<ChevronRight class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
							</a>
						</li>
					{/each}
				</ul>
			{/if}
		</div>
	{:else}
		<p class="m-0 px-2.5 text-sm text-muted-foreground">{m.settings_filterEmpty({ query })}</p>
	{/each}
</nav>
