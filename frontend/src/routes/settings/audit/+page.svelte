<script lang="ts">
  import * as Card from "#lib/components/ui/card/index.js";
  import * as Table from "#lib/components/ui/table/index.js";
  import { Button } from "#lib/components/ui/button/index.js";
  import { Label } from "#lib/components/ui/label/index.js";
  import { NativeSelect } from "#lib/components/ui/native-select/index.js";
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, type TenantAuditEvent } from '#lib/api.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import * as m from '#lib/paraglide/messages.js';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';

	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let events = $state<TenantAuditEvent[]>([]);
	let isLoading = $state(true);
	let error = $state('');
	let eventLimit = $state(50);

	const limitOptions = [25, 50, 100, 200];

	onMount(() => {
		refreshEvents();
	});

	function setNoTenantState() {
		events = [];
		error = m.settings_noTenantSelected();
		isLoading = false;
	}

	function refreshEvents() {
		if (!tenantId) {
			setNoTenantState();
			return;
		}

		void loadAuditEvents(tenantId, eventLimit);
	}

	async function loadAuditEvents(selectedTenantId: string, limit: number) {
		isLoading = true;
		error = '';

		try {
			events = await api.listTenantAuditEvents(selectedTenantId, limit);
		} catch (err) {
			error = err instanceof Error ? err.message : m.errors_loadFailed();
		} finally {
			isLoading = false;
		}
	}

	function changeEventLimit(event: Event) {
		const nextLimit = Number((event.currentTarget as HTMLSelectElement).value);
		if (!limitOptions.includes(nextLimit)) {
			return;
		}

		eventLimit = nextLimit;
		if (!tenantId) {
			setNoTenantState();
			return;
		}

		void loadAuditEvents(tenantId, nextLimit);
	}

	function formatAction(action: TenantAuditEvent['action']): string {
		switch (action) {
			case 'user_role_updated':
				return 'Role updated';
			case 'user_removed':
				return 'User removed';
			case 'invitation_created':
				return 'Invitation created';
			case 'invitation_revoked':
				return 'Invitation revoked';
			case 'tenant_updated':
				return 'Tenant updated';
			case 'user_session_revoked':
				return 'Session revoked';
			case 'user_sessions_revoked':
				return 'Sessions revoked';
			case 'user_api_token_revoked':
				return 'API token revoked';
			case 'user_status_updated':
				return 'User status updated';
			case 'provider_keys_updated':
				return 'Provider keys saved';
			case 'provider_keys_removed':
				return 'Provider keys removed';
			case 'provider_acknowledged':
				return 'Provider data sharing acknowledged';
			case 'provider_acknowledgement_withdrawn':
				return 'Provider data sharing withdrawn';
		}
	}

	function formatDateTime(value: string): string {
		const parsed = new Date(value);
		if (Number.isNaN(parsed.getTime())) {
			return value;
		}

		return new Intl.DateTimeFormat(undefined, {
			year: 'numeric',
			month: 'short',
			day: 'numeric',
			hour: '2-digit',
			minute: '2-digit'
		}).format(parsed);
	}

	function formatMetadataKey(key: string): string {
		return key
			.split('_')
			.map((part) => part.charAt(0).toUpperCase() + part.slice(1))
			.join(' ');
	}

	function formatMetadata(metadata: TenantAuditEvent['metadata']): string {
		const entries = Object.entries(metadata || {}).filter(([, value]) => value);
		if (entries.length === 0) {
			return '-';
		}

		return entries
			.sort(([left], [right]) => left.localeCompare(right))
			.map(([key, value]) => `${formatMetadataKey(key)}: ${value}`)
			.join(', ');
	}

	function getTargetLabel(event: TenantAuditEvent): string {
		return `${formatMetadataKey(event.target_type)}: ${event.target_id}`;
	}
</script>

<svelte:head>
	<title>Audit events - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="wide">
	<SettingsPageHeader scope="workspace" title="Audit events" description={m.settings_auditDesc()} />

	<div
		class="toolbar flex items-center gap-3 flex-wrap justify-end max-[720px]:justify-start"
		aria-label="Audit event controls"
	>
		<Label class="limit-label text-muted-foreground text-sm font-semibold" for="event-limit"
			>Rows</Label
		>
		<NativeSelect
			id="event-limit"
			class="limit-select w-[96px] w-full"
			value={eventLimit}
			onchange={changeEventLimit}
		>
			{#each limitOptions as option (option)}
				<option value={option}>{option}</option>
			{/each}
		</NativeSelect>
		<Button
			variant="outline"
			type="button"
			onclick={refreshEvents}
			disabled={isLoading || !tenantId}
		>
			Refresh
		</Button>
	</div>

	{#if error}
		<ErrorAlert message={error} type="error" onDismiss={() => (error = '')} />
	{/if}

	{#if isLoading}
		<div class="loading text-center p-8 text-muted-foreground">{m.common_loading()}</div>
	{:else if !tenantId}
		<Card.Root class="empty-state text-center p-8 text-muted-foreground p-4 md:p-6">
			<p>
				{m.settings_selectTenantDashboard()}
				<a href="/dashboard">{m.dashboard_title()}</a>.
			</p>
		</Card.Root>
	{:else if events.length === 0}
		<Card.Root class="empty-state text-center p-8 text-muted-foreground p-4 md:p-6">
			<p>No audit events found.</p>
		</Card.Root>
	{:else}
		<Card.Root class="table-container p-4 md:p-6">
			<!-- Labelled scroll region, intentionally focusable so keyboard users can scroll the table horizontally. Not an interactive control. -->
			<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
			<div class="overflow-x-auto" tabindex="0" role="region" aria-label="Audit events">
			<Table.Root class="audit-table min-w-[960px]">
				<Table.Header>
					<Table.Row>
						<Table.Head>Time</Table.Head>
						<Table.Head>Action</Table.Head>
						<Table.Head>Actor</Table.Head>
						<Table.Head>Target</Table.Head>
						<Table.Head>Email</Table.Head>
						<Table.Head>Details</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each events as event (event.id)}
						<Table.Row>
							<Table.Cell data-label="Time">{formatDateTime(event.created_at)}</Table.Cell>
							<Table.Cell data-label="Action">
								<span
									class="action-badge inline-flex items-center min-h-7 py-1 px-[0.6rem] bg-primary/10 text-primary font-bold whitespace-nowrap"
									>{formatAction(event.action)}</span
								>
							</Table.Cell>
							<Table.Cell data-label="Actor" class="mono font-mono"
								>{event.actor_user_id || '-'}</Table.Cell
							>
							<Table.Cell data-label="Target" class="mono font-mono"
								>{getTargetLabel(event)}</Table.Cell
							>
							<Table.Cell data-label="Email">{event.target_email || '-'}</Table.Cell>
							<Table.Cell data-label="Details" class="details max-w-[360px] text-muted-foreground"
								>{formatMetadata(event.metadata)}</Table.Cell
							>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
			</div>
		</Card.Root>
	{/if}
</SettingsPageFrame>
