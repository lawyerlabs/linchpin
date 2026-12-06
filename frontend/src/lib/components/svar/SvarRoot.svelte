<script lang="ts">
	/**
	 * Wraps every SVAR widget (plan Phase 2).
	 *
	 * - Theme: Willow with `fonts={false}`, so nothing loads from cdn.svar.dev. Colours, sizes and
	 *   icons come from #lib/styles/svar-theme.css and svar-icons.css (imported by tailwind.css),
	 *   which apply inside `.svar-root`.
	 * - Locale: SVAR's built-in English, with the app's en-CA date format (YYYY-MM-DD, as
	 *   formatDate in #lib/utils/formatting). SVAR widgets are English only (plan decision).
	 * - `words`: widget-specific locale overrides, merged over the defaults.
	 */
	import { Locale, Willow } from '@svar-ui/svelte-core';
	import type { Snippet } from 'svelte';

	let {
		words = {},
		class: className = '',
		children
	}: { words?: Record<string, unknown>; class?: string; children?: Snippet } = $props();

	const formats = {
		dateFormat: '%Y-%m-%d',
		timeFormat: '%H:%i',
		monthYearFormat: '%F %Y',
		yearFormat: '%Y'
	};
</script>

<div class="svar-root {className}">
	<Willow fonts={false}>
		<Locale words={{ formats, ...words }}>
			{@render children?.()}
		</Locale>
	</Willow>
</div>
