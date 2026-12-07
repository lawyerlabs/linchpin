<!--
	Simple page header: title, optional description, back link, eyebrow and status badge, plus `actions`:
	a snippet for arbitrary controls, or a WorkflowHeroAction[] for plain buttons.
	Renders WorkflowHero so every page header looks the same; use WorkflowHero directly for stats or aside.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import WorkflowHero, { type WorkflowHeroAction } from '#lib/components/WorkflowHero.svelte';

	interface Props {
		title: string;
		description?: string;
		backHref?: string;
		backLabel?: string;
		eyebrow?: string;
		badgeLabel?: string;
		badgeTone?: 'neutral' | 'success' | 'warning' | 'danger';
		actions?: Snippet | WorkflowHeroAction[];
	}

	let { actions, ...rest }: Props = $props();
</script>

<WorkflowHero
	{...rest}
	actions={Array.isArray(actions) ? actions : undefined}
	controls={typeof actions === 'function' ? actions : undefined}
/>
