<script lang="ts">
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import SetupCenter from '#lib/components/SetupCenter.svelte';
	import { openCreateOrg } from '#lib/stores/createOrg.ts';
	import { hasCompanyProfile, parseApiError } from '#lib/utils/tenant.ts';
	import { onMount, untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api, type TenantMembership, type Tenant } from '#lib/api.ts';
	import TodayPanels from '#lib/workflows/TodayPanels.svelte';
	import OnboardingWizard from '#lib/components/OnboardingWizard.svelte';
	import { can } from '#lib/utils/permissions.ts';
	import Building2 from '@lucide/svelte/icons/building-2';
	import Users2 from '@lucide/svelte/icons/users-2';
	let returnFocusId = $state(untrack(() => page.state?.todayTaskFocus));
	import * as m from '#lib/paraglide/messages.js';

	let tenants = $state<TenantMembership[]>([]);
	// Follows ?tenant=, so the sidebar TenantSelector's goto switches firms without a remount.
	const urlTenantId = $derived(page.url.searchParams.get('tenant'));
	const selectedTenant = $derived<Tenant | null>(
		tenants.find((t) => t.tenant.id === urlTenantId)?.tenant ??
			(tenants.find((t) => t.is_default) ?? tenants[0])?.tenant ??
			null
	);
	let isLoading = $state(true);
	let error = $state('');
	// Set when onboarding finished but a starter board or sample matter failed; outlives the wizard.
	let setupNotice = $state('');
	// Only roles that may edit tenant settings get the wizard, so read-only members are never trapped.
	const selectedRole = $derived(
		tenants.find((membership) => membership.tenant.id === selectedTenant?.id)?.role
	);
	const canSetUp = $derived(!!selectedRole && can(selectedRole, 'settings'));
	const allTasksDone = $derived(!!selectedTenant && !!selectedTenant.onboarding_completed && canSetUp &&
		hasCompanyProfile(selectedTenant));

	// FirmWelcome: dismissed per-tenant via localStorage
	function firmWelcomeDismissed(tenantId: string): boolean {
		try { return !!localStorage.getItem(`firmwelcome-seen-${tenantId}`); } catch { return false; }
	}
	function dismissFirmWelcome(tenantId: string) {
		try { localStorage.setItem(`firmwelcome-seen-${tenantId}`, '1'); } catch { /* private/incognito */ }
		firmWelcomeHidden = true;
	}
	let firmWelcomeHidden = $state(false);
	$effect(() => {
		if (selectedTenant) firmWelcomeHidden = firmWelcomeDismissed(selectedTenant.id);
	});
	// "I'll finish this later": setup stays open but is set aside for this browser session.
	function setupSetAside(tenantId: string): boolean {
		try { return !!sessionStorage.getItem(`onboarding-later-${tenantId}`); } catch { return false; }
	}
	function setSetupAside(tenantId: string, aside: boolean) {
		try {
			if (aside) sessionStorage.setItem(`onboarding-later-${tenantId}`, '1');
			else sessionStorage.removeItem(`onboarding-later-${tenantId}`);
		} catch { /* private/incognito */ }
		// A firm switch during the save must not set aside the firm now on screen.
		if (selectedTenant?.id === tenantId) setupAside = aside;
	}
	let setupAside = $state(false);
	$effect(() => {
		if (selectedTenant) setupAside = setupSetAside(selectedTenant.id);
	});

	const showFirmWelcome = $derived(
		!!selectedTenant && !canSetUp && !firmWelcomeHidden
	);

	// Last unknown ?tenant= id we already reloaded the list for, so a bad id falls back instead of looping.
	let reloadedFor: string | null = null;

	async function loadTenants() {
		reloadedFor = urlTenantId;
		try {
			tenants = await api.getMyTenants();
		} catch (err) {
			error = parseApiError(err);
		} finally {
			isLoading = false;
		}
	}

	onMount(loadTenants);

	$effect(() => {
		if (isLoading) return;
		if (urlTenantId && urlTenantId !== selectedTenant?.id && urlTenantId !== reloadedFor) {
			// e.g. a firm just created from the shell dialog: refresh before treating the id as unknown.
			void loadTenants();
			return;
		}
		if (!selectedTenant || selectedTenant.id === urlTenantId) return;
		const url = new URL(page.url.href);
		url.searchParams.set('tenant', selectedTenant.id);
		goto(url.toString(), { replace: true, reset: false });
	});
</script>

<svelte:head>
	<title>{m.nav_today()} - Linchpin</title>
</svelte:head>

<div class="container">
	<PageHeader title={m.nav_today()} />

	{#if error}
		<Alert.Root variant="destructive" role="alert">{error}</Alert.Root>
	{/if}

	{#if setupNotice}
		<Alert.Root variant="warning" role="status" class="mb-4">{setupNotice}</Alert.Root>
	{/if}

	{#if isLoading}
		<p>{m.common_loading()}</p>
	{:else if tenants.length === 0}
		<EmptyState
			icon={Building2}
			headingLevel={2}
			title={m.dashboard_welcome()}
			description={m.dashboard_createFirst()}
			action={{ label: m.dashboard_createOrganization(), onclick: () => openCreateOrg.set(true) }}
		/>
	{:else}
		{#if selectedTenant && !selectedTenant.onboarding_completed && canSetUp && !setupAside}
			{#key selectedTenant.id}
				<OnboardingWizard
					tenant={selectedTenant}
					onlater={(updated) => {
						tenants = tenants.map((t) => (t.tenant.id === updated.id ? { ...t, tenant: updated } : t));
						setSetupAside(updated.id, true);
					}}
					oncomplete={(updated, notice, sampleMatterId) => {
						tenants = tenants.map((t) => (t.tenant.id === updated.id ? { ...t, tenant: updated } : t));
						if (selectedTenant?.id !== updated.id) return;
						setupNotice = notice ?? '';
						if (sampleMatterId) {
							void goto(`/boards?matter=${sampleMatterId}&tenant=${updated.id}`);
						}
					}}
				/>
			{/key}
		{:else if selectedTenant}
			{#if !selectedTenant.onboarding_completed && canSetUp}
				<Alert.Root role="status" class="mb-4 flex flex-wrap items-center justify-between gap-2">
					<span>{m.onb_laterNotice()}</span>
					<Button size="sm" onclick={() => setSetupAside(selectedTenant!.id, false)}>{m.onb_resumeSetup()}</Button>
				</Alert.Root>
			{/if}
			{#if showFirmWelcome}
				<div class="mb-6 flex items-start gap-4 rounded-lg border p-4" role="region" aria-label="Firm welcome">
					<Users2 aria-hidden="true" class="mt-1 size-5 shrink-0 text-primary" />
					<div class="min-w-0 flex-1">
						<h2 class="mb-1 text-base font-semibold">{m.today_firmWelcomeHeading({ name: selectedTenant.name })}</h2>
						<p class="text-sm text-muted-foreground">{m.today_firmWelcomeBody({ role: selectedRole ?? '' })}</p>
						<div class="mt-3 flex gap-2">
							<Button size="sm" href="/matters?tenant={selectedTenant.id}">{m.today_firmWelcomeCta()}</Button>
							<Button size="sm" variant="ghost" onclick={() => dismissFirmWelcome(selectedTenant!.id)}>{m.today_firmWelcomeDismiss()}</Button>
						</div>
					</div>
				</div>
			{/if}
			{#if canSetUp && selectedTenant.onboarding_completed && !allTasksDone}
				<SetupCenter tenant={selectedTenant} />
			{/if}
			{#key selectedTenant.id}
				<TodayPanels tenantId={selectedTenant.id} timezone={selectedTenant.settings?.timezone}
					role={tenants.find((membership) => membership.tenant.id === selectedTenant?.id)?.role}
					focusId={returnFocusId}
					onFocusRestored={() => { returnFocusId = undefined; void goto(page.url.href, { shallow: true, replace: true, state: { ...page.state, todayTaskFocus: undefined } }); }}
					onOpenTask={async (href, taskId, focusId) => {
						await goto(page.url.href, { shallow: true, replace: true, state: { ...page.state, todayTaskFocus: focusId } });
						void goto(href, { state: { fromTodayTask: taskId } });
					}}
				/>
			{/key}

			<div class="mt-6 flex flex-wrap gap-2" data-testid="today-quick-links">
				<Button variant="outline" size="sm" href="/contacts?tenant={selectedTenant.id}">{m.nav_contacts()}</Button>
			</div>
		{/if}
	{/if}
</div>

