<script lang="ts">
	import { page } from '$app/state';
	import Banking from './Banking.svelte';

	let tenant = $derived(page.url.searchParams.get('tenant') ?? '');
</script>

{#key tenant}
	<Banking {tenant} />
{/key}
