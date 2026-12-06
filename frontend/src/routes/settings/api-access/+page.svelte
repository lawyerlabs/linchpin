<script lang="ts">
	import { page } from '$app/state';
	import { api, type TenantMembership } from '#lib/api.ts';
	import PersonalAPITokens from '#lib/components/settings/PersonalAPITokens.svelte';
	import ProviderKeys from '#lib/components/settings/ProviderKeys.svelte';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import * as m from '#lib/paraglide/messages.js';

	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let memberships = $state<TenantMembership[]>([]);
	let membership = $derived(memberships.find((row) => row.tenant.id === tenantId));
	let isAdmin = $derived(membership?.role === 'owner' || membership?.role === 'admin');

	$effect(() => {
		api.getMyTenants().then(
			(rows) => (memberships = rows),
			() => (memberships = [])
		);
	});
</script>

<svelte:head>
	<title>{m.apiAccess_title()} - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="content">
	<SettingsPageHeader
		scope="personal"
		title={m.apiAccess_title()}
		description={m.settings_apiAccessDesc()}
		status={membership ? m.apiAccess_workspace({ name: membership.tenant.name }) : undefined}
	/>

	{#if !tenantId}
		<ErrorAlert message={m.settings_noTenantSelected()} />
	{:else}
		<PersonalAPITokens {tenantId} />

		<section id="providers" aria-labelledby="providers-heading" class="space-y-4 border-t pt-8">
			<h2 id="providers-heading" class="text-lg font-semibold">{m.apiAccess_providersHeading()}</h2>
			<p class="max-w-2xl text-sm text-muted-foreground">{m.apiAccess_providersIntro()}</p>
			{#if isAdmin}
				<ProviderKeys {tenantId} />
			{:else if membership}
				<p class="max-w-2xl text-sm">{m.apiAccess_providersAdminOnly()}</p>
			{/if}
		</section>
	{/if}
</SettingsPageFrame>
