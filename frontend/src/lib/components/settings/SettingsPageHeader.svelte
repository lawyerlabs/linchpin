<!--
	Settings page header (settings UX contract). Composes PageHeader with only the eyebrow, title, description,
	actions and an optional status badge: no stats and no aside. The eyebrow states whose settings the page changes.
-->
<script lang="ts">
	import PageHeader from '#lib/components/PageHeader.svelte';
	import type { WorkflowHeroAction } from '#lib/components/WorkflowHero.svelte';
	import { tenantDisplayName } from '#lib/stores/role.ts';
	import * as m from '#lib/paraglide/messages.js';

	let {
		scope,
		title,
		description,
		actions = [],
		status,
		statusTone = 'neutral'
	}: {
		scope: 'workspace' | 'personal';
		title: string;
		description: string;
		actions?: WorkflowHeroAction[];
		status?: string;
		statusTone?: 'neutral' | 'success' | 'warning' | 'danger';
	} = $props();

	const eyebrow = $derived(
		scope === 'personal'
			? m.settings_scopePersonal()
			: $tenantDisplayName
				? m.settings_scopeWorkspace({ name: $tenantDisplayName })
				: m.settings_scopeWorkspaceUnnamed()
	);
</script>

<PageHeader {eyebrow} {title} {description} {actions} badgeLabel={status} badgeTone={statusTone} />
