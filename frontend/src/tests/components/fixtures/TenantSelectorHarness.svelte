<script lang="ts">
	import * as Sidebar from '#lib/components/ui/sidebar/index.ts';
	import TenantSelector from '#lib/components/TenantSelector.svelte';

	let { oncreate }: { oncreate?: () => void } = $props();
</script>

<Sidebar.Provider>
	<TenantSelector {oncreate} />
</Sidebar.Provider>
