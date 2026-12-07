<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { onMount } from 'svelte';
	import '../tailwind.css';
	import { page } from '$app/state';
	import { api } from '#lib/api.ts';
	import { aiEnabled } from '#lib/stores/ai.ts';
	import { authStore, isAuthenticated as authState } from '#lib/stores/auth.ts';
	import { loadTenantRole, resetTenantRole, tenantMatterLabels, tenantRole } from '#lib/stores/role.ts';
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
	import * as Dialog from '#lib/components/ui/dialog/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { Label } from '#lib/components/ui/label/index.ts';
	import { Spinner } from '#lib/components/ui/spinner/index.ts';
	import { goto } from '$app/navigation';
	import { parseApiError } from '#lib/utils/tenant.ts';

	let { children } = $props();

	let showCreate = $state(false);
	let newName = $state('');
	let newSlug = $state('');
	let newVertical = $state('');
	let isCreating = $state(false);
	let createError = $state('');

	function generateSlug() {
		newSlug = newName.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
	}

	async function createTenantFromShell(e: Event) {
		e.preventDefault();
		createError = '';
		isCreating = true;
		try {
			const tenant = await api.createTenant(newName, newSlug, undefined, newVertical || undefined);
			showCreate = false;
			newName = ''; newSlug = ''; newVertical = '';
			await goto(`/dashboard?tenant=${tenant.id}`, { replace: true, reset: false });
		} catch (err) {
			createError = parseApiError(err);
		} finally {
			isCreating = false;
		}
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
	const routeModule = $derived(/^\/modules\/([^/]+)/.exec(page.url.pathname)?.[1]);
	let nav = $derived(buildNavigation(pluginNavItems, () => $tenantMatterLabels.plural, addons));
	let sidebarOpen = $state(true);

	const tenantParam = $derived(page.url.searchParams.get('tenant'));
	$effect(() => {
		const tenantId = tenantParam;
		addons = [];
		aiEnabled.set(false);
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
				}
			} catch {
				if (current && request === sequence) {
					addons = [];
					aiEnabled.set(false);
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
		api.logout();
		pluginManager.clear();
		resetTenantRole();
		window.location.href = '/login';
	}
</script>

{#if isAuthenticated}
	<Sidebar.Provider bind:open={sidebarOpen} onOpenChange={persistSidebar} class="app-authenticated">
		<WorkspaceSearch bind:this={search} {nav} />
		<AppSidebar {nav} onSearch={() => search?.openSearch()} onLogout={handleLogout} oncreate={() => (showCreate = true)} />
		<Sidebar.Inset class="min-w-0 pb-8 max-[1024px]:pb-[calc(var(--mobile-dock-offset)+4rem)]">
			<MobileTopBar {nav} oncreate={() => (showCreate = true)} askOpen={chatOpen} onAsk={$aiEnabled ? () => (chatOpen = !chatOpen) : undefined} onLogout={handleLogout} onSearch={() => search?.openSearch()} />
			<div class="pt-8 max-[1024px]:pt-4">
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
		<main class="main-content">
			{@render children()}
		</main>
	</div>
{/if}

{#if showCreate}
	<Dialog.Root
		open
		onOpenChange={(open) => {
			if (!open) { showCreate = false; createError = ''; }
		}}
	>
		<Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-3xl [&>form]:min-w-0">
			<Dialog.Title id="shell-create-org-title">{m.modal_createOrganization()}</Dialog.Title>

			{#if createError}
				<Alert.Root variant="destructive" role="alert" class="mb-3">
					<Alert.Description>{createError}</Alert.Description>
				</Alert.Root>
			{/if}

			<form onsubmit={createTenantFromShell}>
				<Field.Field class="mb-3">
					<Label for="shell-name">{m.modal_organizationName()}</Label>
					<Input
						type="text"
						id="shell-name"
						autofocus
						bind:value={newName}
						oninput={generateSlug}
						required
						maxlength={120}
						placeholder="My Firm"
					/>
				</Field.Field>

				<Field.Field class="mb-3">
					<Label for="shell-slug">{m.modal_urlIdentifier()}</Label>
					<Input
						type="text"
						id="shell-slug"
						bind:value={newSlug}
						required
						pattern="[a-z0-9][a-z0-9-]*[a-z0-9]"
						placeholder="my-firm"
					/>
					<small>{m.onb_identifierHelp()}</small>
				</Field.Field>

				<div class="mt-4 flex flex-wrap justify-end gap-2 max-md:flex-col-reverse">
					<Button
						variant="outline"
						type="button"
						disabled={isCreating}
						onclick={() => { showCreate = false; createError = ''; newVertical = ''; }}
					>
						{m.common_cancel()}
					</Button>
					<Button type="submit" disabled={isCreating}>
						{#if isCreating}
							<Spinner class="mr-2 size-4" aria-hidden="true" />
							{m.onb_creating()}
						{:else}
							{m.modal_createOrganization()}
						{/if}
					</Button>
				</div>
			</form>
		</Dialog.Content>
	</Dialog.Root>
{/if}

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

	@media (max-width: 1024px) {
		.main-content {
			padding: 1rem 0;
		}
	}
</style>
