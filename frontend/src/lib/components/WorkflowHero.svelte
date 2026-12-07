<script lang="ts" module>
	export type WorkflowHeroAction = {
		label: string;
		variant?: 'primary' | 'secondary';
		href?: string;
		onclick?: () => void;
		disabled?: boolean;
		type?: 'button' | 'submit';
		form?: string;
	};

	export type WorkflowHeroStat = {
		label: string;
		value: string;
		detail?: string;
		tone?: 'default' | 'success' | 'warning' | 'danger';
		href?: string;
	};

	export type WorkflowHeroAside = {
		kicker?: string;
		title: string;
		body: string;
		linkLabel?: string;
		href?: string;
		items?: string[];
	};
</script>

<script lang="ts">
	/**
	 * Page header for workflow screens (plan Phase 3): title, status badge, actions, key figures
	 * and an optional "next step" panel. `workflow-hero` stays as a hook for E2E readiness checks.
	 */
	import ArrowLeft from '@lucide/svelte/icons/arrow-left';
	import type { Snippet } from 'svelte';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Card from '#lib/components/ui/card/index.ts';
	import { cn } from '#lib/utils/cn.ts';

	interface Props {
		eyebrow?: string;
		title: string;
		description?: string;
		backHref?: string;
		backLabel?: string;
		badgeLabel?: string;
		badgeTone?: 'neutral' | 'success' | 'warning' | 'danger';
		actions?: WorkflowHeroAction[];
		/** Arbitrary controls rendered after `actions` (see PageHeader). */
		controls?: Snippet;
		stats?: WorkflowHeroStat[];
		aside?: WorkflowHeroAside | null;
	}

	let {
		eyebrow = '',
		title,
		description = '',
		backHref,
		backLabel,
		badgeLabel,
		badgeTone = 'neutral',
		actions = [],
		controls,
		stats = [],
		aside = null
	}: Props = $props();

	const badgeVariant = {
		neutral: 'outline',
		success: 'success',
		warning: 'warning',
		danger: 'destructive'
	} as const;

	const statTone = {
		default: 'bg-muted/40',
		success: 'bg-success/10 border-success/30',
		warning: 'bg-warning/10 border-warning/30',
		danger: 'bg-destructive/10 border-destructive/30'
	} as const;
</script>

{#snippet statBody(stat: WorkflowHeroStat)}
	<span class="text-muted-foreground text-xs">{stat.label}</span>
	<strong class="text-xl leading-none font-semibold tabular-nums">{stat.value}</strong>
	{#if stat.detail}
		<span class="text-muted-foreground text-xs">{stat.detail}</span>
	{/if}
{/snippet}

<Card.Root
	class={cn(
		'workflow-hero grid gap-6 p-6 max-sm:p-5',
		aside && 'min-[901px]:grid-cols-[minmax(0,1.7fr)_minmax(18rem,0.95fr)]'
	)}
>
	<div class="flex min-w-0 flex-col gap-5">
		{#if backHref && backLabel}
			<a class="text-muted-foreground hover:text-primary inline-flex w-fit items-center gap-1.5 text-sm" href={backHref}>
				<ArrowLeft class="size-4" aria-hidden="true" />
				{backLabel}
			</a>
		{/if}

		{#if eyebrow || badgeLabel}
			<div class="flex flex-wrap items-center gap-3">
				{#if eyebrow}
					<span class="text-muted-foreground text-xs font-semibold tracking-wider uppercase">{eyebrow}</span>
				{/if}
				{#if badgeLabel}
					<Badge variant={badgeVariant[badgeTone]}>{badgeLabel}</Badge>
				{/if}
			</div>
		{/if}

		<div class="flex items-start justify-between gap-4 max-[900px]:flex-col">
			<div class="max-w-3xl">
				<!-- Size and weight come from the shared page-title style (app.css). -->
				<h1>{title}</h1>
				{#if description}
					<p class="text-muted-foreground mt-2 max-w-2xl text-sm">{description}</p>
				{/if}
			</div>

			{#if actions.length > 0 || controls}
				<div class="flex flex-wrap justify-end gap-2 max-[900px]:justify-start max-sm:w-full max-sm:flex-col">
					{#each actions as action}
						{#if action.href}
							<Button
								href={action.disabled ? undefined : action.href}
								aria-disabled={action.disabled}
								variant={action.variant === 'secondary' ? 'outline' : 'default'}
							>
								{action.label}
							</Button>
						{:else}
							<Button
								type={action.type || 'button'}
								form={action.form}
								variant={action.variant === 'secondary' ? 'outline' : 'default'}
								onclick={action.onclick}
								disabled={action.disabled}
							>
								{action.label}
							</Button>
						{/if}
					{/each}
					{@render controls?.()}
				</div>
			{/if}
		</div>

		{#if stats.length > 0}
			<div class="grid grid-cols-[repeat(auto-fit,minmax(10rem,1fr))] gap-3 max-sm:grid-cols-1">
				{#each stats as stat}
					{@const tone = cn('border-border flex flex-col gap-1.5 rounded-lg border p-3.5', statTone[stat.tone || 'default'])}
					{#if stat.href}
						<a class={cn(tone, 'hover:border-foreground/30 text-inherit')} href={stat.href}>
							{@render statBody(stat)}
						</a>
					{:else}
						<div class={tone}>
							{@render statBody(stat)}
						</div>
					{/if}
				{/each}
			</div>
		{/if}
	</div>

	{#if aside}
		<aside class="bg-foreground text-background flex flex-col justify-between gap-4 rounded-lg p-5">
			{#if aside.kicker}
				<div class="text-background/70 text-xs tracking-wider uppercase">{aside.kicker}</div>
			{/if}
			<!-- `!`: the legacy `.app-authenticated h2` colour (app.css) outranks utilities until Phase 7. -->
			<h2 class="text-background!">{aside.title}</h2>
			<p class="text-background/75">{aside.body}</p>

			{#if aside.items?.length}
				<ul class="text-background/75 grid list-disc gap-2 ps-4">
					{#each aside.items as item}
						<li>{item}</li>
					{/each}
				</ul>
			{/if}

			{#if aside.href && aside.linkLabel}
				<a class="text-background w-fit font-semibold underline-offset-4 hover:underline" href={aside.href}>
					{aside.linkLabel}
				</a>
			{/if}
		</aside>
	{/if}
</Card.Root>
