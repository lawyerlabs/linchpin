<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { onMount } from 'svelte';
	import '../tailwind.css';
	import { page } from '$app/state';
	import { api, type Tenant } from '#lib/api.ts';
	import { aiEnabled } from '#lib/stores/ai.ts';
	import { readableModules, writableModules } from '#lib/stores/moduleWrite.ts';
	import { authStore, isAuthenticated as authState } from '#lib/stores/auth.ts';
	import { instanceOperator, loadTenantRole, resetTenantRole, tenantMatterLabels, tenantRole } from '#lib/stores/role.ts';
	import BackupHealthBanner from '#lib/components/BackupHealthBanner.svelte';
	import ConfirmHost from '#lib/components/ConfirmHost.svelte';
	import { pluginManager, type PluginNavigationItem } from '#lib/plugins/index.ts';
	import ChatBubble from '#lib/components/ChatBubble.svelte';
	import AppSidebar from '#lib/components/shell/AppSidebar.svelte';
	import WorkspaceSearch from '#lib/components/shell/WorkspaceSearch.svelte';
	import { buildNavigation } from '#lib/components/shell/nav.ts';
	import MobileTopBar from '#lib/components/shell/MobileTopBar.svelte';
	import * as Sidebar from '#lib/components/ui/sidebar/index.ts';
	import { Toaster } from '#lib/components/ui/sonner/index.ts';
	import { goto } from '$app/navigation';
	import CreateOrganizationDialog from '#lib/components/CreateOrganizationDialog.svelte';
	import { openCreateOrg } from '#lib/stores/createOrg.ts';

	let { children } = $props();

	let showCreate = $state(false);
	// Any screen can open the layout-level dialog by setting this store to true.
	$effect(() => { if ($openCreateOrg) { showCreate = true; openCreateOrg.set(false); } });

	async function onTenantCreated(tenant: Tenant) {
		await goto(`/dashboard?tenant=${tenant.id}`, { replace: true, reset: false });
	}

	const SIDEBAR_COLLAPSED_KEY = 'sidebar-collapsed';

	let isAuthenticated = $derived($authState);
	let pluginNavItems = $state<PluginNavigationItem[]>([]);
	let chatOpen = $state(false);
	const chatTenant = $derived(page.url.searchParams.get('tenant'));
	$effect(() => { chatTenant; chatOpen = false; });
	let search = $state<WorkspaceSearch>();
	let addons = $state<Awaited<ReturnType<typeof api.listModules>>>([]);
	const assistantModule = $derived(addons.find((module) => module.id === 'assistant'));
	const routeModule = $derived(/^\/modules\/([^/]+)/.exec(page.url.pathname)?.[1] ?? (/^\/finance(\/|$)/.test(page.url.pathname) ? 'finance' : (/^\/calendar(\/|$)/.test(page.url.pathname) ? 'calendar' : undefined)));
	let nav = $derived(buildNavigation(pluginNavItems, () => $tenantMatterLabels.plural, addons, $instanceOperator));
	let sidebarOpen = $state(true);
	let operatorUserID = $state<string | null>(null);
	let operatorRequest = 0;
	$effect(() => {
		const request = ++operatorRequest;
		const accessToken = $authStore.accessToken;
		operatorUserID = null;
		instanceOperator.set(false);
		if (!isAuthenticated) {
			return;
		}
		void api.getCurrentUser().then((user) => {
			if (request !== operatorRequest || accessToken !== $authStore.accessToken) return;
			operatorUserID = user.id;
			instanceOperator.set(user.is_instance_operator === true);
		}).catch(() => {
			if (request === operatorRequest && accessToken === $authStore.accessToken) instanceOperator.set(false);
		});
	});

	const tenantParam = $derived(page.url.searchParams.get('tenant'));
	$effect(() => {
		const tenantId = tenantParam;
		addons = [];
		aiEnabled.set(false);
		writableModules.set(new Set());
		readableModules.set(new Set());
		if (!tenantId || !isAuthenticated) return;

		let current = true;
		let sequence = 0;
		async function refresh(id: string) {
			const request = ++sequence;
			try {
				const [tenant, installed] = await Promise.all([
					api.getTenant(id),
					api.listModules(id).catch(() => [])
				]);
				if (current && request === sequence) {
					addons = installed.filter(module => module.access.read);
					aiEnabled.set(tenant.ai_enabled !== false);
					writableModules.set(new Set(installed.filter(module => module.access.write).map(module => module.id)));
					readableModules.set(new Set(addons.map(module => module.id)));
				}
			} catch {
				if (current && request === sequence) {
					addons = [];
					aiEnabled.set(false);
					writableModules.set(new Set());
					readableModules.set(new Set());
				}
			}
		}
		const update = () => { void refresh(tenantId); };
		window.addEventListener('chat-agents-updated', update);
		update();
		const timer = window.setInterval(update, 300_000);
		window.addEventListener('focus', update);
		return () => {
			current = false;
			window.clearInterval(timer);
			window.removeEventListener('focus', update);
			window.removeEventListener('chat-agents-updated', update);
		};
	});

	// Load plugins when tenant changes
	$effect(() => {
		const tenantId = page.url.searchParams.get('tenant');
		if (tenantId && isAuthenticated) {
			pluginManager.loadPlugins(tenantId);
		} else {
			pluginManager.clear();
		}
	});

	// Know the person's role in this tenant so screens can hide changes they may not make
	$effect(() => {
		const tenantId = page.url.searchParams.get('tenant');
		if (isAuthenticated) {
			loadTenantRole(tenantId);
		} else {
			resetTenantRole();
		}
	});

	// Subscribe to plugin navigation changes
	$effect(() => {
		const unsubscribe = pluginManager.subscribe(() => {
			pluginNavItems = pluginManager.getNavigation();
		});
		return unsubscribe;
	});

	onMount(() => {
		try {
			sidebarOpen = localStorage.getItem(SIDEBAR_COLLAPSED_KEY) !== 'true';
		} catch {
			// Storage unavailable: keep the default.
		}
	});

	function persistSidebar(open: boolean) {
		try {
			localStorage.setItem(SIDEBAR_COLLAPSED_KEY, String(!open));
		} catch {
			// Storage unavailable: the state still applies for this page.
		}
	}

	function handleLogout() {
		operatorUserID = null;
		instanceOperator.set(false);
		api.logout();
		pluginManager.clear();
		resetTenantRole();
		window.location.href = '/login';
	}
</script>

<a
	href="#main-content"
	class="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded-md focus:bg-background focus:px-3 focus:py-2 focus:text-foreground focus:outline-2 focus:outline-offset-2 focus:outline-ring"
>{m.layout_skipToMain()}</a>

{#if isAuthenticated}
	<Sidebar.Provider bind:open={sidebarOpen} onOpenChange={persistSidebar} class="app-authenticated">
		<WorkspaceSearch bind:this={search} {nav} />
		<AppSidebar {nav} onSearch={() => search?.openSearch()} onLogout={handleLogout} oncreate={() => (showCreate = true)} />
		<Sidebar.Inset id="main-content" tabindex={-1} class="min-w-0 pb-8 max-lg:pb-[calc(var(--mobile-dock-offset)+4rem)]">
			<MobileTopBar {nav} oncreate={() => (showCreate = true)} askOpen={chatOpen} onAsk={$aiEnabled ? () => (chatOpen = !chatOpen) : undefined} onLogout={handleLogout} onSearch={() => search?.openSearch()} />
			<div class="pt-8 max-lg:pt-4">
				{#if chatTenant && ($tenantRole === 'owner' || $tenantRole === 'admin')}
					{#key chatTenant}<BackupHealthBanner tenantId={chatTenant} />{/key}
				{/if}
				{#if routeModule && !addons.some(module => module.id === routeModule)}
					<p role="status">{m.module_routesUnavailable()}</p>
				{:else}
					{@render children()}
				{/if}
			</div>
		</Sidebar.Inset>
		{#if $aiEnabled}
			{#key chatTenant}
				{#key $authStore.refreshToken}
					<ChatBubble bind:open={chatOpen} assistant={assistantModule?.access.enabled ? { readOnly: !assistantModule.access.write } : null} />
				{/key}
			{/key}
		{/if}
		<ConfirmHost />
	</Sidebar.Provider>
{:else}
	<div class="app">
		<!-- svelte-ignore a11y_no_noninteractive_tabindex: tabindex=-1 lets the skip link move focus to this main -->
		<main id="main-content" tabindex={-1} class="main-content">
			{@render children()}
		</main>
	</div>
{/if}

<CreateOrganizationDialog bind:open={showCreate} oncreated={onTenantCreated} />

<Toaster />

<style>
	.app {
		min-height: 100vh;
		display: flex;
		flex-direction: column;
	}

	.main-content {
		flex: 1;
		min-width: 0;
		padding: 2rem 0;
	}

	@media (width < 64rem) {
		.main-content {
			padding: 1rem 0;
		}
	}
</style>
