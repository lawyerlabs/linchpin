<script lang="ts" module>
	import type { MatterTask } from '#lib/api.ts';
	export type CardMark = 'pinned' | 'high_priority';
	export interface TaskCardActions {
		task: MatterTask;
		canFlag: boolean;
		inReview: boolean;
		busy?: boolean;
		isCompleted?: boolean;
		applyMark: (task: MatterTask, field: CardMark, value: boolean) => Promise<void>;
	}
</script>
<script lang="ts">
	import Pin from '@lucide/svelte/icons/pin';
	import Flag from '@lucide/svelte/icons/flag';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Tooltip from '#lib/components/ui/tooltip/index.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import * as m from '#lib/paraglide/messages.js';
	let { card }: { card: TaskCardActions } = $props();
	let saving = $state(false);
	let error = $state('');
	async function toggle(field: CardMark) {
		if (saving || card.busy) return;
		saving = true;
		error = '';
		try { await card.applyMark(card.task, field, !card.task[field]); }
		catch (e) { error = parseApiError(e); }
		finally { saving = false; }
	}
</script>
<div class="bg-card flex flex-wrap items-center gap-1 rounded-b-lg px-2" data-task-footer>
	<div class="flex min-w-0 flex-1 flex-wrap gap-1">
		{#if card.inReview}<Badge variant="secondary" data-testid={'workflow-card-in-review-' + card.task.id}>{m.workflows_inReviewBadge()}</Badge>{/if}
		{#if card.isCompleted}<Badge variant="success">{m.workflows_completedBadge()}</Badge>{/if}
	</div>
	<Tooltip.Root>
		<Tooltip.Trigger>
			{#snippet child({ props }: { props: Record<string, any> })}
				<Button
					{...props}
					variant="ghost" size="icon" class="size-11"
					aria-label={m.taskCard_pin({ task: card.task.title })}
					aria-pressed={!!card.task.pinned}
					aria-disabled={saving || !!card.busy}
					onpointerdown={(e) => { props.onpointerdown?.(e); e.stopPropagation(); }}
					onclick={(e) => { props.onclick?.(e); e.stopPropagation(); void toggle('pinned'); }}>
					<Pin class={card.task.pinned ? 'fill-current' : ''} aria-hidden="true"/>
				</Button>
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content>{card.task.pinned ? m.taskCard_unpin({ task: card.task.title }) : m.boards_pinLabel()}</Tooltip.Content>
	</Tooltip.Root>
	<Tooltip.Root>
		<Tooltip.Trigger>
			{#snippet child({ props }: { props: Record<string, any> })}
				{#if card.canFlag}
					<Button
						{...props}
						variant="ghost" size="icon" class="size-11"
						aria-label={m.taskCard_flag({ task: card.task.title })}
						aria-pressed={!!card.task.high_priority}
						aria-disabled={saving || !!card.busy}
						onpointerdown={(e) => { props.onpointerdown?.(e); e.stopPropagation(); }}
						onclick={(e) => { props.onclick?.(e); e.stopPropagation(); void toggle('high_priority'); }}>
						<Flag class={card.task.high_priority ? 'text-destructive fill-current' : ''} aria-hidden="true"/>
					</Button>
				{:else}
					<span {...props} class="inline-flex size-11 items-center justify-center opacity-50" aria-label={m.taskCard_flag({ task: card.task.title })}>
						<Flag class={card.task.high_priority ? 'text-destructive fill-current' : ''} aria-hidden="true"/>
					</span>
				{/if}
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content>{m.boards_flagLabel()}</Tooltip.Content>
	</Tooltip.Root>
	{#if error}<span role="alert" class="text-destructive basis-full text-xs">{error}</span>{/if}
</div>
