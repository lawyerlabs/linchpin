<script lang="ts">
	import WorkspaceFiles from '#lib/files/WorkspaceFiles.svelte';
	import MatterActivity from '#lib/workflows/MatterActivity.svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { withTenant } from '#lib/components/shell/nav.ts';
	import { recordMatterVisit } from '#lib/workflows/recentMatters.ts';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
	let matter = $derived(data.matter);
	let board = $derived(withTenant('/boards?matter=' + matter.id, data.tenantId));

	$effect(() => recordMatterVisit(data.tenantId, matter.id));
</script>

<svelte:head><title>{matter.name} · {data.labels.plural}</title></svelte:head>
<div class="container flex flex-col gap-4">
	<nav aria-label="Breadcrumb"><a href={withTenant('/matters', data.tenantId)}>{data.labels.plural}</a></nav>
	<header>
		<p class="text-muted-foreground">{matter.reference} · {matter.client_name}</p>
		<h1>{matter.name}{#if matter.tags?.includes('sample')} <Badge variant="secondary">{m.workspace_sample()}</Badge>{/if}</h1>
	</header>
	<dl class="grid gap-4 rounded-md border p-4 sm:grid-cols-3">
		<div>
			<dt>{m.workspace_stage()}</dt>
			<dd>{matter.stage ?? m.workspace_none()}</dd>
		</div>
		<div>
			<dt>{m.workspace_lawyer()}</dt>
			<dd>{matter.responsible_lawyer_name ?? m.workspace_unassigned()}</dd>
		</div>
		<div>
			<dt>{m.workspace_keyDate()}</dt>
			<dd>{matter.next_key_date ?? m.workspace_none()}</dd>
		</div>
	</dl>
	<nav aria-label={matter.name} class="flex flex-wrap gap-2">
		<Button href={board}>{m.workspace_tasks()}</Button>
		<Button variant="outline" href={board + '&pending_review=true'}>
			{m.workspace_reviews()} ({matter.outstanding_reviews})
		</Button>
	</nav>
	{#key data.tenantId + matter.id}
		<WorkspaceFiles tenantId={data.tenantId} scope={{type: 'matter', id: matter.id, name: matter.name}} />
		<MatterActivity tenantId={data.tenantId} matterId={matter.id} />
	{/key}
</div>
