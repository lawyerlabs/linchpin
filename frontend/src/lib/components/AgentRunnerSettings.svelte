<script lang="ts">
	import { onMount } from 'svelte';
	import { api, type AgentMember, type RunnerCredential, type AgentRun } from '#lib/api.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import * as m from '#lib/paraglide/messages.js';
	import { confirmAction } from '#lib/stores/confirm.svelte.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';

	let { tenantId, agent, paused }: { tenantId: string; agent: AgentMember; paused: boolean } = $props();
	let credentials = $state<RunnerCredential[]>([]);
	let runs = $state<AgentRun[]>([]);
	let secret = $state('');
	let issuedId = $state('');
	let copyStatus = $state('');
	let busy = $state(true);
	let loaded = $state(false);
	let error = $state('');

	onMount(() => { void refresh(); });

	async function refresh() {
		busy = true;
		error = '';
		try {
			[credentials, runs] = await Promise.all([
				api.listRunnerCredentials(tenantId, agent.id),
				api.listAgentRuns(tenantId, agent.id)
			]);
			loaded = true;
		} catch (err) {
			error = parseApiError(err);
		} finally {
			busy = false;
		}
	}

	async function issue() {
		if (busy || secret || paused || agent.revoked) return;
		busy = true;
		error = '';
		try {
			const issued = await api.issueRunnerCredential(tenantId, agent.id);
			secret = issued.token;
			issuedId = issued.id;
			copyStatus = '';
			credentials = [{ id: issued.id, expires_at: issued.expires_at, revoked: false }, ...credentials];
		} catch (err) {
			error = parseApiError(err);
		} finally {
			busy = false;
		}
	}

	async function revoke(id: string) {
		if (busy) return;
		if (!(await confirmAction({ title: m.agentRunner_confirmRevoke(), confirmLabel: m.agentMembers_revoke(), destructive: true }))) return;
		busy = true;
		error = '';
		try {
			await api.revokeRunnerCredential(tenantId, agent.id, id);
			if (issuedId === id) secret = '';
			credentials = credentials.map((row) => row.id === id ? { ...row, revoked: true } : row);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			busy = false;
		}
	}

	async function copy() {
		try {
			await navigator.clipboard.writeText(secret);
			copyStatus = m.apiAccess_copied();
		} catch {
			copyStatus = m.apiAccess_copyFailed();
		}
	}
</script>

<div class="grid min-w-0 gap-3 border-t py-3" aria-busy={busy}>
	{#if error}
		<ErrorAlert message={error} />
		<Button class="w-fit" size="sm" variant="outline" disabled={busy} onclick={refresh}>{m.common_retry()}</Button>
	{/if}
	{#if loaded}
		<h4 class="text-sm font-semibold">{m.agentRunner_credentials()}</h4>
		{#if secret && !agent.revoked}
			<Label for="runner-key-{agent.id}">{m.agentRunner_secret()}</Label>
			<Input id="runner-key-{agent.id}" readonly value={secret} autocomplete="off" spellcheck={false} onfocus={(e) => e.currentTarget.select()} />
			<div class="flex flex-wrap gap-2">
				<Button size="sm" variant="outline" onclick={copy}>{m.apiAccess_copy()}</Button>
				<Button size="sm" onclick={() => { secret = ''; }}>{m.apiAccess_done()}</Button>
			</div>
			<span role="status" class="text-sm">{copyStatus}</span>
		{:else if !agent.revoked}
			<Button class="w-fit" size="sm" variant="outline" disabled={busy || paused} onclick={issue}>{m.agentRunner_create()}</Button>
		{/if}
		{#each credentials as credential (credential.id)}
			<div class="flex flex-wrap items-center gap-2 text-sm">
				<code class="break-all">{credential.id}</code>
				<span>{m.agentRunner_expires({ date: new Date(credential.expires_at).toLocaleDateString() })}</span>
				{#if credential.revoked}
					<span>{m.agentMembers_revoked()}</span>
				{:else if Date.parse(credential.expires_at) <= Date.now()}
					<span>{m.agentRunner_expired()}</span>
				{:else if !agent.revoked}
					<Button size="sm" variant="outline" disabled={busy} onclick={() => revoke(credential.id)}>{m.agentMembers_revoke()}</Button>
				{/if}
			</div>
		{:else}
			<p class="text-sm text-muted-foreground">{m.agentRunner_empty()}</p>
		{/each}
		<h4 class="text-sm font-semibold">{m.agentRunner_recent()}</h4>
		{#each runs as run (run.id)}
			<div class="grid gap-1 text-sm">
				<span class="break-all">{m.agentRunner_task({ id: run.task_id })}</span>
				<span>{run.status} · {new Date(run.created_at).toLocaleString()}</span>
				{#if run.progress}<span class="break-words">{run.progress}</span>{/if}
			</div>
		{:else}
			<p class="text-sm text-muted-foreground">{m.agentRunner_noRuns()}</p>
		{/each}
	{:else if busy}
		<span role="status">{m.common_loading()}</span>
	{/if}
</div>
