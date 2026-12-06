<script lang="ts">
	import { ExportPopup } from '@svar-ui/svelte-export-popup';
	import { Button } from '#lib/components/ui/button/index.ts';

	let open = $state(false);
	let anchor = $state<HTMLElement>();
	let last = $state('');
</script>

<div bind:this={anchor} class="inline-block">
	<Button variant="outline" onclick={() => (open = true)}>Export…</Button>
</div>
{#if last}<p class="text-muted-foreground mt-2 text-sm">Request: {last}</p>{/if}
{#if open}
	<ExportPopup
		title="Export invoices"
		parent={anchor}
		onexport={(request: unknown) => {
			last = JSON.stringify(request);
			open = false;
		}}
		onclose={() => (open = false)}
	/>
{/if}
