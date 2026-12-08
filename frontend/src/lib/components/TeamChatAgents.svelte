<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { api, type AgentModelAssignment, type ChatAgent, type ProviderKeyStatus } from '#lib/api.ts';
	import AssistantUnlock from '#lib/components/AssistantUnlock.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { NativeSelect } from '#lib/components/ui/native-select/index.ts';
	import { HttpError } from '#lib/errors.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { confirmAction } from '#lib/stores/confirm.svelte.ts';
	import { canWrite, tenantRole } from '#lib/stores/role.ts';
	import { shouldShowAssistantUnlock } from '#lib/assistant-unlock.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';

	let { tenantId }: { tenantId: string } = $props();
	let agents = $state<ChatAgent[]>([]);
	let query = $state('');
	let savedDays = $state(0);
	let days = $state<number | undefined>();
	let savingDays = $state(false);
	let aiOn = $state(true);
	let assistantModule = $state<{ id: string; unlock: boolean; access: { enabled: boolean } } | undefined>();
	let moduleFailed = $state(false);
	let showUnlock = $derived(shouldShowAssistantUnlock(assistantModule, aiOn));
	let savingAI = $state(false);
	let financeSharing = $state(false);
	let hasFinance = $state(false);
	let savingFinance = $state(false);
	let loading = $state(true);
	let loadFailed = $state(false);
	let pendingAgent = $state('');
	let message = $state('');
	let error = $state('');
	/** Configured, acknowledged AI providers that an admin can assign to an agent (#342). */
	let aiProviders = $state<ProviderKeyStatus[]>([]);
	let providersUnavailable = $state(false);
	let assignments = $state<Record<string, AgentModelAssignment>>({});
	/** Form state per agent: the provider chosen and the typed model name. */
	let modelDraft = $state<Record<string, { provider: string; model: string }>>({});
	let suggestions = $state<string[]>([]);
	let pendingModel = $state('');
	let canManage = $derived($tenantRole !== null && $canWrite('settings'));
	let search = $derived(query.trim().toLocaleLowerCase());
	let filteredAgents = $derived(
		agents.filter((agent) => `${agent.name} ${agent.description}`.toLocaleLowerCase().includes(search))
	);

	let active = true;
	let loadVersion = 0;

	onMount(() => {
		void loadAgents();
	});
	onDestroy(() => {
		active = false;
	});

	async function loadAgents() {
		const firm = tenantId;
		const version = ++loadVersion;
		const current = () => active && firm === tenantId && version === loadVersion;
		loading = true;
		loadFailed = false;
		error = '';
		try {
			const workspace = await api.getTenant(firm);
			if (!current()) return;
			agents = workspace.chat_agents ?? [];
			days = savedDays = workspace.chat_retention_days ?? 0;
			aiOn = workspace.ai_enabled !== false;
			financeSharing = workspace.finance_assistant_provider === true;
			try {
				const modules = await api.listModules(firm);
				if (!current()) return;
				assistantModule = modules.find((item) => item.id === 'assistant');
				hasFinance = modules.some((item) => item.id === 'finance' && item.access.read);
			} catch {
				// listModules failure: hide unlock form but don't show "not installed" empty state.
				if (!current()) return;
				moduleFailed = true;
				assistantModule = undefined;
			}
		} catch (err) {
			if (!current()) return;
			loadFailed = true;
			error = parseApiError(err);
		} finally {
			if (current()) loading = false;
		}
		if (current() && canManage) void loadModels();
	}

	/** Loads the provider list and current assignments for admins; other roles see only `assigned`. */
	async function loadModels() {
		try {
			const [providers, rows] = await Promise.all([api.listProviderKeys(tenantId), api.listAgentModels(tenantId)]);
			aiProviders = providers.filter(
				(provider) => (provider.id === 'ai' || provider.id.startsWith('ai.')) && provider.configured && !!provider.acknowledgement,
			);
			assignments = Object.fromEntries(rows.map((row) => [row.agent_id, row]));
			providersUnavailable = false;
		} catch (err) {
			aiProviders = [];
			assignments = {};
			providersUnavailable = err instanceof HttpError && err.status === 503;
			if (!providersUnavailable) error = parseApiError(err);
		}
	}

	function draftFor(agent: ChatAgent) {
		const current = assignments[agent.id];
		return modelDraft[agent.id] ?? { provider: current?.provider ?? aiProviders[0]?.id ?? '', model: current?.model ?? '' };
	}

	function setDraft(agent: ChatAgent, patch: Partial<{ provider: string; model: string }>) {
		modelDraft[agent.id] = { ...draftFor(agent), ...patch };
		if (patch.provider !== undefined) void loadSuggestions(patch.provider);
	}

	/** Model names come from the provider's own list; failures leave the free-text input usable. */
	async function loadSuggestions(provider: string) {
		suggestions = [];
		if (!provider) return;
		try {
			const result = await api.testProvider(tenantId, provider);
			suggestions = result.models;
		} catch {
			suggestions = [];
		}
	}

	async function saveModel(agent: ChatAgent) {
		const draft = draftFor(agent);
		const model = draft.model.trim();
		if (!canManage || pendingModel || !draft.provider || !model) return;
		pendingModel = agent.id;
		message = '';
		error = '';
		try {
			const row = await api.setAgentModel(tenantId, agent.id, draft.provider, model);
			assignments[agent.id] = row;
			delete modelDraft[agent.id];
			agents = agents.map((item) => (item.id === agent.id ? { ...item, assigned: true } : item));
			message = m.teamAgents_modelSaved({ name: agent.name });
			window.dispatchEvent(new CustomEvent('chat-agents-updated', { detail: tenantId }));
		} catch (err) {
			error = parseApiError(err);
		} finally {
			pendingModel = '';
		}
	}

	async function removeModel(agent: ChatAgent) {
		if (!canManage || pendingModel) return;
		pendingModel = agent.id;
		message = '';
		error = '';
		try {
			await api.removeAgentModel(tenantId, agent.id);
			delete assignments[agent.id];
			delete modelDraft[agent.id];
			agents = agents.map((item) => (item.id === agent.id ? { ...item, assigned: false } : item));
			message = m.teamAgents_modelRemoved({ name: agent.name });
			window.dispatchEvent(new CustomEvent('chat-agents-updated', { detail: tenantId }));
		} catch (err) {
			error = parseApiError(err);
		} finally {
			pendingModel = '';
		}
	}

	function providerLabel(id: string) {
		return aiProviders.find((provider) => provider.id === id)?.label ?? id;
	}

	async function saveRetention() {
		if (!canManage || savingDays || days === undefined || !Number.isInteger(days) || days < 1 || days > 3650 || days === savedDays) return;
		if (days < savedDays && !(await confirmAction({ title: m.assist_retentionLabel(), body: m.assist_retentionConfirm({ days }), confirmLabel: m.common_confirm(), destructive: true }))) return;
		savingDays = true;
		error = '';
		try {
			const updated = await api.setChatRetention(tenantId, days);
			days = savedDays = updated.chat_retention_days ?? days;
			message = m.assist_retentionSaved();
			window.dispatchEvent(new CustomEvent('chat-agents-updated', { detail: tenantId }));
		} catch (err) { error = parseApiError(err); }
		finally { savingDays = false; }
	}

	async function toggleAI() {
		if (!canManage || savingAI) return;
		const enabled = !aiOn;
		if (!enabled && !(await confirmAction({ title: m.teamAgents_aiTurnOff(), body: m.teamAgents_aiOffConfirm(), confirmLabel: m.teamAgents_aiTurnOff(), destructive: true }))) return;
		savingAI = true;
		message = '';
		error = '';
		try {
			const tenant = await api.setAIEnabled(tenantId, enabled);
			aiOn = tenant.ai_enabled !== false;
			message = aiOn ? m.teamAgents_aiOnSaved() : m.teamAgents_aiOffSaved();
			window.dispatchEvent(new CustomEvent('chat-agents-updated', { detail: tenantId }));
		} catch (err) {
			error = parseApiError(err);
		} finally {
			savingAI = false;
		}
	}

	async function toggleFinanceSharing() {
		if (!canManage || savingFinance) return;
		const firm = tenantId;
		const enabled = !financeSharing;
		if (enabled && !(await confirmAction({
			title: m.assist_financeSharingLabel(),
			body: m.assist_financeSharingHelp(),
			confirmLabel: m.assist_financeSharingEnable()
		}))) return;
		if (!active || firm !== tenantId || !canManage || savingFinance) return;
		savingFinance = true;
		message = '';
		error = '';
		try {
			await api.setFinanceAssistantProvider(firm, enabled);
			if (!active || firm !== tenantId) return;
			financeSharing = enabled;
			message = enabled ? m.assist_financeSharingOn() : m.assist_financeSharingOff();
			window.dispatchEvent(new CustomEvent('chat-agents-updated', { detail: firm }));
		} catch (err) {
			if (active && firm === tenantId) error = parseApiError(err);
		} finally {
			if (active && firm === tenantId) savingFinance = false;
		}
	}

	async function toggleAgent(agent: ChatAgent) {
		if (!canManage || pendingAgent) return;

		const enabled = !agent.enabled;
		pendingAgent = agent.id;
		message = '';
		error = '';
		try {
			const tenant = await api.setChatAgent(tenantId, agent.id, enabled);
			agents = tenant.chat_agents ?? agents.map((item) => item.id === agent.id ? { ...item, enabled } : item);
			message = enabled ? m.teamAgents_savedEnabled({ name: agent.name }) : m.teamAgents_savedDisabled({ name: agent.name });
			window.dispatchEvent(new CustomEvent('chat-agents-updated', { detail: tenantId }));
		} catch (err) {
			error = parseApiError(err);
		} finally {
			pendingAgent = '';
		}
	}
</script>

<section id="chat-agents" class="mb-6 scroll-mt-20" aria-labelledby="team-chat-agents-heading">
	{#if !loading && !loadFailed && !moduleFailed && assistantModule === undefined}
		<Card.Root>
			<Card.Header>
				<h2 id="team-chat-agents-heading" class="font-semibold">{m.teamAgents_title()}</h2>
			</Card.Header>
			<Card.Content>
				<EmptyState compact title={m.settings_aiModuleNotInstalled()} description={m.settings_aiModuleNotInstalledDesc()} />
			</Card.Content>
		</Card.Root>
	{:else}
	<Card.Root>
		<Card.Header>
			<h2 id="team-chat-agents-heading" class="font-semibold">{m.teamAgents_title()}</h2>
			<Card.Description>
				{canManage ? m.teamAgents_description() : m.teamAgents_readOnlyDescription()}
			</Card.Description>
		</Card.Header>
		<Card.Content class="grid gap-4">
			{#if error}
				<ErrorAlert message={error} onDismiss={() => (error = '')} />
			{/if}
			{#if !loading && !loadFailed}
				<div class="flex items-start justify-between gap-4 border-b pb-4">
					<div class="grid gap-1">
						<span id="ai-switch-label" class="text-sm font-semibold">{m.teamAgents_aiLabel()}</span>
						<p class="text-sm text-muted-foreground">{aiOn ? m.teamAgents_aiOnHelp() : m.teamAgents_aiOffHelp()}</p>
					</div>
					{#if canManage}
						<Button variant="outline" size="sm" onclick={toggleAI} disabled={savingAI}>
							{aiOn ? m.teamAgents_aiTurnOff() : m.teamAgents_aiTurnOn()}
						</Button>
					{:else}
						<Badge variant="secondary">{aiOn ? m.teamAgents_aiOn() : m.teamAgents_aiOff()}</Badge>
					{/if}
				</div>
			{/if}
			{#if !loading && !loadFailed && (financeSharing || (hasFinance && assistantModule?.access.enabled))}
				<div class="grid gap-2 border-b pb-4">
					<h3 class="text-sm font-semibold">{m.assist_financeSharingLabel()}</h3>
					<p class="text-sm text-muted-foreground">{m.assist_financeSharingHelp()}</p>
					<p class="text-sm">{financeSharing ? m.assist_financeSharingOn() : m.assist_financeSharingOff()}</p>
					{#if canManage}
						<Button variant="outline" size="sm" class="w-fit" onclick={toggleFinanceSharing} disabled={savingFinance}>
							{financeSharing ? m.assist_financeSharingDisable() : m.assist_financeSharingEnable()}
						</Button>
					{/if}
				</div>
			{/if}
			{#if showUnlock && canManage}
				<AssistantUnlock {tenantId} onUnlocked={loadAgents} />
			{/if}
			<!-- 0 means no history store (core without the module); the server only accepts 1–3650. -->
			{#if savedDays}
				<div class="grid gap-2 border-b pb-4">
					<label for="chat-retention-days" class="text-sm font-semibold">{m.assist_retentionLabel()}</label>
					<p class="text-sm text-muted-foreground">{m.assist_historyDays({ days: savedDays })}</p>
					{#if canManage}
						<div class="flex gap-2"><input id="chat-retention-days" class="w-24 rounded-md border px-2" type="number" min="1" max="3650" bind:value={days} disabled={savingDays} />
						<Button variant="outline" size="sm" onclick={saveRetention} disabled={savingDays || !days || !Number.isInteger(days) || days < 1 || days > 3650 || days === savedDays}>{m.common_save()}</Button></div>
					{/if}
				</div>
			{/if}
			{#if loading}
				<p class="text-sm text-muted-foreground" role="status">{m.common_loading()}</p>
			{:else if loadFailed}
				<Button type="button" variant="outline" class="w-fit" onclick={loadAgents}>
					{m.common_retry()}
				</Button>
			{:else if agents.length === 0}
				<p class="text-sm text-muted-foreground">{m.teamAgents_empty()}</p>
			{:else}
				<Input
					type="search"
					class="max-w-sm"
					aria-label={m.teamAgents_search()}
					placeholder={m.teamAgents_search()}
					bind:value={query}
				/>
				{#if filteredAgents.length === 0}
					<p class="text-sm text-muted-foreground" role="status">{m.teamAgents_noMatches()}</p>
				{:else}
					<ul class="divide-y rounded-md border">
						{#each filteredAgents as agent (agent.id)}
							<li class="flex flex-wrap items-center justify-between gap-3 p-3">
								<div class="min-w-40 flex-1">
									<h3 class="text-sm font-medium">{agent.name}</h3>
									<p class="text-sm text-muted-foreground">{agent.description}</p>
								</div>
								<div class="grid w-full gap-2">
									{#if canManage}
										{@const draft = draftFor(agent)}
										<div class="flex flex-wrap items-end gap-2">
											{#if assignments[agent.id]}
												<p class="text-sm text-muted-foreground">
													{m.teamAgents_modelCurrent({ provider: providerLabel(assignments[agent.id].provider), model: assignments[agent.id].model })}
												</p>
											{:else}
												<p class="text-sm text-muted-foreground">{m.teamAgents_modelNone()}</p>
											{/if}
										</div>
										{#if providersUnavailable}
											<p class="text-sm text-muted-foreground">
												{m.teamAgents_modelUnavailable()}
												<a class="underline" href={`/settings/api-access?tenant=${encodeURIComponent(tenantId)}`}>{m.teamAgents_modelOpenSettings()}</a>
											</p>
										{:else if aiProviders.length === 0}
											<p class="text-sm text-muted-foreground">{m.teamAgents_modelNoProviders()}</p>
										{:else}
											<div class="flex flex-wrap items-end gap-2">
												<NativeSelect
													aria-label={m.teamAgents_modelProvider()}
													value={draft.provider}
													disabled={pendingModel !== ''}
													onchange={(event) => setDraft(agent, { provider: event.currentTarget.value })}
												>
													{#each aiProviders as provider (provider.id)}
														<option value={provider.id}>{provider.label}</option>
													{/each}
												</NativeSelect>
												<Input
													class="max-w-xs"
													aria-label={m.teamAgents_modelName()}
													placeholder={m.teamAgents_modelName()}
													list={`models-${agent.id}`}
													value={draft.model}
													disabled={pendingModel !== ''}
													oninput={(event) => setDraft(agent, { model: event.currentTarget.value })}
												/>
												<datalist id={`models-${agent.id}`}>
													{#each suggestions as name (name)}
														<option value={name}></option>
													{/each}
												</datalist>
												<Button
													type="button"
													variant="outline"
													size="sm"
													disabled={pendingModel !== '' || !draft.model.trim() || !draft.provider}
													aria-busy={pendingModel === agent.id}
													onclick={() => saveModel(agent)}
												>
													{m.teamAgents_modelSave()}
												</Button>
												{#if assignments[agent.id]}
													<Button type="button" variant="outline" size="sm" disabled={pendingModel !== ''} onclick={() => removeModel(agent)}>
														{m.teamAgents_modelRemove()}
													</Button>
												{/if}
											</div>
										{/if}
									{:else}
										<p class="text-sm text-muted-foreground">
											{agent.assigned ? m.teamAgents_modelAssigned() : m.teamAgents_modelNone()}
										</p>
									{/if}
									<div class="flex items-center gap-3">
									{#if !agent.available}
										<Badge variant="outline">{m.teamAgents_unavailable()}</Badge>
									{/if}
									{#if agent.enabled}
										<Badge variant="success">{m.teamAgents_enabled()}</Badge>
									{:else}
										<Badge variant="secondary">{m.teamAgents_disabled()}</Badge>
									{/if}
									{#if canManage}
										<Button
											type="button"
											variant="outline"
											size="sm"
											aria-label={agent.enabled ? m.teamAgents_disableName({ name: agent.name }) : m.teamAgents_enableName({ name: agent.name })}
											aria-busy={pendingAgent === agent.id}
											disabled={pendingAgent !== ''}
											onclick={() => toggleAgent(agent)}
										>
											{agent.enabled ? m.teamAgents_disable() : m.teamAgents_enable()}
										</Button>
									{/if}
									</div>
								</div>
							</li>
						{/each}
					</ul>
				{/if}
			{/if}
			<div role="status" class={message ? 'text-sm text-muted-foreground' : 'sr-only'}>{message}</div>
		</Card.Content>
	</Card.Root>
	{/if}
</section>
