<script lang="ts">
  import * as Card from "#lib/components/ui/card/index.js";
  import * as Table from "#lib/components/ui/table/index.js";
  import { Button } from "#lib/components/ui/button/index.js";
  import { Label } from "#lib/components/ui/label/index.js";
  import { NativeSelect } from "#lib/components/ui/native-select/index.js";
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, type TenantAuditEvent, type TenantUser } from '#lib/api.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import SkeletonRows from '#lib/components/SkeletonRows.svelte';
	import * as m from '#lib/paraglide/messages.js';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';

	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let events = $state<TenantAuditEvent[]>([]);
	let isLoading = $state(true);
	let error = $state('');
	let eventLimit = $state(50);
	// members: best-effort; silently empty when user lacks permission
	let members = $state<Map<string, TenantUser>>(new Map());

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
			const [evts] = await Promise.allSettled([
				api.listTenantAuditEvents(selectedTenantId, limit),
				api.listTenantUsers(selectedTenantId).then(
					(list) => { members = new Map(list.map(u => [u.user_id, u])); },
					() => { /* forbidden or network error — fall back to id display */ }
				)
			]);
			if (evts.status === 'fulfilled') {
				events = evts.value;
			} else {
				error = evts.reason instanceof Error ? evts.reason.message : m.errors_loadFailed();
			}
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

	function userLabel(userId: string | null | undefined): string {
		if (!userId) return '-';
		const u = members.get(userId);
		return u?.name ?? u?.email ?? userId.slice(0, 8) + '…';
	}

	function getTargetLabel(event: TenantAuditEvent): string {
		if (event.target_type === 'user') return userLabel(event.target_id);
		return `${formatMetadataKey(event.target_type)}: ${event.target_id}`;
	}
</script>

<svelte:head>
	<title>{m.settings_auditTitle()} - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="wide">
	<SettingsPageHeader scope="workspace" title={m.settings_auditTitle()} description={m.settings_auditDesc()} />

	<div
		class="toolbar flex items-center gap-3 flex-wrap justify-end max-[720px]:justify-start"
		aria-label={m.settings_auditControls()}
	>
		<Label class="limit-label text-muted-foreground text-sm font-semibold" for="event-limit"
			>{m.settings_auditRows()}</Label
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
			{m.settings_auditRefresh()}
		</Button>
	</div>

	{#if error}
		<ErrorAlert message={error} type="error" onDismiss={() => (error = '')} />
	{/if}

	{#if isLoading}
		<SkeletonRows rows={5} columns={6} />
	{:else if !tenantId}
		<Card.Root class="empty-state text-center p-8 text-muted-foreground p-4 md:p-6">
			<p>
				{m.settings_selectTenantDashboard()}
				<a href="/dashboard">{m.dashboard_title()}</a>.
			</p>
		</Card.Root>
	{:else if events.length === 0}
		<Card.Root class="empty-state text-center p-8 text-muted-foreground p-4 md:p-6">
			<p>{m.settings_auditNoEvents()}</p>
		</Card.Root>
	{:else}
		<Card.Root class="table-container p-4 md:p-6">
			<!-- Labelled scroll region, intentionally focusable so keyboard users can scroll the table horizontally. Not an interactive control. -->
			<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
			<div class="overflow-x-auto" tabindex="0" role="region" aria-label="Audit events">
			<Table.Root class="audit-table min-w-[960px]">
				<Table.Header>
					<Table.Row>
						<Table.Head>{m.settings_auditColTime()}</Table.Head>
						<Table.Head>{m.settings_auditColAction()}</Table.Head>
						<Table.Head>{m.settings_auditColActor()}</Table.Head>
						<Table.Head>{m.settings_auditColTarget()}</Table.Head>
						<Table.Head>{m.settings_auditColEmail()}</Table.Head>
						<Table.Head>{m.settings_auditColDetails()}</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each events as event (event.id)}
						<Table.Row>
							<Table.Cell data-label={m.settings_auditColTime()}>{formatDateTime(event.created_at)}</Table.Cell>
							<Table.Cell data-label={m.settings_auditColAction()}>
								<span
									class="action-badge inline-flex items-center min-h-7 py-1 px-[0.6rem] bg-primary/10 text-primary font-bold whitespace-nowrap"
									>{formatAction(event.action)}</span
								>
							</Table.Cell>
							<Table.Cell data-label={m.settings_auditColActor()}>{userLabel(event.actor_user_id)}</Table.Cell>
							<Table.Cell data-label={m.settings_auditColTarget()}>{getTargetLabel(event)}</Table.Cell>
							<Table.Cell data-label={m.settings_auditColEmail()}>{event.target_email || '-'}</Table.Cell>
							<Table.Cell data-label={m.settings_auditColDetails()} class="details max-w-[360px] text-muted-foreground"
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
