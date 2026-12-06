<script lang="ts">
	import { ExcelImport } from '@svar-ui/svelte-excel-import';
	import { Button } from '#lib/components/ui/button/index.ts';

	// Client-side parse and column mapping only; the server still validates (plan rule 5).
	let open = $state(false);
	let rows = $state(0);
	const fields = [
		{ id: 'date', label: 'Date', required: true },
		{ id: 'description', label: 'Description', required: true },
		{ id: 'amount', label: 'Amount', required: true },
		{ id: 'reference', label: 'Reference' }
	];
</script>

<Button variant="outline" onclick={() => (open = true)}>Import bank statement…</Button>
{#if rows}<p class="text-muted-foreground mt-2 text-sm">{rows} rows mapped (not saved).</p>{/if}
{#if open}
	<ExcelImport
		{fields}
		onimport={(data: unknown[]) => {
			rows = data.length;
			open = false;
		}}
		onclose={() => (open = false)}
	/>
{/if}
