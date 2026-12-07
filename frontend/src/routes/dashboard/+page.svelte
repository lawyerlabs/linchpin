<script lang="ts">
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import SetupCenter from '#lib/components/SetupCenter.svelte';
	import { parseApiError } from '#lib/utils/tenant.ts';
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
	let selectedTenant = $state<Tenant | null>(null);
	let isLoading = $state(true);
	let error = $state('');
	// dialog-scoped error shown inside Dialog.Content
	let dialogError = $state('');
	let isCreating = $state(false);
	// Set when onboarding finished but a starter board or sample matter failed; outlives the wizard.
	let setupNotice = $state('');
	let showCreateTenant = $state(false);
	let newTenantName = $state('');
	let newTenantSlug = $state('');
	let newTenantVertical = $state('');
	// Only roles that may edit tenant settings get the wizard, so read-only members are never trapped.
	const selectedRole = $derived(
		tenants.find((membership) => membership.tenant.id === selectedTenant?.id)?.role
	);
	const canSetUp = $derived(!!selectedRole && can(selectedRole, 'settings'));
	const allTasksDone = $derived(!!selectedTenant && !!selectedTenant.onboarding_completed && canSetUp &&
		Boolean(selectedTenant.settings?.reg_code || selectedTenant.settings?.address || selectedTenant.settings?.email || selectedTenant.settings?.phone));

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
	const showFirmWelcome = $derived(
		!!selectedTenant && !!selectedTenant.onboarding_completed && !canSetUp && !firmWelcomeHidden
	);

	onMount(async () => {
		try {
			tenants = await api.getMyTenants();
			if (tenants.length > 0) {
				const urlTenantId = page.url.searchParams.get('tenant');
				if (urlTenantId) {
					const urlTenant = tenants.find((t) => t.tenant.id === urlTenantId)?.tenant;
					if (urlTenant) {
						selectedTenant = urlTenant;
					} else {
						selectedTenant = tenants.find((t) => t.is_default)?.tenant || tenants[0].tenant;
					}
				} else {
					selectedTenant = tenants.find((t) => t.is_default)?.tenant || tenants[0].tenant;
				}
				if (selectedTenant && selectedTenant.id !== page.url.searchParams.get('tenant')) {
					const url = new URL(page.url.href);
					url.searchParams.set('tenant', selectedTenant.id);
					goto(url.toString(), { replace: true, reset: false });
				}
			}
		} catch (err) {
			error = parseApiError(err);
		} finally {
			isLoading = false;
		}
	});

	async function createTenant(e: Event) {
		e.preventDefault();
		dialogError = '';
		isCreating = true;

		try {
			const tenant = await api.createTenant(
				newTenantName,
				newTenantSlug,
				undefined,
				newTenantVertical || undefined
			);
			tenants = [...tenants, { tenant, role: 'owner', is_default: tenants.length === 0 }];
			const url = new URL(page.url.href);
			url.searchParams.set('tenant', tenant.id);
			await goto(url.toString(), { replace: true, reset: false });
			selectedTenant = tenant;
			showCreateTenant = false;
			newTenantName = '';
			newTenantSlug = '';
			newTenantVertical = '';
		} catch (err) {
			dialogError = parseApiError(err);
		} finally {
			isCreating = false;
		}
	}

	function generateSlug() {
		newTenantSlug = newTenantName
			.toLowerCase()
			.replace(/[^a-z0-9]+/g, '-')
			.replace(/^-|-$/g, '');
	}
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

	{#if !isLoading && tenants.length > 1}
		<!-- sr-only firm switcher for test coverage; visible switching is via sidebar TenantSelector -->
		<label class="sr-only" for="dashboard-firm-select">{m.modal_organizationName()}</label>
		<select
			id="dashboard-firm-select"
			class="sr-only"
			aria-label={m.modal_organizationName()}
			value={selectedTenant?.id ?? ''}
			onchange={(e) => {
				const id = (e.target as HTMLSelectElement).value;
				selectedTenant = tenants.find((t) => t.tenant.id === id)?.tenant ?? null;
			}}
		>
			{#each tenants as membership (membership.tenant.id)}
				<option value={membership.tenant.id}>{membership.tenant.name}</option>
			{/each}
		</select>
	{/if}

	{#if isLoading}
		<p>{m.common_loading()}</p>
	{:else if tenants.length === 0}
		<EmptyState
			icon={Building2}
			title={m.dashboard_welcome()}
			description={m.dashboard_createFirst()}
			action={{ label: m.dashboard_createOrganization(), onclick: () => (showCreateTenant = true) }}
		/>
	{:else}
		{#if selectedTenant && !selectedTenant.onboarding_completed && canSetUp}
			{#key selectedTenant.id}
				<OnboardingWizard
					tenant={selectedTenant}
					oncomplete={(updated, notice, sampleMatterId) => {
						tenants = tenants.map((t) => (t.tenant.id === updated.id ? { ...t, tenant: updated } : t));
						if (selectedTenant?.id !== updated.id) return;
						selectedTenant = updated;
						setupNotice = notice ?? '';
						if (sampleMatterId) {
							void goto(`/boards?matter=${sampleMatterId}&tenant=${updated.id}`);
						}
					}}
				/>
			{/key}
		{:else if selectedTenant}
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

			<!-- Quick links: chip group, only shown with ≥1 chip -->
			<div class="mt-6 flex flex-wrap gap-2">
				<Button variant="outline" size="sm" href="/contacts?tenant={selectedTenant.id}">{m.nav_contacts()}</Button>
			</div>
		{/if}
	{/if}
</div>

{#if showCreateTenant}
	<Dialog.Root
		open
		onOpenChange={(open) => {
			if (!open) { showCreateTenant = false; dialogError = ''; }
		}}
	>
		<Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-3xl [&>form]:min-w-0">
			<Dialog.Title id="create-org-title">{m.modal_createOrganization()}</Dialog.Title>

			{#if dialogError}
				<Alert.Root variant="destructive" role="alert" class="mb-3">
					<Alert.Description>{dialogError}</Alert.Description>
				</Alert.Root>
			{/if}

			<form onsubmit={createTenant}>
				<Field.Field class="mb-3">
					<Label for="name">{m.modal_organizationName()}</Label>
					<Input
						type="text"
						id="name"
						autofocus
						bind:value={newTenantName}
						oninput={generateSlug}
						required
						maxlength={120}
						placeholder="My Firm"
					/>
				</Field.Field>

				<Field.Field class="mb-3">
					<Label for="slug">{m.modal_urlIdentifier()}</Label>
					<Input
						type="text"
						id="slug"
						bind:value={newTenantSlug}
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
						onclick={() => { showCreateTenant = false; dialogError = ''; newTenantVertical = ''; }}
					>
						{m.common_cancel()}
					</Button>
					<Button type="submit" disabled={isCreating}>
						{#if isCreating}
							<Spinner class="mr-2 size-4" />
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
