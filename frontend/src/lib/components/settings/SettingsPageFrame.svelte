<!--
	Settings page frame (settings UX contract). Owns the vertical rhythm and the width role of a settings page.
	The desktop side nav and phone back link belong to the settings layout, not to this frame.
-->
<script lang="ts" module>
	export type SettingsPageWidth = 'compact' | 'content' | 'section' | 'wide' | 'shell';
</script>

<script lang="ts">
	import type { Snippet } from 'svelte';

	let { width = 'section', children }: { width?: SettingsPageWidth; children: Snippet } = $props();

	const widthClass: Record<SettingsPageWidth, string> = {
		compact: 'max-w-[32.5rem]',
		content: 'max-w-[40rem]',
		section: 'max-w-[50rem]',
		wide: 'max-w-[60rem]',
		shell: 'max-w-[67.5rem]'
	};
</script>

<div class="mx-auto w-full space-y-8 px-4 py-6 md:px-0 md:py-8 {widthClass[width]}">
	{@render children()}
</div>
