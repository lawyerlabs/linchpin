<script lang="ts">
	/**
	 * Mobile quick add (ADR-009): pick a matter, then add to it. The matter on screen comes first,
	 * then the ones this browser opened last, then the rest by name. Only tasks can be added for
	 * now; notes and documents join when matters can hold them (no placeholder actions).
	 */
	import { page } from '$app/state';
	import { api, type MatterWorkspaceRow } from '#lib/api.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as Sheet from '#lib/components/ui/sheet/index.ts';
	import { Skeleton } from '#lib/components/ui/skeleton/index.ts';
	import { tenantMatterLabels } from '#lib/stores/role.ts';
	import { recentMatterIds } from '#lib/workflows/recentMatters.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { withTenant } from './nav';

	let { open = $bindable(false), tenantId }: { open: boolean; tenantId: string } = $props();

	let status = $state<'loading' | 'ready' | 'error'>('loading');
	let matters = $state<MatterWorkspaceRow[]>([]);
	let query = $state('');

	$effect(() => {
		if (!open) return;
		const tenant = tenantId;
		let current = true;
		status = 'loading';
		query = '';
		(async () => {
			try {
				const rows = await api.listWorkspaceMatters(tenant);
				if (current) [matters, status] = [rows, 'ready'];
			} catch {
				if (current) status = 'error';
			}
		})();
		return () => {
			current = false;
		};
	});

	/** The matter the person is looking at: a matter page or a board filtered to one matter. */
	let currentMatterId = $derived(
		page.url.pathname.match(/^\/matters\/([^/]+)/)?.[1] ??
			(page.url.pathname === '/boards' ? page.url.searchParams.get('matter') : null)
	);

	let ordered = $derived.by(() => {
		const recent = [currentMatterId, ...recentMatterIds(tenantId)].filter((id): id is string => Boolean(id));
		const rank = (matter: MatterWorkspaceRow) => {
			const index = recent.indexOf(matter.id);
			return index === -1 ? recent.length : index;
		};
		return [...matters].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
	});
	let filtered = $derived.by(() => {
		const text = query.trim().toLocaleLowerCase();
		if (!text) return ordered;
		return ordered.filter((matter) =>
			[matter.name, matter.client_name, matter.reference].some((value) => value?.toLocaleLowerCase().includes(text))
		);
	});

	const taskHref = (matter: MatterWorkspaceRow) => withTenant(`/boards?matter=${matter.id}&create=task`, tenantId);
</script>

<Sheet.Root bind:open>
	<Sheet.Content side="bottom" class="max-h-[85dvh] gap-3 px-4 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))]">
		<Sheet.Header class="p-0">
			<Sheet.Title>{m.quickAdd_title()}</Sheet.Title>
			<Sheet.Description>{m.quickAdd_description({ matter: $tenantMatterLabels.singular.toLocaleLowerCase() })}</Sheet.Description>
		</Sheet.Header>
		<Input
			type="search"
			bind:value={query}
			aria-label={m.quickAdd_filter({ matter: $tenantMatterLabels.singular.toLocaleLowerCase() })}
			placeholder={m.quickAdd_filter({ matter: $tenantMatterLabels.singular.toLocaleLowerCase() })}
		/>
		<div class="min-h-0 overflow-y-auto">
			{#if status === 'loading'}
				<div class="grid gap-2" role="status" aria-label={m.common_loading()}>
					<Skeleton class="h-12 w-full" />
					<Skeleton class="h-12 w-full" />
				</div>
			{:else if status === 'error'}
				<p class="text-destructive text-sm" role="alert">{m.quickAdd_failed({ matters: $tenantMatterLabels.plural.toLocaleLowerCase() })}</p>
			{:else if matters.length === 0}
				<p class="text-muted-foreground text-sm">{m.quickAdd_none({ matters: $tenantMatterLabels.plural })}</p>
			{:else if filtered.length === 0}
				<p class="text-muted-foreground text-sm" role="status">{m.quickAdd_noMatch({ matters: $tenantMatterLabels.plural })}</p>
			{:else}
				<ul class="grid gap-1" aria-label={$tenantMatterLabels.plural}>
					{#each filtered as matter (matter.id)}
						<li>
							<a
								href={taskHref(matter)}
								onclick={() => (open = false)}
								class="hover:bg-accent focus-visible:ring-ring flex min-h-12 flex-col justify-center rounded-md px-2 py-1.5 no-underline focus-visible:ring-2 focus-visible:outline-none"
							>
								<span class="font-medium break-words">{m.quickAdd_taskOn({ matter: matter.name })}</span>
								<span class="text-muted-foreground text-xs break-words">
									{[matter.reference, matter.client_name].filter(Boolean).join(' · ')}
								</span>
							</a>
						</li>
					{/each}
				</ul>
			{/if}
		</div>
	</Sheet.Content>
</Sheet.Root>
