<!--
	Settings shell (#234). The landing page (/settings) is the full list of destinations. Every settings page keeps
	that list beside it on desktop; on phones the page fills the screen with a link back to the list.
-->
<script lang="ts">
	import { page } from '$app/state';
	import SettingsShell from '#lib/components/settings/SettingsShell.svelte';

	let { children } = $props();

	let isLanding = $derived(page.url.pathname === '/settings');
</script>

{#if isLanding}
	{@render children()}
{:else}
	<SettingsShell>{@render children()}</SettingsShell>
{/if}
