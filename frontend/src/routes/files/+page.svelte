<script lang="ts">
	import { page } from '$app/state';
	import WorkspaceFiles from '#lib/files/WorkspaceFiles.svelte';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import * as m from '#lib/paraglide/messages.js';

	let tenantId = $derived(page.url.searchParams.get('tenant'));
</script>

<svelte:head><title>{m.files_title()} · Linchpin</title></svelte:head>
<div class="container space-y-4">
	<PageHeader
		eyebrow={m.files_eyebrow()}
		title={m.files_title()}
		description={m.files_pageDesc()}
	/>
	{#if tenantId}
		{#key tenantId}<WorkspaceFiles {tenantId} />{/key}
	{:else}
		<p>{m.errors_noOrganizationSelected()}</p>
	{/if}
</div>
