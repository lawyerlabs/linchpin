<script lang="ts">
  import * as Card from "#lib/components/ui/card/index.js";
  import * as Field from "#lib/components/ui/field/index.js";
  import * as Table from "#lib/components/ui/table/index.js";
  import { Button } from "#lib/components/ui/button/index.js";
  import { Input } from "#lib/components/ui/input/index.js";
  import { Label } from "#lib/components/ui/label/index.js";
  import { NativeSelect } from "#lib/components/ui/native-select/index.js";
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import {
		api,
		type APIToken,
		type EditableTenantRole,
		type RefreshSession,
		type SecurityAuditEvent,
		type TenantUser,
		type UserInvitation
	} from '#lib/api.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import SkeletonRows from '#lib/components/SkeletonRows.svelte';
	import TeamAgentMembers from '#lib/components/TeamAgentMembers.svelte';
	import { tenantRole } from '#lib/stores/role.ts';
	import TeamChatAgents from '#lib/components/TeamChatAgents.svelte';
	import UserSecurityPanel from '#lib/components/settings/users/UserSecurityPanel.svelte';
	import { formatDateTime, formatRole, formatStatus } from '#lib/components/settings/users/format.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { confirmAction } from '#lib/stores/confirm.svelte.ts';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';
	import { parseApiError } from '#lib/utils/tenant.ts';

	function userLabel(u: TenantUser | null | undefined): string | undefined {
		return u?.name ?? u?.email ?? u?.user_id;
	}

	/** Resolve a user_id to a display name; truncates unknown ids to 8 chars + '…'. */
	function resolveId(id: string | null | undefined): string {
		if (!id) return '-';
		const u = users.find((u) => u.user_id === id);
		return u?.name ?? u?.email ?? id.slice(0, 8) + '…';
	}

	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let canManageAgents = $derived($tenantRole === 'owner' || $tenantRole === 'admin');
	let agentTab = $derived(canManageAgents && (page.url.searchParams.get('tab') === 'agents' || page.url.hash === '#chat-agents'));
	let users = $state<TenantUser[]>([]);
	let invitations = $state<UserInvitation[]>([]);
	let selectedRoles = $state<Record<string, EditableTenantRole>>({});
	let selectedUserId = $state('');
	let userSessions = $state<RefreshSession[]>([]);
	let userTokens = $state<APIToken[]>([]);
	let userSecurityEvents = $state<SecurityAuditEvent[]>([]);
	let includeInactiveSessions = $state(false);
	let securityEventLimit = $state(25);
	let isLoadingUserSecurity = $state(false);
	let isLoading = $state(true);
	let error = $state('');
	let success = $state('');
	let actionId = $state('');
	let inviteEmail = $state('');
	let inviteRole = $state<EditableTenantRole>('viewer');
	let inviteLink = $state<{ email: string; url: string } | null>(null);
	let selectedUser = $derived(users.find((user) => user.user_id === selectedUserId));
	let canManageSelectedUser = $derived(selectedUser ? canEditUser(selectedUser) : false);

	const editableRoles: EditableTenantRole[] = ['admin', 'accountant', 'viewer'];
	const securityEventLimitOptions = [10, 25, 50, 100];

	$effect(() => {
		const workspace = tenantId;
		if (!agentTab) untrack(() => void loadWorkspace(true, workspace));
	});

	function setNoTenantState() {
		users = [];
		invitations = [];
		selectedRoles = {};
		selectedUserId = '';
		clearUserSecurityState();
		error = m.settings_noTenantSelected();
		isLoading = false;
	}

	async function loadWorkspace(showLoading = true, workspace = tenantId) {
		if (!workspace) {
			setNoTenantState();
			return;
		}

		if (showLoading) {
			isLoading = true;
		}
		error = '';

		try {
			const [loadedUsers, loadedInvitations] = await Promise.all([
				api.listTenantUsers(workspace),
				api.listInvitations(workspace)
			]);
			if (tenantId !== workspace) return;
			users = loadedUsers.filter((user) => user.role !== 'agent');
			invitations = loadedInvitations;
			selectedRoles = Object.fromEntries(
				users
					.filter((user) => user.role !== 'owner')
					.map((user) => [user.user_id, user.role as EditableTenantRole])
			);
			if (selectedUserId && !users.some((user) => user.user_id === selectedUserId)) {
				selectedUserId = '';
				clearUserSecurityState();
			}
		} catch (err) {
			if (tenantId === workspace) {
				users = [];
				invitations = [];
				selectedUserId = '';
				clearUserSecurityState();
				error = parseApiError(err);
			}
		} finally {
			if (tenantId === workspace) isLoading = false;
		}
	}

	function clearUserSecurityState() {
		userSessions = [];
		userTokens = [];
		userSecurityEvents = [];
		isLoadingUserSecurity = false;
	}

	function isEditableRole(value: string): value is EditableTenantRole {
		return editableRoles.includes(value as EditableTenantRole);
	}

	function changeSelectedRole(userId: string, event: Event) {
		const nextRole = (event.currentTarget as HTMLSelectElement).value;
		if (!isEditableRole(nextRole)) {
			return;
		}

		selectedRoles = { ...selectedRoles, [userId]: nextRole };
	}

	function canEditUser(user: TenantUser): boolean {
		return user.role !== 'owner';
	}

	function canChangeUserStatus(user: TenantUser): boolean {
		return canEditUser(user);
	}

	function isRoleDirty(user: TenantUser): boolean {
		return canEditUser(user) && selectedRoles[user.user_id] !== undefined && selectedRoles[user.user_id] !== user.role;
	}

	async function updateUserRole(user: TenantUser) {
		if (!tenantId || !isRoleDirty(user)) {
			return;
		}

		const nextRole = selectedRoles[user.user_id];
		if (!nextRole) {
			return;
		}

		actionId = `role:${user.user_id}`;
		error = '';
		success = '';

		try {
			await api.updateTenantUserRole(tenantId, user.user_id, nextRole);
			success = m.users_successRoleUpdated({ name: user.name ?? user.email ?? user.user_id, role: formatRole(nextRole) });
			await loadWorkspace(false);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionId = '';
		}
	}

	async function updateUserStatus(user: TenantUser, isActive: boolean) {
		if (!tenantId || !canChangeUserStatus(user)) {
			return;
		}

		if (!(await confirmAction({ title: isActive ? m.users_restore() : m.users_suspend(), body: isActive ? m.users_confirmRestore({ user: user.name ?? user.user_id }) : m.users_confirmSuspend({ user: user.name ?? user.user_id }), confirmLabel: isActive ? m.users_restore() : m.users_suspend(), destructive: !isActive }))) {
			return;
		}

		actionId = `status:${user.user_id}`;
		error = '';
		success = '';

		try {
			await api.updateTenantUserStatus(tenantId, user.user_id, isActive);
			users = users.map((item) => (item.user_id === user.user_id ? { ...item, is_active: isActive } : item));
			success = isActive ? m.users_successRestored({ user: user.name ?? user.email ?? user.user_id }) : m.users_successSuspended({ user: user.name ?? user.email ?? user.user_id });
			if (selectedUserId === user.user_id) {
				await loadUserSecurity(user.user_id, false);
			}
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionId = '';
		}
	}

	async function removeUser(user: TenantUser) {
		if (!tenantId || !canEditUser(user)) {
			return;
		}

		if (!(await confirmAction({ title: m.users_removeUser(), body: m.users_confirmRemove({ user: user.name ?? user.user_id }), confirmLabel: m.users_removeUser(), destructive: true }))) {
			return;
		}

		actionId = `remove:${user.user_id}`;
		error = '';
		success = '';

		try {
			await api.removeTenantUser(tenantId, user.user_id);
			users = users.filter((item) => item.user_id !== user.user_id);
			if (selectedUserId === user.user_id) {
				selectedUserId = '';
				clearUserSecurityState();
			}
			success = m.users_successRemoved({ name: user.name ?? user.email ?? user.user_id });
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionId = '';
		}
	}

	async function inspectUserSecurity(user: TenantUser) {
		if (!tenantId) {
			return;
		}

		selectedUserId = user.user_id;
		await loadUserSecurity(user.user_id);
	}

	async function loadUserSecurity(userId = selectedUserId, showLoading = true) {
		if (!tenantId || !userId) {
			clearUserSecurityState();
			return;
		}

		if (showLoading) {
			isLoadingUserSecurity = true;
		}
		error = '';

		try {
			const [sessions, tokens, events] = await Promise.all([
				api.listTenantUserAuthSessions(tenantId, userId, includeInactiveSessions),
				api.listTenantUserAPITokens(tenantId, userId),
				api.listTenantUserSecurityAuditEvents(tenantId, userId, securityEventLimit)
			]);
			userSessions = sessions;
			userTokens = tokens;
			userSecurityEvents = events;
		} catch (err) {
			error = parseApiError(err);
		} finally {
			isLoadingUserSecurity = false;
		}
	}

	async function toggleInactiveSessions(checked: boolean) {
		includeInactiveSessions = checked;
		await loadUserSecurity();
	}

	async function changeSecurityEventLimit(event: Event) {
		const nextLimit = Number((event.currentTarget as HTMLSelectElement).value);
		if (!securityEventLimitOptions.includes(nextLimit)) {
			return;
		}
		securityEventLimit = nextLimit;
		await loadUserSecurity();
	}

	async function revokeSession(session: RefreshSession) {
		if (!tenantId || !selectedUserId || !canManageSelectedUser) {
			return;
		}

		if (!(await confirmAction({ title: m.users_revoke(), body: m.users_confirmRevokeSession({ id: session.id }), confirmLabel: m.users_revoke(), destructive: true }))) {
			return;
		}

		actionId = `session:${session.id}`;
		error = '';
		success = '';

		try {
			await api.revokeTenantUserAuthSession(tenantId, selectedUserId, session.id);
			success = m.users_successSessionRevoked({ name: selectedUser?.name ?? selectedUser?.email ?? selectedUserId });
			await loadUserSecurity(selectedUserId, false);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionId = '';
		}
	}

	async function revokeAllSessions() {
		if (!tenantId || !selectedUserId || !canManageSelectedUser) {
			return;
		}

		if (!(await confirmAction({ title: m.users_revokeSessions(), body: m.users_confirmRevokeAllSessions({ user: selectedUser?.name ?? selectedUserId }), confirmLabel: m.users_revokeSessions(), destructive: true }))) {
			return;
		}

		actionId = `sessions:${selectedUserId}`;
		error = '';
		success = '';

		try {
			await api.revokeTenantUserAuthSessions(tenantId, selectedUserId);
			success = m.users_successSessionsRevoked({ name: selectedUser?.name ?? selectedUser?.email ?? selectedUserId });
			await loadUserSecurity(selectedUserId, false);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionId = '';
		}
	}

	async function revokeAPIToken(token: APIToken) {
		if (!tenantId || !selectedUserId || !canManageSelectedUser) {
			return;
		}

		if (!(await confirmAction({ title: m.users_revoke(), body: m.users_confirmRevokeApiToken({ name: token.name }), confirmLabel: m.users_revoke(), destructive: true }))) {
			return;
		}

		actionId = `token:${token.id}`;
		error = '';
		success = '';

		try {
			await api.revokeTenantUserAPIToken(tenantId, selectedUserId, token.id);
			success = m.users_successTokenRevoked({ name: token.name });
			await loadUserSecurity(selectedUserId, false);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionId = '';
		}
	}

	async function submitInvitation(event: Event) {
		event.preventDefault();
		if (!tenantId) {
			setNoTenantState();
			return;
		}

		actionId = 'invite';
		error = '';
		success = '';
		inviteLink = null;

		try {
			const invitation = await api.createInvitation(tenantId, {
				email: inviteEmail.trim(),
				role: inviteRole
			});
			invitations = [invitation, ...invitations];
			inviteEmail = '';
			inviteRole = 'viewer';
			if (invitation.email_sent) {
				success = m.users_inviteCreatedEmail({ email: invitation.email });
			} else if (invitation.invite_url) {
				inviteLink = { email: invitation.email, url: invitation.invite_url };
			}
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionId = '';
		}
	}

	async function revokeInvitation(invitation: UserInvitation) {
		if (!tenantId) {
			return;
		}

		if (!(await confirmAction({ title: m.users_revoke(), body: m.users_confirmRevokeInvitation({ email: invitation.email }), confirmLabel: m.users_revoke(), destructive: true }))) {
			return;
		}

		actionId = `revoke:${invitation.id}`;
		error = '';
		success = '';

		try {
			await api.revokeInvitation(tenantId, invitation.id);
			invitations = invitations.filter((item) => item.id !== invitation.id);
			success = m.users_successInvitationRevoked({ email: invitation.email });
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionId = '';
		}
	}

</script>

<svelte:head>
	<title>{m.teamAgents_team()} - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="wide">
	<SettingsPageHeader
		scope="workspace"
		title={m.teamAgents_team()}
		description={m.settings_usersDesc()}
		actions={agentTab ? [] : [{ label: m.common_refresh(), variant: 'secondary', onclick: () => loadWorkspace(), disabled: isLoading || !!actionId }]}
	/>

	{#if tenantId && canManageAgents}
		<nav aria-label={m.teamAgents_team()} class="mb-6 flex flex-wrap gap-2 border-b pb-2">
			<Button variant={agentTab ? 'ghost' : 'secondary'} href={`/settings/users?tenant=${encodeURIComponent(tenantId)}`} aria-current={agentTab ? undefined : 'page'}>{m.agentMembers_people()}</Button>
			<Button variant={agentTab ? 'secondary' : 'ghost'} href={`/settings/users?tenant=${encodeURIComponent(tenantId)}&tab=agents`} aria-current={agentTab ? 'page' : undefined}>{m.agentMembers_agents()}</Button>
		</nav>
	{/if}
	{#if !agentTab && success}
		<ErrorAlert message={success} type="success" onDismiss={() => (success = '')} />
	{/if}

	{#if !agentTab && error}
		<ErrorAlert message={error} type="error" onDismiss={() => (error = '')} />
	{/if}

	{#if tenantId && $tenantRole && !canManageAgents}
		{#key tenantId}
			<TeamChatAgents {tenantId} />
		{/key}
	{/if}

	{#if agentTab && tenantId}
		{#key tenantId}
			{#key tenantId}
				<TeamAgentMembers {tenantId} owner={$tenantRole === 'owner'} />
			{/key}
			<TeamChatAgents {tenantId} />
		{/key}
	{:else if isLoading}
		<SkeletonRows rows={5} columns={6} />
	{:else if !tenantId}
		<Card.Root class="empty-state text-center p-8 text-muted-foreground p-4 md:p-6">
			<p>
				{m.settings_selectTenantDashboard()}
				<a href="/dashboard">{m.dashboard_title()}</a>.
			</p>
		</Card.Root>
	{:else}
		<section class="admin-section mb-6">
			<div class="section-heading flex items-center justify-between mb-3">
				<h2>{m.users_members()}</h2>
			</div>

			{#if users.length === 0}
				<Card.Root class="empty-state text-center p-8 text-muted-foreground p-4 md:p-6">
					<p>{m.users_noMembers()}</p>
				</Card.Root>
			{:else}
				<Card.Root class="table-container p-4 md:p-6">
					<!-- Labelled scroll region, intentionally focusable so keyboard users can scroll the table horizontally. Not an interactive control. -->
					<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
					<div class="overflow-x-auto" tabindex="0" role="region" aria-label="Workspace members">
					<Table.Root class="members-table min-w-[1040px]">
						<Table.Header>
							<Table.Row>
								<Table.Head>{m.users_colUser()}</Table.Head>
								<Table.Head>{m.users_role()}</Table.Head>
								<Table.Head>{m.common_status()}</Table.Head>
								<Table.Head>{m.users_colDefault()}</Table.Head>
								<Table.Head>{m.users_colJoined()}</Table.Head>
								<Table.Head>{m.common_actions()}</Table.Head>
							</Table.Row>
						</Table.Header>
						<Table.Body>
							{#each users as user (user.user_id)}
								<Table.Row>
									<Table.Cell data-label={m.users_colUser()}>{user.name ?? user.email ?? user.user_id}</Table.Cell>
									<Table.Cell data-label={m.users_colRole()}>
										{#if canEditUser(user)}
											<NativeSelect
												class="role-select w-[150px]"
												aria-label={m.users_roleFor({ user: user.name ?? user.email ?? user.user_id })}
												name={`role-${user.user_id}`}
												value={selectedRoles[user.user_id] || user.role}
												onchange={(event) => changeSelectedRole(user.user_id, event)}
											>
												{#each editableRoles as role (role)}
													<option value={role}>{formatRole(role)}</option>
												{/each}
											</NativeSelect>
										{:else}
											<span
												class="role-badge inline-flex items-center min-h-7 py-1 px-[0.6rem] bg-primary/10 text-primary font-bold whitespace-nowrap"
												>{formatRole(user.role)}</span
											>
										{/if}
									</Table.Cell>
									<Table.Cell data-label={m.common_status()}>
										<span
											data-suspended={!user.is_active}
											class="inline-flex items-center min-h-7 py-1 px-[0.6rem] bg-success/10 text-success font-bold whitespace-nowrap data-[suspended=true]:bg-muted data-[suspended=true]:text-muted-foreground"
										>
											{formatStatus(user)}
										</span>
									</Table.Cell>
									<Table.Cell data-label={m.users_colDefault()}>{user.is_default ? m.common_yes() : m.common_no()}</Table.Cell>
									<Table.Cell data-label={m.users_colJoined()}>{formatDateTime(user.created_at)}</Table.Cell>
									<Table.Cell data-label={m.common_actions()}>
										<div class="row-actions flex gap-2 flex-wrap">
											<Button
												variant="outline"
												size="sm"
												type="button"
												onclick={() => inspectUserSecurity(user)}
												disabled={!!actionId || isLoadingUserSecurity}
											>
												{m.users_inspect()}
											</Button>
											<Button
												variant="outline"
												size="sm"
												type="button"
												onclick={() => updateUserRole(user)}
												disabled={!isRoleDirty(user) || !!actionId}
											>
												{m.users_update()}
											</Button>
											<Button
												variant="destructive"
												size="sm"
												type="button"
												onclick={() => removeUser(user)}
												disabled={!canEditUser(user) || !!actionId}
											>
												{m.common_remove()}
											</Button>
											{#if user.is_active}
												<Button
													variant="destructive"
													size="sm"
													type="button"
													onclick={() => updateUserStatus(user, false)}
													disabled={!canChangeUserStatus(user) || !!actionId}
												>
													{m.users_suspend()}
												</Button>
											{:else}
												<Button
													variant="outline"
													size="sm"
													type="button"
													onclick={() => updateUserStatus(user, true)}
													disabled={!canChangeUserStatus(user) || !!actionId}
												>
													{m.users_restore()}
												</Button>
											{/if}
										</div>
									</Table.Cell>
								</Table.Row>
							{/each}
						</Table.Body>
					</Table.Root>
					</div>
				</Card.Root>
			{/if}
		</section>

		{#if selectedUser}
			<UserSecurityPanel
				user={selectedUser}
				memberIndex={new Map(users.map(u => [u.user_id, u]))}
				sessions={userSessions}
				tokens={userTokens}
				events={userSecurityEvents}
				{includeInactiveSessions}
				{securityEventLimit}
				{securityEventLimitOptions}
				isLoading={isLoadingUserSecurity}
				{canManageSelectedUser}
				{actionId}
				onRefresh={() => loadUserSecurity()}
				onRevokeAllSessions={revokeAllSessions}
				onToggleInactiveSessions={toggleInactiveSessions}
				onChangeEventLimit={changeSecurityEventLimit}
				onRevokeSession={revokeSession}
				onRevokeAPIToken={revokeAPIToken}
			/>
		{/if}

		<section class="admin-section mb-6">
			<div class="section-heading flex items-center justify-between mb-3">
				<h2>{m.users_inviteUserHeading()}</h2>
			</div>

			<form
				class="card invite-form grid grid-cols-[minmax(220px,_1fr)_minmax(180px,_220px)_auto] gap-4 max-[780px]:grid-cols-1"
				onsubmit={submitInvitation}
			>
				<Field.Field class="mb-3">
					<Label for="invite-email">{m.common_email()}</Label>
					<Input
						id="invite-email"
						type="email"
						bind:value={inviteEmail}
						autocomplete="email"
						required
					/>
				</Field.Field>
				<Field.Field class="mb-3">
					<Label for="invite-role">{m.users_role()}</Label>
					<NativeSelect id="invite-role" class="w-full" bind:value={inviteRole}>
						{#each editableRoles as role (role)}
							<option value={role}>{formatRole(role)}</option>
						{/each}
					</NativeSelect>
				</Field.Field>
				<Button
					class="invite-button justify-center min-w-[110px] max-[780px]:w-full"
					type="submit"
					disabled={actionId === 'invite'}
				>
					{m.users_inviteButton()}
				</Button>
			</form>
			{#if inviteLink}
				<div class="card mt-3 grid gap-2">
					<p>
						{m.users_inviteLinkDesc({ email: inviteLink.email })}
					</p>
					<div class="flex items-center gap-2">
						<Input class="mono font-mono" readonly value={inviteLink.url} aria-label={m.settings_invitationLinkLabel()} />
						<Button
							type="button"
							variant="outline"
							onclick={() =>
								navigator.clipboard
									.writeText(inviteLink?.url ?? '')
									.then(() => (success = m.users_inviteLinkCopied()))
									.catch(() => (error = m.users_inviteLinkCopyFailed()))}
						>
							{m.users_inviteLinkCopy()}
						</Button>
					</div>
				</div>
			{/if}
		</section>

		<section class="admin-section mb-6">
			<div class="section-heading flex items-center justify-between mb-3">
				<h2>{m.users_pendingInvitations()}</h2>
			</div>

			{#if invitations.length === 0}
				<Card.Root class="empty-state text-center p-8 text-muted-foreground p-4 md:p-6">
					<p>{m.users_noPendingInvitations()}</p>
				</Card.Root>
			{:else}
				<Card.Root class="table-container p-4 md:p-6">
					<!-- Labelled scroll region, intentionally focusable so keyboard users can scroll the table horizontally. Not an interactive control. -->
					<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
					<div class="overflow-x-auto" tabindex="0" role="region" aria-label="Pending invitations">
					<Table.Root class="invitations-table min-w-[960px]">
						<Table.Header>
							<Table.Row>
								<Table.Head>{m.common_email()}</Table.Head>
								<Table.Head>{m.users_role()}</Table.Head>
								<Table.Head>{m.users_colInvitedBy()}</Table.Head>
								<Table.Head>{m.users_colExpires()}</Table.Head>
								<Table.Head>{m.users_colCreated()}</Table.Head>
								<Table.Head>{m.common_actions()}</Table.Head>
							</Table.Row>
						</Table.Header>
						<Table.Body>
							{#each invitations as invitation (invitation.id)}
								<Table.Row>
									<Table.Cell data-label={m.common_email()}>{invitation.email}</Table.Cell>
									<Table.Cell data-label={m.users_colRole()}>
										<span
											class="role-badge inline-flex items-center min-h-7 py-1 px-[0.6rem] bg-primary/10 text-primary font-bold whitespace-nowrap"
											>{formatRole(invitation.role)}</span
										>
									</Table.Cell>
									<Table.Cell data-label={m.users_colInvitedBy()}>{resolveId(invitation.invited_by)}</Table.Cell>
									<Table.Cell data-label={m.users_colExpires()}>{formatDateTime(invitation.expires_at)}</Table.Cell>
									<Table.Cell data-label={m.users_colCreated()}>{formatDateTime(invitation.created_at)}</Table.Cell>
									<Table.Cell data-label={m.common_actions()}>
										<Button
											variant="destructive"
											size="sm"
											type="button"
											onclick={() => revokeInvitation(invitation)}
											disabled={!!actionId}
										>
											{m.users_revoke()}
										</Button>
									</Table.Cell>
								</Table.Row>
							{/each}
						</Table.Body>
					</Table.Root>
					</div>
				</Card.Root>
			{/if}
		</section>
	{/if}
</SettingsPageFrame>
