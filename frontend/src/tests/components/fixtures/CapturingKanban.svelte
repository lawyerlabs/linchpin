<script lang="ts">
	import type { Component, ComponentProps } from 'svelte';
	import type { Kanban } from '@svar-ui/svelte-kanban';
	import { kanbanMoveCapture } from './kanbanMoveCapture';

	type KanbanProps = ComponentProps<typeof Kanban>;
	let props: KanbanProps = $props();
	const Inner = kanbanMoveCapture.Inner as Component<KanbanProps>;
	kanbanMoveCapture.onmovecard = (ev) => props.onmovecard?.(ev);
</script>

<Inner {...props} />
