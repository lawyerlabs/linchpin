<script lang="ts">
	import WorkspaceFiles from '#lib/files/WorkspaceFiles.svelte';
	import MatterActivity from '#lib/workflows/MatterActivity.svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { Button } from '#lib/components/ui/button/index.ts';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { Badge } from '#lib/components/ui/badge/index.ts';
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
	<PageHeader
		title={matter.name}
		backHref={withTenant('/matters', data.tenantId)}
		backLabel={data.labels.plural}
		eyebrow={[matter.reference, matter.client_name].filter(Boolean).join(' · ')}
		badgeLabel={matter.tags?.includes('sample') ? m.workspace_sample() : undefined}
	/>

	<dl class="grid gap-4 rounded-md border p-4 sm:grid-cols-3">
		<div>
			<dt>{m.workspace_stage()}</dt>
			<dd>
				{#if matter.stage}
					<Badge variant="secondary">{matter.stage}</Badge>
				{:else}
					<Badge variant="outline" class="text-muted-foreground">{m.workspace_none()}</Badge>
				{/if}
			</dd>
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
