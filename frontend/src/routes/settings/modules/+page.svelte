<!--
	Settings → Modules: the workspace's paid modules, their state, and activation with a code (self-hosted).
-->
<script lang="ts">
	import { page } from '$app/state';
	import { api } from '#lib/api.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import SkeletonRows from '#lib/components/SkeletonRows.svelte';
	import ModuleActivation, { type ActivatableModule } from '#lib/components/settings/ModuleActivation.svelte';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';
	import * as m from '#lib/paraglide/messages.js';

	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let finance = $state<ActivatableModule | undefined>();
	let loading = $state(true);
	let error = $state('');

	async function load(id: string) {
		error = '';
		try {
			finance = (await api.listModules(id)).find((module) => module.id === 'finance');
		} catch {
			error = m.modules_loadFailed();
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		const id = tenantId;
		finance = undefined;
		loading = true;
		if (!id) {
			error = m.settings_noTenantSelected();
			loading = false;
			return;
		}
		void load(id);
	});
</script>

<svelte:head>
	<title>{m.settings_modules()} - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="content">
	<SettingsPageHeader scope="workspace" title={m.settings_modules()} description={m.settings_modulesDesc()} />
	{#if error}
		<ErrorAlert message={error} type="error" onDismiss={() => (error = '')} />
	{:else if loading}
		<SkeletonRows rows={3} />
	{:else if finance}
		<ModuleActivation
			{tenantId}
			module={finance}
			title={m.modules_financeTitle()}
			description={m.modules_financeDesc()}
			onActivated={() => load(tenantId)}
		/>
	{:else}
		<p class="text-sm text-muted-foreground">{m.modules_financeNotInstalled()}</p>
	{/if}
</SettingsPageFrame>
