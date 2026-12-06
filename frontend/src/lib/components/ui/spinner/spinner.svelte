<script lang="ts">
	import LoaderCircle from '@lucide/svelte/icons/loader-circle';
	import type { ComponentProps } from 'svelte';
	import { cn } from '#lib/utils/cn.js';
	import * as m from '#lib/paraglide/messages.js';

	let { class: className, ...restProps }: ComponentProps<typeof LoaderCircle> = $props();
</script>

<LoaderCircle
	data-slot="spinner"
	role="status"
	aria-label={m.common_loading()}
	class={cn('text-muted-foreground size-4 animate-spin motion-reduce:animate-none', className)}
	{...restProps}
/>
