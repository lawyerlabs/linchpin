<!--
	Settings shell (#234). The landing page (/settings) is the full list of destinations. Every settings page keeps
	that list beside it on desktop; on phones the page fills the screen with a link back to the list.
-->
<script lang="ts">
	import { page } from '$app/state';
	import ArrowLeft from '@lucide/svelte/icons/arrow-left';
	import SettingsDirectory from '#lib/components/settings/SettingsDirectory.svelte';
	import * as m from '#lib/paraglide/messages.js';

	let { children } = $props();

	let isLanding = $derived(page.url.pathname === '/settings');
	let tenantId = $derived(page.url.searchParams.get('tenant') ?? '');
</script>

{#if isLanding}
	{@render children()}
{:else}
	<div class="settings-shell md:grid md:grid-cols-[15rem_minmax(0,1fr)] md:gap-6 md:px-4 md:pt-4">
		<aside class="hidden md:block md:sticky md:top-4 md:self-start md:max-h-[calc(100vh-2rem)] md:overflow-y-auto md:pb-4">
			<SettingsDirectory compact />
		</aside>
		<div class="min-w-0">
			<a
				href={tenantId ? `/settings?tenant=${encodeURIComponent(tenantId)}` : '/settings'}
				class="mx-3 mt-3 inline-flex min-h-11 items-center gap-1.5 text-sm font-medium no-underline md:hidden"
			>
				<ArrowLeft class="size-4" aria-hidden="true" />
				{m.settings_title()}
			</a>
			{@render children()}
		</div>
	</div>
{/if}
