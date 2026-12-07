<script lang="ts">
	import ConfirmDialog from '#lib/components/ConfirmDialog.svelte';
	import { confirmState, settleConfirm } from '#lib/stores/confirm.svelte.ts';

	const current = $derived(confirmState.current);
</script>

{#if current}
	<ConfirmDialog
		open
		title={current.title}
		body={current.body}
		confirmLabel={current.confirmLabel}
		destructive={current.destructive}
		onconfirm={() => settleConfirm(true)}
		oncancel={() => settleConfirm(false)}
	/>
{/if}
