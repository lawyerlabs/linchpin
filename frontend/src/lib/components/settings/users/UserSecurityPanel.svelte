<script lang="ts">
	/**
	 * Refresh sessions, API tokens and security events for one tenant member. Presentational: the
	 * page owns loading, selection and every mutation, and passes them in as props.
	 */
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { NativeSelect } from '#lib/components/ui/native-select/index.js';
	import type { APIToken, RefreshSession, SecurityAuditEvent, TenantUser } from '#lib/api.ts';
	import * as m from '#lib/paraglide/messages.js';
	import {
		formatDateTime,
		formatMetadata,
		formatRole,
		formatSecurityAction,
		formatStatus,
		isActiveSession,
		isActiveToken
	} from './format.ts';

	let {
		user,
		memberIndex = new Map(),
		sessions,
		tokens,
		events,
		includeInactiveSessions,
		securityEventLimit,
		securityEventLimitOptions,
		isLoading,
		canManageSelectedUser,
		actionId,
		onRefresh,
		onRevokeAllSessions,
		onToggleInactiveSessions,
		onChangeEventLimit,
		onRevokeSession,
		onRevokeAPIToken
	}: {
		user: TenantUser;
		memberIndex?: Map<string, TenantUser>;
		sessions: RefreshSession[];
		tokens: APIToken[];
		events: SecurityAuditEvent[];
		includeInactiveSessions: boolean;
		securityEventLimit: number;
		securityEventLimitOptions: number[];
		isLoading: boolean;
		canManageSelectedUser: boolean;
		actionId: string;
		onRefresh: () => void;
		onRevokeAllSessions: () => void;
		onToggleInactiveSessions: (checked: boolean) => void;
		onChangeEventLimit: (event: Event) => void;
		onRevokeSession: (session: RefreshSession) => void;
		onRevokeAPIToken: (token: APIToken) => void;
	} = $props();

	function userLabel(id: string | null | undefined): string {
		if (!id) return '-';
		const u = memberIndex.get(id);
		return u?.name ?? u?.email ?? id;
	}
</script>

<section class="admin-section mb-6 user-security-section border-t pt-6">
	<div
		class="section-heading flex items-center justify-between mb-3 security-heading items-start gap-4 max-[780px]:items-stretch max-[780px]:flex-col"
	>
		<div>
			<h2>{m.users_securityFor({ name: user.name ?? user.email ?? user.user_id })}</h2>
			<p class="section-note text-muted-foreground text-sm">
				{m.users_securityMeta({ role: formatRole(user.role), status: formatStatus(user) })}
			</p>
		</div>
		<div class="row-actions flex gap-2 flex-wrap">
			<Button variant="outline" size="sm" type="button" onclick={onRefresh} disabled={isLoading || !!actionId}>
				{m.users_refreshSecurity()}
			</Button>
			<Button
				variant="destructive"
				size="sm"
				type="button"
				onclick={onRevokeAllSessions}
				disabled={!canManageSelectedUser || isLoading || !!actionId}
			>
				{m.users_revokeSessions()}
			</Button>
		</div>
	</div>

	{#if isLoading}
		<div class="loading text-center p-8 text-muted-foreground compact-loading p-4">
			{m.common_loading()}
		</div>
	{:else}
		<div
			class="security-grid grid grid-cols-[repeat(2,_minmax(0,_1fr))] gap-4 mb-4 max-[780px]:grid-cols-1"
		>
			<div class="security-panel border rounded-md p-4 bg-card min-w-0">
				<div
					class="panel-heading flex items-center justify-between gap-4 mb-3 max-[780px]:items-stretch max-[780px]:flex-col"
				>
					<h3>{m.users_refreshSessions()}</h3>
					<Label
						class="flex items-center gap-2 checkbox-label inline-flex text-muted-foreground text-sm font-semibold"
						for="include-inactive-sessions"
					>
						<Checkbox
							id="include-inactive-sessions"
							checked={includeInactiveSessions}
							onCheckedChange={onToggleInactiveSessions}
						/>
						{m.users_includeInactive()}
					</Label>
				</div>

				{#if sessions.length === 0}
					<p class="empty-inline m-0 text-muted-foreground text-sm">
						{m.users_noRefreshSessions()}
					</p>
				{:else}
					<div class="table-container compact-table overflow-x-auto">
						<Table.Root class="security-table min-w-[720px]">
							<Table.Header>
								<Table.Row>
									<Table.Head>{m.users_colSession()}</Table.Head>
									<Table.Head>{m.common_status()}</Table.Head>
									<Table.Head>{m.users_colLastUsed()}</Table.Head>
									<Table.Head>{m.users_colExpires()}</Table.Head>
									<Table.Head>{m.common_actions()}</Table.Head>
								</Table.Row>
							</Table.Header>
							<Table.Body>
								{#each sessions as session (session.id)}
									<Table.Row>
										<Table.Cell data-label={m.users_colSession()} class="mono font-mono">{session.id}</Table.Cell>
										<Table.Cell data-label={m.common_status()}>
											<span
												data-suspended={!isActiveSession(session)}
												class="inline-flex items-center min-h-7 py-1 px-[0.6rem] bg-success/10 text-success font-bold whitespace-nowrap data-[suspended=true]:bg-muted data-[suspended=true]:text-muted-foreground"
											>
												{isActiveSession(session) ? m.common_active() : m.common_inactive()}
											</span>
										</Table.Cell>
										<Table.Cell data-label={m.users_colLastUsed()}>{formatDateTime(session.last_used_at)}</Table.Cell>
										<Table.Cell data-label={m.users_colExpires()}>{formatDateTime(session.expires_at)}</Table.Cell>
										<Table.Cell data-label={m.common_actions()}>
											<Button
												variant="destructive"
												size="sm"
												type="button"
												onclick={() => onRevokeSession(session)}
												disabled={!isActiveSession(session) ||
													!canManageSelectedUser ||
													!!actionId}
											>
												{m.users_revoke()}
											</Button>
										</Table.Cell>
									</Table.Row>
								{/each}
							</Table.Body>
						</Table.Root>
					</div>
				{/if}
			</div>

			<div class="security-panel border rounded-md p-4 bg-card min-w-0">
				<div
					class="panel-heading flex items-center justify-between gap-4 mb-3 max-[780px]:items-stretch max-[780px]:flex-col"
				>
					<h3>{m.users_apiTokens()}</h3>
				</div>

				{#if tokens.length === 0}
					<p class="empty-inline m-0 text-muted-foreground text-sm">{m.users_noApiTokens()}</p>
				{:else}
					<div class="table-container compact-table overflow-x-auto">
						<Table.Root class="security-table min-w-[720px]">
							<Table.Header>
								<Table.Row>
									<Table.Head>{m.common_name()}</Table.Head>
									<Table.Head>{m.users_colPrefix()}</Table.Head>
									<Table.Head>{m.common_status()}</Table.Head>
									<Table.Head>{m.users_colLastUsed()}</Table.Head>
									<Table.Head>{m.common_actions()}</Table.Head>
								</Table.Row>
							</Table.Header>
							<Table.Body>
								{#each tokens as token (token.id)}
									<Table.Row>
										<Table.Cell data-label={m.common_name()}>{token.name}</Table.Cell>
										<Table.Cell data-label={m.users_colPrefix()} class="mono font-mono">{token.token_prefix}</Table.Cell>
										<Table.Cell data-label={m.common_status()}>
											<span
												data-suspended={!isActiveToken(token)}
												class="inline-flex items-center min-h-7 py-1 px-[0.6rem] bg-success/10 text-success font-bold whitespace-nowrap data-[suspended=true]:bg-muted data-[suspended=true]:text-muted-foreground"
											>
												{isActiveToken(token) ? m.common_active() : m.common_inactive()}
											</span>
										</Table.Cell>
										<Table.Cell data-label={m.users_colLastUsed()}>{formatDateTime(token.last_used_at)}</Table.Cell>
										<Table.Cell data-label={m.common_actions()}>
											<Button
												variant="destructive"
												size="sm"
												type="button"
												onclick={() => onRevokeAPIToken(token)}
												disabled={!isActiveToken(token) ||
													!canManageSelectedUser ||
													!!actionId}
											>
												{m.users_revoke()}
											</Button>
										</Table.Cell>
									</Table.Row>
								{/each}
							</Table.Body>
						</Table.Root>
					</div>
				{/if}
			</div>
		</div>

		<div class="security-panel border rounded-md p-4 bg-card min-w-0 audit-panel">
			<div
				class="panel-heading flex items-center justify-between gap-4 mb-3 max-[780px]:items-stretch max-[780px]:flex-col"
			>
				<h3>{m.users_securityEvents()}</h3>
				<div
					class="limit-control inline-flex items-center gap-2 text-muted-foreground text-sm font-semibold"
				>
					<Label class="compact-label m-0" for="security-event-limit">{m.users_rows()}</Label>
					<NativeSelect
						id="security-event-limit"
						class="limit-select w-[88px]"
						value={securityEventLimit}
						onchange={onChangeEventLimit}
					>
						{#each securityEventLimitOptions as option (option)}
							<option value={option}>{option}</option>
						{/each}
					</NativeSelect>
				</div>
			</div>

			{#if events.length === 0}
				<p class="empty-inline m-0 text-muted-foreground text-sm">
					{m.users_noSecurityEvents()}
				</p>
			{:else}
				<div class="table-container compact-table overflow-x-auto">
					<Table.Root class="security-events-table min-w-[960px]">
						<Table.Header>
							<Table.Row>
								<Table.Head>{m.users_colTime()}</Table.Head>
								<Table.Head>{m.users_colAction()}</Table.Head>
								<Table.Head>{m.users_colActor()}</Table.Head>
								<Table.Head>{m.users_colTarget()}</Table.Head>
								<Table.Head>{m.users_colDetails()}</Table.Head>
							</Table.Row>
						</Table.Header>
						<Table.Body>
							{#each events as event (event.id)}
								<Table.Row>
									<Table.Cell data-label={m.users_colTime()}>{formatDateTime(event.created_at)}</Table.Cell>
									<Table.Cell data-label={m.users_colAction()}>{formatSecurityAction(event.action)}</Table.Cell>
									<Table.Cell data-label={m.users_colActor()}>{userLabel(event.actor_user_id)}</Table.Cell>
									<Table.Cell data-label={m.users_colTarget()}>{userLabel(event.target_user_id)}</Table.Cell>
									<Table.Cell data-label={m.users_colDetails()}>{formatMetadata(event.metadata)}</Table.Cell>
								</Table.Row>
							{/each}
						</Table.Body>
					</Table.Root>
				</div>
			{/if}
		</div>
	{/if}
</section>
