<script lang="ts">
	import { page } from '$app/state';
	import WorkspaceFiles from '#lib/files/WorkspaceFiles.svelte';
	import * as m from '#lib/paraglide/messages.js';

	let tenantId = $derived(page.url.searchParams.get('tenant'));
</script>

<svelte:head><title>{m.files_title()} · Linchpin</title></svelte:head>
<div class="container space-y-4">
	<h1>{m.files_title()}</h1>
	{#if tenantId}
		{#key tenantId}<WorkspaceFiles {tenantId} />{/key}
	{:else}
		<p>{m.errors_noOrganizationSelected()}</p>
	{/if}
</div>
