<script lang="ts">
	import { onMount } from 'svelte';
	import { api, type AgentMember, type AgentMemberRoster } from '#lib/api.ts';
	import AgentRunnerSettings from './AgentRunnerSettings.svelte';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import * as m from '#lib/paraglide/messages.js';
	import { confirmAction } from '#lib/stores/confirm.svelte.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';

	let { tenantId, owner }: { tenantId: string; owner: boolean } = $props();
	let roster = $state<AgentMemberRoster>();
	let newName = $state('');
	let editing = $state('');
	let runnerAgent = $state('');
	let editedName = $state('');
	let busy = $state(true);
	let error = $state('');

	onMount(() => { void refresh(); });

	async function refresh() {
		busy = true;
		error = '';
		try {
			roster = await api.listAgentMembers(tenantId);
		} catch (err) {
			roster = undefined;
			error = parseApiError(err);
		} finally {
			busy = false;
		}
	}

	async function change(write: () => Promise<unknown>, saved?: () => void) {
		if (busy || !roster) return;
		busy = true;
		error = '';
		try {
			await write();
			saved?.();
			await refresh();
		} catch (err) {
			error = parseApiError(err);
		} finally {
			busy = false;
		}
	}

	function create(event: SubmitEvent) {
		event.preventDefault();
		const name = newName.trim();
		if (name) void change(() => api.createAgentMember(tenantId, name), () => { newName = ''; });
	}

	function rename(event: SubmitEvent, agent: AgentMember) {
		event.preventDefault();
		const name = editedName.trim();
		if (name && name !== agent.name) {
			void change(() => api.renameAgentMember(tenantId, agent.id, name), () => { editing = ''; });
		}
	}

	async function revoke(agent: AgentMember) {
		if (!(await confirmAction({ title: m.agentMembers_confirmRevoke({ name: agent.name }), confirmLabel: m.agentMembers_revoke(), destructive: true }))) return;
		void change(() => api.revokeAgentMember(tenantId, agent.id));
	}

	async function togglePause() {
		if (!owner || !roster) return;
		const paused = !roster.paused;
		if (paused && !(await confirmAction({ title: m.agentMembers_pause(), body: m.agentMembers_confirmPause(), confirmLabel: m.agentMembers_pause(), destructive: true }))) return;
		void change(() => api.setAgentMembersPaused(tenantId, paused));
	}
</script>

<section class="mb-6 min-w-0" aria-labelledby="agent-members-heading">
	<Card.Root>
		<Card.Header>
			<h2 id="agent-members-heading" class="font-semibold">{m.agentMembers_title()}</h2>
			<Card.Description>{m.agentMembers_description()}</Card.Description>
		</Card.Header>
		<Card.Content class="grid min-w-0 gap-4" aria-busy={busy}>
			{#if error}
				<ErrorAlert message={error} onDismiss={() => { error = ''; }} />
			{/if}
			{#if roster}
				{#if roster.paused}
					<p role="status" class="text-sm">{m.agentMembers_paused()}</p>
				{/if}
				{#if owner}
					<Button class="w-fit max-w-full" type="button" variant="outline" disabled={busy} onclick={togglePause}>
						{roster.paused ? m.agentMembers_resume() : m.agentMembers_pause()}
					</Button>
				{/if}
				<form onsubmit={create} class="grid gap-2">
					<Label for="agent-member-name">{m.agentMembers_name()}</Label>
					<div class="flex flex-wrap gap-2">
						<Input id="agent-member-name" class="w-full sm:max-w-xs" bind:value={newName} required disabled={busy} />
						<Button type="submit" disabled={busy || !newName.trim()}>{m.agentMembers_add()}</Button>
					</div>
				</form>
				{#if !roster.agents.length}
					<p class="text-sm text-muted-foreground">{m.agentMembers_empty()}</p>
				{:else}
					<ul class="divide-y rounded-md border">
						{#each roster.agents as agent (agent.id)}
							<li class="grid min-w-0 gap-2 p-3">
								<div class="flex flex-wrap items-center gap-2">
									<h3 class="min-w-0 break-words text-sm font-medium">{agent.name}</h3>
									<Badge variant={agent.revoked || roster.paused ? 'secondary' : 'success'}>
										{agent.revoked ? m.agentMembers_revoked() : roster.paused ? m.recurring_paused() : m.common_active()}
									</Badge>
								</div>
								{#if editing === agent.id && !agent.revoked}
									<form class="grid gap-2" onsubmit={(event) => rename(event, agent)}>
										<Label for="edit-agent-{agent.id}">{m.agentMembers_name()}</Label>
										<Input id="edit-agent-{agent.id}" class="sm:max-w-xs" bind:value={editedName} required disabled={busy} />
										<div class="flex flex-wrap gap-2">
											<Button size="sm" type="submit" disabled={busy || !editedName.trim() || editedName.trim() === agent.name}>{m.common_save()}</Button>
											<Button size="sm" type="button" variant="ghost" disabled={busy} onclick={() => { editing = ''; }}>{m.common_cancel()}</Button>
										</div>
									</form>
								{:else if !agent.revoked}
									<div class="flex flex-wrap gap-2">
										<Button type="button" size="sm" variant="outline" disabled={busy} onclick={() => { editing = agent.id; editedName = agent.name; }}>{m.agentMembers_rename()}</Button>
										<Button type="button" size="sm" variant="outline" disabled={busy} onclick={() => revoke(agent)}>{m.agentMembers_revoke()}</Button>
									</div>
								{/if}
								<Button class="w-fit max-w-full" size="sm" variant="outline" aria-expanded={runnerAgent === agent.id} onclick={() => { runnerAgent = runnerAgent === agent.id ? '' : agent.id; }}>
									{m.agentRunner_settings()}
								</Button>
								{#if runnerAgent === agent.id}
									<AgentRunnerSettings {tenantId} {agent} paused={roster.paused} />
								{/if}
							</li>
						{/each}
					</ul>
				{/if}
			{:else if busy}
				<p class="text-sm text-muted-foreground" role="status">{m.common_loading()}</p>
			{:else}
				<Button class="w-fit" variant="outline" onclick={refresh}>{m.common_retry()}</Button>
			{/if}
		</Card.Content>
	</Card.Root>
</section>
