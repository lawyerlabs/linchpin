<script lang="ts">
  import * as Alert from "#lib/components/ui/alert/index.js";
  import * as Card from "#lib/components/ui/card/index.js";
  import * as Dialog from "#lib/components/ui/dialog/index.js";
  import * as Field from "#lib/components/ui/field/index.js";
  import { Button } from "#lib/components/ui/button/index.js";
  import { Input } from "#lib/components/ui/input/index.js";
  import { Label } from "#lib/components/ui/label/index.js";
  import { NativeSelect } from "#lib/components/ui/native-select/index.js";
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { onMount, untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api, type TenantMembership, type Tenant } from '#lib/api.ts';
	import TodayPanels from '#lib/workflows/TodayPanels.svelte';
	import OnboardingWizard from '#lib/components/OnboardingWizard.svelte';
	import { can } from '#lib/utils/permissions.ts';
	let returnFocusId = $state(untrack(() => page.state?.todayTaskFocus));
	import * as m from '#lib/paraglide/messages.js';

	let tenants = $state<TenantMembership[]>([]);
	let selectedTenant = $state<Tenant | null>(null);
	let isLoading = $state(true);
	let error = $state('');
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

	onMount(async () => {
		try {
			tenants = await api.getMyTenants();
			if (tenants.length > 0) {
				// Check for tenant ID in URL parameter first
				const urlTenantId = page.url.searchParams.get('tenant');
				if (urlTenantId) {
					const urlTenant = tenants.find((t) => t.tenant.id === urlTenantId)?.tenant;
					if (urlTenant) {
						selectedTenant = urlTenant;
					} else {
						// URL tenant not found in user's tenants, fall back to default
						selectedTenant = tenants.find((t) => t.is_default)?.tenant || tenants[0].tenant;
					}
				} else {
					selectedTenant = tenants.find((t) => t.is_default)?.tenant || tenants[0].tenant;
				}
				// Keep the shell on the selected tenant, including when an invalid URL falls back.
				if (selectedTenant && selectedTenant.id !== urlTenantId) {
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
		error = '';

		try {
			const tenant = await api.createTenant(
				newTenantName,
				newTenantSlug,
				undefined,
				newTenantVertical || undefined
			);
			tenants = [...tenants, { tenant, role: 'owner', is_default: tenants.length === 0 }];
			// Point the URL at the new tenant before its wizard renders.
			const url = new URL(page.url.href);
			url.searchParams.set('tenant', tenant.id);
			await goto(url.toString(), { replace: true, reset: false });
			selectedTenant = tenant;
			showCreateTenant = false;
			newTenantName = '';
			newTenantSlug = '';
			newTenantVertical = '';
		} catch (err) {
			error = parseApiError(err);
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
	<div
		class="header flex justify-between items-center mb-6 gap-4 flex-wrap max-[768px]:flex-col max-[768px]:items-stretch"
	>
		<h1>{m.nav_today()}</h1>
		<Button onclick={() => (showCreateTenant = true)}>
			+ {m.dashboard_newOrganization()}
		</Button>
	</div>

	{#if error}
		<Alert.Root variant="destructive" role="alert">{error}</Alert.Root>
	{/if}

	{#if setupNotice}
		<Alert.Root variant="warning" role="status" class="mb-4">{setupNotice}</Alert.Root>
	{/if}

	{#if isLoading}
		<p>{m.common_loading()}</p>
	{:else if tenants.length === 0}
		<Card.Root class="empty-state text-center p-12 p-4">
			<h2>{m.dashboard_welcome()}</h2>
			<p>{m.dashboard_createFirst()}</p>
			<Button onclick={() => (showCreateTenant = true)}>
				{m.dashboard_createOrganization()}
			</Button>
		</Card.Root>
	{:else}
		<!-- Tenant Selector -->
		<div class="tenant-selector mb-6 max-w-[300px] max-[768px]:max-w-full">
			<NativeSelect
				aria-label={m.modal_organizationName()}
				class="w-full"
				onchange={(e) => {
					const id = (e.target as HTMLSelectElement).value;
					selectedTenant = tenants.find((t) => t.tenant.id === id)?.tenant || null;
					setupNotice = '';
					// Update URL with new tenant ID
					if (selectedTenant) {
						const url = new URL(page.url.href);
						url.searchParams.set('tenant', selectedTenant.id);
						goto(url.toString(), { replace: true, reset: false });
					}
				}}
			>
				{#each tenants as membership (membership.tenant.id)}
					<option
						value={membership.tenant.id}
						selected={selectedTenant?.id === membership.tenant.id}
					>
						{membership.tenant.name}
					</option>
				{/each}
			</NativeSelect>
		</div>

		{#if selectedTenant && !selectedTenant.onboarding_completed && canSetUp}
			{#key selectedTenant.id}
				<OnboardingWizard
					tenant={selectedTenant}
					oncomplete={(updated, notice) => {
						tenants = tenants.map((t) => (t.tenant.id === updated.id ? { ...t, tenant: updated } : t));
						// The user may have switched firms while this saved; never pull the shell back.
						if (selectedTenant?.id !== updated.id) return;
						selectedTenant = updated;
						setupNotice = notice ?? '';
					}}
				/>
			{/key}
		{:else if selectedTenant}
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

			<!-- Quick Links -->
			<Card.Root class="quick-links p-4">
				<h3>{m.dashboard_quickActions()}</h3>
				<div class="links-row flex gap-2 flex-wrap">
					<Button variant="outline" href="/contacts?tenant={selectedTenant.id}"
						>{m.nav_contacts()}</Button
					>
				</div>
			</Card.Root>
		{/if}
	{/if}
</div>

{#if showCreateTenant}
	<Dialog.Root
		open
		onOpenChange={(open) => {
			if (!open) showCreateTenant = false;
		}}
	>
		<Dialog.Content
			showCloseButton={false}
			class="max-h-[90dvh] overflow-y-auto sm:max-w-3xl [&>form]:min-w-0"
		>
			<Dialog.Title id="create-org-title">{m.modal_createOrganization()}</Dialog.Title>
			<form onsubmit={createTenant}>
				<Field.Field class="mb-3">
					<Label for="name">{m.modal_organizationName()}</Label>
					<Input
						type="text"
						id="name"
						bind:value={newTenantName}
						oninput={generateSlug}
						required
						placeholder="My Company"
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
						placeholder="my-company"
					/>
					<small>{m.modal_urlIdentifierHint()}</small>
				</Field.Field>

				<Field.Field class="mb-3">
					<Label for="vertical">Industry (optional)</Label>
					<NativeSelect class="w-full" id="vertical" bind:value={newTenantVertical}>
						<option value="">General</option>
						<option value="professional-services">Professional Services</option>
						<option value="product-business">Product Business</option>
					</NativeSelect>
				</Field.Field>

				<div class="mt-4 flex flex-wrap justify-end gap-2 max-md:flex-col-reverse">
					<Button
						variant="outline"
						type="button"
						onclick={() => {
							showCreateTenant = false;
							newTenantVertical = '';
						}}
					>
						{m.common_cancel()}
					</Button>
					<Button type="submit">{m.common_create()}</Button>
				</div>
			</form>
		</Dialog.Content>
	</Dialog.Root>
{/if}
