<script lang="ts">
	import BackupStatusCard from '#lib/components/settings/BackupStatusCard.svelte';
	import SettingsDirectory from '#lib/components/settings/SettingsDirectory.svelte';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';
	import { tenantRole } from '#lib/stores/role.ts';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';

	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
</script>

<svelte:head>
	<title>{m.settings_title()} - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="content">
	<SettingsPageHeader scope="workspace" title={m.settings_title()} description={m.settings_hubDesc()} />
	{#if tenantId && ($tenantRole === 'owner' || $tenantRole === 'admin')}
		{#key tenantId}<BackupStatusCard />{/key}
	{/if}
	<SettingsDirectory />
</SettingsPageFrame>
