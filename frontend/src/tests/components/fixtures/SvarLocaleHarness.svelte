<script lang="ts">
	import { FilterBuilder } from '@svar-ui/svelte-filter';
	import SvarRoot from '#lib/components/svar/SvarRoot.svelte';
</script>

<SvarRoot words={{ filter: { 'Add filter': 'Add matter filter' } }}>
	<FilterBuilder fields={[{ id: 'name', label: 'Name', type: 'text' }]} />
</SvarRoot>
