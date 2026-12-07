<script lang="ts">
	/**
	 * Organisation switcher in the app sidebar header. Loads the person's tenant memberships and
	 * switches the active tenant through the `tenant` query parameter.
	 * Must render inside a Sidebar.Provider (uses Sidebar.MenuButton).
	 */
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import Building2 from '@lucide/svelte/icons/building-2';
	import Check from '@lucide/svelte/icons/check';
	import ChevronsUpDown from '@lucide/svelte/icons/chevrons-up-down';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.ts';
	import * as Sidebar from '#lib/components/ui/sidebar/index.ts';
	import Plus from '@lucide/svelte/icons/plus';
	import { tenantSwitchUrl } from '#lib/utils/tenant.ts';
	import { get } from 'svelte/store';
	import { getMemberships, cachedMemberships } from '#lib/stores/role.ts';
	import type { TenantMembership } from '#lib/api.ts';
	import * as m from '#lib/paraglide/messages.js';

	interface Props {
		oncreate?: () => void;
	}

	let { oncreate }: Props = $props();
	// A remounted switcher starts from the cached list, so it never shows "…" when the data is already known.
	let tenants = $state<TenantMembership[]>(get(cachedMemberships) ?? []);
	let isLoading = $state(get(cachedMemberships) === null);

	const sidebar = Sidebar.useSidebar();

	let selectedTenant = $derived(tenants.find((t) => t.tenant.id === page.url.searchParams.get('tenant')));

	let label = $derived(
		isLoading
			? '…'
			: (selectedTenant?.tenant.name ??
					(tenants.length === 0 ? m.nav_noOrganizations() : m.nav_selectOrganization()))
	);

	$effect(() => {
		if (isLoading) loadTenants();
	});

	// A firm created from the shell dialog is in the URL before it is in this list: refresh once per unknown id.
	let reloadedFor: string | null = null;
	$effect(() => {
		const id = page.url.searchParams.get('tenant');
		if (isLoading || !id || id === reloadedFor || tenants.some((t) => t.tenant.id === id)) return;
		reloadedFor = id;
		loadTenants(true);
	});

	// Keeps the current list on screen until the refreshed one arrives; only a failure with no data clears it.
	async function loadTenants(refresh = false) {
		try {
			tenants = await getMemberships(refresh);
		} catch {
			if (isLoading) tenants = [];
		} finally {
			isLoading = false;
		}
	}

	function selectTenant(tenantId: string) {
		goto(tenantSwitchUrl(page, tenantId).toString(), { replace: true, reset: false });
	}
</script>

<Sidebar.Menu class="tenant-selector">
	<Sidebar.MenuItem>
		<DropdownMenu.Root>
			<DropdownMenu.Trigger disabled={isLoading || tenants.length === 0}>
				{#snippet child({ props })}
					<Sidebar.MenuButton
						{...props}
						size="lg"
						variant="outline"
						tooltipContent={label}
						class="data-open:bg-sidebar-accent"
					>
						<span class="bg-muted text-muted-foreground flex size-8 shrink-0 items-center justify-center rounded-md">
							<Building2 aria-hidden="true" />
						</span>
						<span class="min-w-0 flex-1 truncate text-start font-medium">{label}</span>
						<ChevronsUpDown class="text-muted-foreground ms-auto" aria-hidden="true" />
					</Sidebar.MenuButton>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content
				class="min-w-56"
				align="start"
				side={sidebar.isMobile ? 'bottom' : 'right'}
			>
				<DropdownMenu.Label class="text-muted-foreground text-xs">{m.nav_selectOrganization()}</DropdownMenu.Label>
				{#each tenants as membership (membership.tenant.id)}
					<DropdownMenu.Item onSelect={() => selectTenant(membership.tenant.id)} class="gap-2">
						<span class="min-w-0 flex-1 truncate">{membership.tenant.name}</span>
						<span class="text-muted-foreground text-xs capitalize">{membership.role}</span>
						{#if membership.tenant.id === selectedTenant?.tenant.id}
							<Check aria-label="Selected" />
						{/if}
					</DropdownMenu.Item>
				{/each}
			{#if oncreate}
					<DropdownMenu.Separator />
					<DropdownMenu.Item onSelect={oncreate} class="gap-2">
						<Plus class="size-4 shrink-0" aria-hidden="true" />
						{m.dashboard_createOrganization()}
					</DropdownMenu.Item>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</Sidebar.MenuItem>
</Sidebar.Menu>
