<script lang="ts">
	import * as AlertDialog from '#lib/components/ui/alert-dialog/index.js';
	import * as m from '#lib/paraglide/messages.js';

	let {
		open,
		title,
		body = '',
		confirmLabel = m.common_confirm(),
		destructive = false,
		busy = false,
		onconfirm,
		oncancel
	}: {
		open: boolean;
		title: string;
		/** What will happen and whether it can be undone. */
		body?: string;
		confirmLabel?: string;
		destructive?: boolean;
		busy?: boolean;
		onconfirm: () => void;
		oncancel: () => void;
	} = $props();

	let cancelButton = $state<HTMLButtonElement | null>(null);
</script>

<AlertDialog.Root
	{open}
	onOpenChange={(next) => {
		if (!next && !busy) oncancel();
	}}
>
	<AlertDialog.Content
		onOpenAutoFocus={(event) => {
			// Destructive actions start on Cancel so a stray Enter cannot confirm them.
			if (!destructive) return;
			event.preventDefault();
			cancelButton?.focus();
		}}
	>
		<AlertDialog.Header>
			<AlertDialog.Title>{title}</AlertDialog.Title>
			{#if body}
				<AlertDialog.Description>{body}</AlertDialog.Description>
			{/if}
		</AlertDialog.Header>
		<AlertDialog.Footer>
			<AlertDialog.Cancel bind:ref={cancelButton} disabled={busy}>
				{m.common_cancel()}
			</AlertDialog.Cancel>
			<AlertDialog.Action
				variant={destructive ? 'destructive' : 'default'}
				disabled={busy}
				onclick={(event) => {
					// Keep the dialog open until the caller closes it, and own the decision here.
					event.preventDefault();
					onconfirm();
				}}
			>
				{confirmLabel}
			</AlertDialog.Action>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
