<script lang="ts">
	import type { KanbanCard, CardShape } from '@svar-ui/svelte-kanban';
	import TaskCardBody from './TaskCardBody.svelte';
	import type { TaskCardActions } from './TaskCardFooter.svelte';

	export interface WorkflowKanbanCard extends KanbanCard, TaskCardActions {
		reference?: string;
		today: string;
		matterName: string;
		assigneeLabel: string;
	}

	let {
		card
	}: {
		card: KanbanCard;
		cardShape?: CardShape;
	} = $props();

	let item = $derived(card as WorkflowKanbanCard);
</script>

<!-- Note: SVAR CardWrapper wraps this component inside <article role="button" tabindex="0">, so keep contents non-interactive. -->
<div data-testid="workflow-card-{item.id}">
	<TaskCardBody task={item.task} matterName={item.matterName} reference={item.reference} assignee={item.assigneeLabel} today={item.today} completed={item.isCompleted}/>
</div>
