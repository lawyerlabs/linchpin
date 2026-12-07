<!--
	Empty state: icon, title, one-line reason and one primary action. `compact` is the in-card variant.
-->
<script lang="ts">
	import type { Component, Snippet } from 'svelte';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Empty from '#lib/components/ui/empty/index.ts';
	import { cn } from '#lib/utils/cn.ts';

	export type EmptyStateAction = { label: string; href?: string; onclick?: () => void };

	// Lucide icons accept any SVG attribute; use a permissive type so callers can pass any icon.
	type IconComponent = Component<Record<string, unknown>>;

	interface Props {
		icon?: IconComponent;
		title: string;
		description?: string;
		action?: EmptyStateAction;
		secondary?: Snippet;
		compact?: boolean;
		/** Set to expose the title as a heading at this aria-level (one below the surrounding heading); omitted = plain text. */
		headingLevel?: number;
		class?: string;
	}

	let { icon: Icon, title, description, action, secondary, compact = false, headingLevel, class: className }: Props = $props();
</script>

<Empty.Root class={cn(compact ? 'gap-3 border-0 p-4' : 'border', className)}>
	<Empty.Header>
		{#if Icon}
			<Empty.Media variant="icon">
				<Icon aria-hidden="true" />
			</Empty.Media>
		{/if}
		<Empty.Title role={headingLevel != null ? 'heading' : undefined} aria-level={headingLevel}>{title}</Empty.Title>
		{#if description}
			<Empty.Description>{description}</Empty.Description>
		{/if}
	</Empty.Header>
	{#if action || secondary}
		<Empty.Content>
			{#if action}
				<Button size={compact ? 'sm' : 'default'} href={action.href} onclick={action.onclick}>{action.label}</Button>
			{/if}
			{@render secondary?.()}
		</Empty.Content>
	{/if}
</Empty.Root>
