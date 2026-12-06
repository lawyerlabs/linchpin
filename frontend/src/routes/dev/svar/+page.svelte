<script lang="ts">
	import type { Component } from 'svelte';
	import SvarRoot from '#lib/components/svar/SvarRoot.svelte';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';

	type Demo = { name: string; pkg: string; phase: string; load: () => Promise<{ default: Component }> };

	// Each demo is a separate dynamic import, so `vite build` reports each widget's chunk size.
	const demos: Demo[] = [
		{ name: 'Grid', pkg: 'svelte-grid', phase: '5', load: () => import('./demos/Grid.svelte') },
		{ name: 'Filter', pkg: 'svelte-filter', phase: '5', load: () => import('./demos/Filter.svelte') },
		{ name: 'Export popup', pkg: 'svelte-export-popup', phase: '5', load: () => import('./demos/ExportPopup.svelte') },
		{ name: 'Excel import', pkg: 'svelte-excel-import', phase: '5', load: () => import('./demos/ExcelImport.svelte') },
		{ name: 'Uploader', pkg: 'svelte-uploader', phase: '5', load: () => import('./demos/Uploader.svelte') },
		{ name: 'File manager', pkg: 'svelte-filemanager', phase: '5', load: () => import('./demos/Filemanager.svelte') },
		{ name: 'Kanban', pkg: 'svelte-kanban', phase: '6', load: () => import('./demos/Kanban.svelte') },
		{ name: 'Editor', pkg: 'svelte-editor', phase: '6', load: () => import('./demos/Editor.svelte') },
		{ name: 'Comments', pkg: 'svelte-comments', phase: '6', load: () => import('./demos/Comments.svelte') },
		{ name: 'Task list', pkg: 'svelte-tasklist', phase: '6', load: () => import('./demos/Tasklist.svelte') },
		{ name: 'Calendar', pkg: 'svelte-calendar', phase: '6', load: () => import('./demos/Calendar.svelte') },
		{ name: 'Gantt', pkg: 'svelte-gantt', phase: '6', load: () => import('./demos/Gantt.svelte') }
	];
</script>

<svelte:head><title>SVAR sample (dev)</title></svelte:head>

<div class="ui-root mx-auto flex max-w-6xl flex-col gap-8 p-6">
	<header class="flex flex-col gap-1">
		<h1 class="text-2xl font-semibold">SVAR widget sample</h1>
		<p class="text-muted-foreground text-sm">
			Dev-only page (/dev/svar). SVAR widgets inside SvarRoot, themed from the LegalX tokens, next to
			shadcn controls. Nothing on this page is saved.
		</p>
	</header>

	<section class="flex flex-col gap-2" aria-labelledby="ref-heading">
		<h2 id="ref-heading" class="text-lg font-semibold">shadcn reference</h2>
		<div class="flex flex-wrap items-center gap-2">
			<Button>Primary</Button>
			<Button variant="secondary">Secondary</Button>
			<Button variant="outline">Outline</Button>
			<Input class="w-64" placeholder="Input" />
			<Badge variant="success">Paid</Badge>
			<Badge variant="destructive">Overdue</Badge>
		</div>
	</section>

	{#each demos as demo (demo.pkg)}
		<section class="flex flex-col gap-2" aria-labelledby="{demo.pkg}-heading" data-testid="svar-{demo.pkg}">
			<h2 id="{demo.pkg}-heading" class="flex items-center gap-2 text-lg font-semibold">
				{demo.name}
				<Badge variant="outline">@svar-ui/{demo.pkg}</Badge>
				<Badge variant="secondary">Phase {demo.phase}</Badge>
			</h2>
			{#await demo.load()}
				<p class="text-muted-foreground text-sm">Loading…</p>
			{:then mod}
				<SvarRoot><mod.default /></SvarRoot>
			{:catch err}
				<p class="text-destructive text-sm">Failed to load: {err.message}</p>
			{/await}
		</section>
	{/each}
</div>
