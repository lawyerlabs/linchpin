<script lang="ts">
	import ChevronLeft from '@lucide/svelte/icons/chevron-left';
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import type { Snippet } from 'svelte';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as m from '#lib/paraglide/messages.js';

	let { label, itemCount, desktopColumns, children }: {
		label: string;
		itemCount: number;
		desktopColumns: 'md:grid-cols-2' | 'md:grid-cols-3';
		children: Snippet;
	} = $props();
	let track = $state<HTMLDivElement>();
	let before = $state(false);
	let after = $state(false);

	function updateControls() {
		if (!track) return;
		before = track.scrollLeft > 1;
		after = track.scrollLeft + track.clientWidth < track.scrollWidth - 1;
	}

	$effect(() => {
		if (!track || !itemCount) return;
		const observer = new ResizeObserver(updateControls);
		observer.observe(track);
		return () => observer.disconnect();
	});

	function move(direction: -1 | 1) {
		const first = track?.firstElementChild;
		const second = first?.nextElementSibling;
		if (!first || !second) return;
		const step = second.getBoundingClientRect().left - first.getBoundingClientRect().left;
		track?.scrollBy({ left: step * direction });
	}
</script>

<div class="min-w-0">
	{#if itemCount > 1}
		<div class="mb-1 flex justify-end gap-1 md:hidden">
			<Button type="button" variant="outline" size="icon" class="bg-background text-foreground size-11" disabled={!before} aria-label={m.dashboard_previousCards({ label })} onclick={() => move(-1)}>
				<ChevronLeft aria-hidden="true" />
			</Button>
			<Button type="button" variant="outline" size="icon" class="bg-background text-foreground size-11" disabled={!after} aria-label={m.dashboard_nextCards({ label })} onclick={() => move(1)}>
				<ChevronRight aria-hidden="true" />
			</Button>
		</div>
	{/if}
	<!-- svelte-ignore a11y_no_noninteractive_tabindex (Scrollable regions need keyboard focus when they overflow.) -->
	<div
		bind:this={track}
		role="region"
		aria-label={m.dashboard_scrollCards({ label })}
		tabindex={before || after ? 0 : undefined}
		onscroll={updateControls}
		class="focus-visible:ring-ring flex min-w-0 snap-x snap-proximity gap-3 overflow-x-auto overscroll-x-contain scroll-smooth px-1 py-1 focus-visible:ring-2 motion-reduce:scroll-auto [&>*]:min-w-0 [&>*]:shrink-0 [&>*]:snap-start md:grid md:overflow-visible {desktopColumns} {itemCount === 1 ? '[&>*]:basis-full' : '[&>*]:basis-[76%]'}"
	>
		{@render children()}
	</div>
</div>
