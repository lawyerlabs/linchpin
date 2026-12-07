<!--
	Skeleton rows for tables and lists while data loads. Announces `common_loading` to assistive tech.
-->
<script lang="ts">
	import { Skeleton } from '#lib/components/ui/skeleton/index.ts';
	import { cn } from '#lib/utils/cn.ts';
	import * as m from '#lib/paraglide/messages.js';

	interface Props {
		rows?: number;
		/** Cells per row; each cell is one skeleton bar. */
		columns?: number;
		class?: string;
		/** Override the accessible label; defaults to common_loading sr-only text. */
		'aria-label'?: string;
	}

	let { rows = 5, columns = 1, class: className, 'aria-label': ariaLabel }: Props = $props();
</script>

<div class={cn('flex flex-col gap-3', className)} aria-busy="true" role="status" aria-label={ariaLabel}>
	{#if !ariaLabel}<span class="sr-only">{m.common_loading()}</span>{/if}
	{#each { length: rows } as _}
		<div class="flex items-center gap-4" aria-hidden="true">
			{#each { length: columns } as _}
				<Skeleton class="h-5 flex-1" />
			{/each}
		</div>
	{/each}
</div>
