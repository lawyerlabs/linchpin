<script lang="ts">
	/**
	 * Assistant module chat surface. Mounted by ChatBubble only when the assistant
	 * module is installed, enabled and readable. Talks to /modules/assistant/*.
	 */
	import { onDestroy, tick } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { journalProposalHandoff } from '#lib/stores/journalProposal.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { Popover } from 'bits-ui';
	import ArrowUp from '@lucide/svelte/icons/arrow-up';
	import Briefcase from '@lucide/svelte/icons/briefcase';
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import Compass from '@lucide/svelte/icons/compass';
	import Eye from '@lucide/svelte/icons/eye';
	import Flag from '@lucide/svelte/icons/flag';
	import Plus from '@lucide/svelte/icons/plus';
	import Sparkles from '@lucide/svelte/icons/sparkles';
	import X from '@lucide/svelte/icons/x';
	import { Textarea } from '#lib/components/ui/textarea/index.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { confirmAction } from '#lib/stores/confirm.svelte.ts';
	import { pageLabel, pageSuggestions } from '#lib/utils/aiPageContext.ts';
	import { api, type AIChatAttachment, type AIChatRequest, type AssistantConversation, type ChatAgent, type JournalProposal } from '#lib/api.ts';
	import RecordPicker from '#lib/components/assist/RecordPicker.svelte';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { chatErrorMessage } from '#lib/utils/aiChat.ts';
	import { renderMarkdown } from '#lib/utils/markdown.ts';
	import { HttpError } from '#lib/errors.ts';

	interface Draft {
		id: string;
		text: string;
		page: string;
		sending: boolean;
		outcome?: 'sent' | 'cancelled';
		error?: string;
	}

	interface Turn {
		role: 'user' | 'assistant';
		content: string;
		savedText?: string;
		attachments?: AIChatAttachment[];
		feedback?: Draft;
		journalProposal?: JournalProposal;
		/** streaming: reply in flight; stopped: canceled by the user; failed: see error. */
		state?: 'streaming' | 'stopped' | 'failed';
		error?: string;
	}

	/** Matches ai.MaxHistoryMessages and ai.MaxAttachments on the server. */
	const MAX_HISTORY = 20;
	const MAX_ATTACHMENTS = 5;
	const ATTACHMENT_TYPES: Record<string, AIChatAttachment['type'][]> = { matter: ['matter', 'task'] };
	const feedbackPages = ['Dashboard', 'Matters', 'Tasks', 'Contacts', 'Settings'];
	const agentIcons: Record<string, typeof Sparkles> = { matter: Briefcase, guide: Compass, feedback: Flag };

	let {
		tenantID,
		agents,
		pageContext,
		currentPage,
		readOnly = false,
		financeSharing = false,
		checkingFinanceSharing = false,
		onfinancerefused,
		onclose,
		onroster
	}: {
		tenantID: string;
		agents: ChatAgent[];
		pageContext: string;
		currentPage: string | null;
		/** Module access is read-only: history is visible, sending is disabled. */
		readOnly?: boolean;
		financeSharing?: boolean;
		checkingFinanceSharing?: boolean;
		onfinancerefused: () => void;
		onclose: () => void;
		onroster: () => void;
	} = $props();

	let input = $state('');
	let attachments = $state<AIChatAttachment[]>([]);
	let loading = $state(false);
	let financeMode = $state(false);
	let reviewing = $state(false);
	let reviewVersion = 0;
	let inputEl: HTMLTextAreaElement | null = $state(null);
	let chatEl: HTMLElement | undefined = $state();
	let historyOpen = $state(false);
	let agentOpen = $state(false);
	let query = $state('');
	let followPage = $state(true);
	let historyError = $state('');
	let historyVersion = 0;
	let openingChat = 0;
	let controller: AbortController | null = null;

	/** Current conversation. remoteID is set once the module saves it. */
	let current = $state<{ id: number; agent: string; remoteID?: string; messages: Turn[] }>({ id: 0, agent: '', messages: [] });
	let nextChatID = 0;
	let remoteRows = $state<{ id: string; title: string; agent: string; updated_at: string }[]>([]);

	const enabledAgents = $derived(agents.filter((agent) => agent.enabled && agent.available));
	const agent = $derived(enabledAgents.find((item) => item.id === current.agent));
	const showFeedback = $derived(enabledAgents.some((item) => item.id === 'feedback'));
	const AgentIcon = $derived(agentIcons[agent?.id ?? ''] ?? Sparkles);
	const filteredAgents = $derived(enabledAgents.filter((item) =>
		`${item.name} ${item.description}`.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase())
	));
	const history = $derived(current.messages);
	const sharedPage = $derived(!financeMode && followPage && agent && agent.id !== 'feedback' ? currentPage : null);
	const attachTypes = $derived(agent && !financeMode ? (ATTACHMENT_TYPES[agent.id] ?? []) : []);
	const forPage = $derived(sharedPage ? pageSuggestions(pageContext) : []);
	const suggestions = $derived(financeMode ? [] : (forPage.length ? forPage : (agent?.starters ?? [])));
	const savedChats = $derived(remoteRows);

	$effect(() => {
		if (!agent && enabledAgents.length) newChat(enabledAgents[0].id);
	});

	onDestroy(() => {
		reviewVersion++;
		controller?.abort();
	});

	$effect(() => {
		if (!financeSharing && financeMode) newChat();
	});

	function toggleFinanceMode() {
		const start = !financeMode;
		newChat('matter');
		financeMode = start;
		void tick().then(() => inputEl?.focus());
	}

	async function reviewJournal(msg: Turn) {
		const proposal = msg.journalProposal;
		if (!proposal || reviewing || checkingFinanceSharing || !financeSharing || !$writableModules.has('finance')) return;
		const firm = tenantID;
		const version = ++reviewVersion;
		reviewing = true;
		let authorized = false;
		try {
			const [workspace, modules] = await Promise.all([api.getTenant(firm), api.listModules(firm)]);
			if (version !== reviewVersion || tenantID !== firm || msg.journalProposal !== proposal) return;
			if (workspace.finance_assistant_provider !== true || workspace.ai_enabled === false ||
				!workspace.chat_agents?.some((item) => item.id === 'matter' && item.enabled && item.available) ||
				!modules.some((item) => item.id === 'finance' && item.access.write) ||
				!modules.some((item) => item.id === 'assistant' && item.access.write)) {
				onfinancerefused();
				return;
			}
			if (!financeSharing || checkingFinanceSharing) return;
			authorized = true;
			await goto(`/finance/journal?tenant=${encodeURIComponent(firm)}`);
			if (version !== reviewVersion || tenantID !== firm || !financeSharing || checkingFinanceSharing || msg.journalProposal !== proposal ||
				page.url.pathname !== '/finance/journal' || page.url.searchParams.get('tenant') !== firm) return;
			journalProposalHandoff.set({ tenantID: firm, proposal });
			msg.journalProposal = undefined;
			onclose();
		} catch (err) {
			if (version === reviewVersion) {
				msg.journalProposal = undefined;
				journalProposalHandoff.set(null);
				if (authorized) msg.error = parseApiError(err);
				else onfinancerefused();
			}
		} finally {
			if (version === reviewVersion) reviewing = false;
		}
	}

	function selectChat(next: typeof current | undefined) {
		financeMode = false;
		reviewVersion++;
		reviewing = false;
		openingChat++;
		if (controller) {
			const reply = history.at(-1);
			if (reply?.state === 'streaming') reply.state = 'stopped';
			controller.abort();
			controller = null;
			loading = false;
		}
		current = next ?? { id: 0, agent: '', messages: [] };
		input = '';
		attachments = [];
		void tick().then(scrollToEnd);
	}

	function newChat(agentID = agent?.id) {
		if (!agentID) return selectChat(undefined);
		followPage = true;
		selectChat({ id: ++nextChatID, agent: agentID, messages: [] });
	}

	function pickAgent(agentID: string) {
		agentOpen = false;
		query = '';
		if (agentID !== current.agent) newChat(agentID);
	}

	async function refreshHistory() {
		const version = ++historyVersion;
		historyError = '';
		try {
			const rows = await api.listAssistantConversations(tenantID);
			if (version !== historyVersion) return;
			remoteRows = rows;
		} catch (err) {
			if (version === historyVersion) historyError = parseApiError(err);
		}
	}

	async function openChat(row: { id: string; agent: string }) {
		const version = ++openingChat;
		historyError = '';
		try {
			const messages = await api.getAssistantConversation(tenantID, row.id);
			if (version !== openingChat) return;
			historyOpen = false;
			selectChat({
				id: ++nextChatID,
				remoteID: row.id,
				agent: row.agent,
				messages: messages.map((saved) => ({
					role: saved.role,
					content: saved.content ?? '',
					// Module history carries type and id only; the label is not stored.
					attachments: saved.attachments?.map((a) => ({ type: a.type, id: a.id, label: '' }))
				}))
			});
		} catch (err) {
			if (version === openingChat) historyError = parseApiError(err);
		}
	}

	async function deleteChat(row: { id: string; title: string }) {
		if (!(await confirmAction({ title: m.assist_deleteChat({ title: row.title }), body: m.assist_deleteConfirm(), confirmLabel: m.common_delete(), destructive: true }))) return;
		historyError = '';
		try {
			await api.deleteAssistantConversation(tenantID, row.id);
			historyVersion++;
			openingChat++;
			if (current.remoteID === row.id) newChat();
			remoteRows = remoteRows.filter((item) => item.id !== row.id);
		} catch (err) {
			historyError = parseApiError(err);
		}
	}

	function startPrompt(prompt: string) {
		input = prompt;
		void tick().then(() => inputEl?.focus());
	}

	function draftFeedback() {
		newChat('feedback');
		void tick().then(() => inputEl?.focus());
	}

	function scrollToEnd() {
		if (chatEl) chatEl.scrollTop = chatEl.scrollHeight;
	}

	async function send(retry = false) {
		const command = !retry && !financeMode && COMMANDS.find((c) => c.name === input.trim());
		if (command) return runCommand(command);
		if (readOnly || (financeMode && (checkingFinanceSharing || !financeSharing))) return;
		const msg = retry ? history.at(-2)?.content : input.trim();
		const sentAttachments = retry ? (history.at(-2)?.attachments ?? []) : attachments;
		if (!msg || !agent || loading) return;
		const feedback = agent.id === 'feedback';
		const thread = current;

		// Module history is sent as the model's own prior turns, newest last.
		const historyToSend = (retry ? history.slice(0, -2) : history)
			.filter((t) => t.state !== 'failed' && t.content)
			.slice(-MAX_HISTORY)
			.map((t) => ({ role: t.role, content: t.content, ...(t.attachments?.length ? { attachments: t.attachments } : {}) }));

		if (retry) {
			history.pop();
		} else {
			input = '';
			attachments = [];
			history.push({ role: 'user', content: msg, ...(sentAttachments.length ? { attachments: sentAttachments } : {}) });
		}
		history.push({ role: 'assistant', content: '', state: 'streaming' });
		const reply = history[history.length - 1];
		const ctrl = new AbortController();
		controller = ctrl;
		loading = true;
		setTimeout(scrollToEnd, 0);

		const request: AIChatRequest = {
			agent: agent.id,
			message: msg,
			history: feedback || financeMode ? [] : historyToSend,
			page_context: feedback || financeMode || !followPage ? undefined : pageContext,
			save_conversation: !financeMode,
			...(financeMode ? { finance_context: true } : {}),
			...(thread.remoteID ? { conversation_id: thread.remoteID } : {}),
			...(sentAttachments.length && attachTypes.length
				? { attachments: sentAttachments.map(({ type, id, label }) => ({ type, id, label })) }
				: {})
		};

		try {
			const result = await api.streamAssistantChat(tenantID, request, {
				signal: ctrl.signal,
				onDelta: (text) => {
					if (controller !== ctrl || ctrl.signal.aborted) return;
					reply.content += text;
					scrollToEnd();
				}
			});

			if (controller !== ctrl || ctrl.signal.aborted) return;
			if (result.conversation_id) {
				historyVersion++;
				thread.remoteID = result.conversation_id;
			}
			if (result.history_save_failed) reply.error = m.assist_saveFailed();
			reply.content = result.text;
			reply.state = undefined;
			if (financeMode && result.journal_proposal) reply.journalProposal = result.journal_proposal;
			if (feedback && result.feedback_preview && result.feedback_id) {
				reply.savedText = result.text + '\n\n' + result.feedback_preview;
				reply.feedback = { id: result.feedback_id, text: result.feedback_preview, page: '', sending: false };
			}
		} catch (err) {
			if (controller !== ctrl) return;
			if (financeMode && err instanceof HttpError && [401, 403, 404].includes(err.status)) {
				onfinancerefused();
				return;
			}
			if (ctrl.signal.aborted) {
				reply.state = 'stopped';
			} else {
				reply.state = 'failed';
				reply.error = chatErrorMessage(err);
			}
		} finally {
			if (controller === ctrl) {
				controller = null;
				loading = false;
				void tick().then(scrollToEnd);
			}
		}
	}

	async function sendFeedback(draft: Draft) {
		if (!draft.text.trim() || draft.sending || draft.outcome || agent?.id !== 'feedback') return;
		draft.sending = true;
		draft.error = undefined;
		try {
			// The module answers Product Feedback with 503 until the inbox is wired; show it inline.
			await api.streamAssistantChat(tenantID, {
				agent: 'feedback', message: draft.text, history: [],
				send_feedback: true, feedback_id: draft.id, feedback_page: draft.page || undefined
			}, { onDelta: () => {} });
			draft.outcome = 'sent';
		} catch (err) {
			draft.error = err instanceof HttpError && err.status === 503
				? m.assist_feedbackUnavailable()
				: parseApiError(err);
		} finally {
			draft.sending = false;
		}
	}

	function stop() {
		controller?.abort();
		setTimeout(() => inputEl?.focus(), 0);
	}

	const COMMANDS = $derived([
		{ name: '/new', hint: m.assist_cmdNew, run: () => newChat() },
		...(showFeedback ? [{ name: '/feedback', hint: m.assist_cmdFeedback, run: draftFeedback }] : [])
	]);
	let commandIndex = $state(0);
	let commandsClosed = $state(false);
	const commandMatches = $derived(/^\/\S*$/.test(input) && !commandsClosed ? COMMANDS.filter((c) => c.name.startsWith(input)) : []);
	$effect(() => {
		void input;
		commandIndex = 0;
		commandsClosed = false;
	});

	function runCommand(command: { run: () => void }) {
		input = '';
		command.run();
	}

	function onKeydown(e: KeyboardEvent) {
		if (commandMatches.length && !e.isComposing) {
			const count = commandMatches.length;
			if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
				e.preventDefault();
				commandIndex = (commandIndex + (e.key === 'ArrowDown' ? 1 : count - 1)) % count;
				return;
			}
			if ((e.key === 'Enter' && !e.shiftKey) || e.key === 'Tab') {
				e.preventDefault();
				runCommand(commandMatches[commandIndex]);
				return;
			}
			if (e.key === 'Escape') {
				e.preventDefault();
				e.stopPropagation();
				commandsClosed = true;
				return;
			}
		}
		if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
			e.preventDefault();
			send();
		}
	}
</script>

<div class="chat-header">
	<h2 id="chat-heading" class="sr-only">{m.assist_title()}</h2>
	<div class="flex shrink-0 rounded-lg border">
		<Button variant="ghost" size="sm" class="rounded-r-none" onclick={() => newChat()} disabled={!agent}>
			<Plus aria-hidden="true" />{m.assist_new()}
		</Button>
		<Popover.Root bind:open={historyOpen} onOpenChange={(value) => { if (value) void refreshHistory(); else openingChat++; }}>
			<Popover.Trigger aria-label={m.assist_history()}
				class={buttonVariants({ variant: 'ghost', size: 'icon-sm', class: 'rounded-l-none border-l' })}>
				<ChevronDown aria-hidden="true" />
			</Popover.Trigger>
			<Popover.Content align="start" sideOffset={6} aria-label={m.assist_history()} class="chat-popover w-72">
				<p class="px-2 py-1 text-xs font-semibold">{m.assist_history()}</p>
				{#if historyError}<p class="px-2 text-xs text-destructive" role="alert">{historyError}</p>{/if}
				{#if savedChats.length === 0}
					<p class="px-2 py-2 text-sm text-muted-foreground">{m.assist_historyEmpty()}</p>
				{:else}
					<div class="max-h-56 overflow-y-auto">
						{#each savedChats as row (row.id)}
							<div class="flex items-center">
								<Button variant="ghost" class="h-auto min-w-0 flex-1 flex-col items-start gap-0 px-2 py-2"
									aria-current={row.id === current.remoteID ? 'true' : undefined} onclick={() => openChat(row)}>
									<span class="w-full truncate text-left">{row.title}</span>
									<span class="text-xs text-muted-foreground">{enabledAgents.find((item) => item.id === row.agent)?.name ?? row.agent}</span>
								</Button>
								<Button variant="ghost" size="icon-sm" disabled={row.id === current.remoteID && loading}
									aria-label={m.assist_deleteChat({ title: row.title })} onclick={() => deleteChat(row)}><X aria-hidden="true" /></Button>
							</div>
						{/each}
					</div>
				{/if}
			</Popover.Content>
		</Popover.Root>
	</div>
	<p class="min-w-0 flex-1 truncate text-right text-xs text-muted-foreground">{readOnly ? m.assist_readOnly() : ''}</p>
	<Button variant="ghost" size="icon" onclick={onclose} aria-label={m.chat_close()}>
		<X aria-hidden="true" />
	</Button>
</div>

<!-- role=log is a polite live region; aria-busy holds announcements until a reply is complete. -->
<div class="chat-messages" bind:this={chatEl} role="log" aria-label="Chat messages" aria-busy={loading}>
	{#if history.length === 0}
		{#if agent}
			<div class="chat-empty">
				<span class="chat-agent-icon"><AgentIcon size={29} aria-hidden="true" /></span>
				<h3 class="text-xl font-semibold tracking-tight">{agent.name}</h3>
				<p class="max-w-[29ch] text-sm text-muted-foreground">{agent.description}</p>
				<p class="text-xs text-muted-foreground">{m.assist_trust()}</p>
				{#if suggestions.length}
					<div class="mt-3 grid w-full max-w-72 gap-2" role="group" aria-label={forPage.length ? m.assist_suggested() : undefined}>
						{#if forPage.length}<p class="text-left text-xs font-medium text-muted-foreground">{m.assist_suggested()}</p>{/if}
						{#each suggestions as prompt (prompt)}
							<Button variant="outline" class="h-auto justify-start whitespace-normal px-3 py-2 text-left"
								onclick={() => startPrompt(prompt)}>{prompt}</Button>
						{/each}
					</div>
				{/if}
				<ul class="chat-caps">
					<li>{m.assist_capRead()}</li>
					<li>{m.assist_capDraft()}</li>
					<li>{m.assist_capConfirm()}</li>
				</ul>
			</div>
		{:else}
			<div class="chat-empty text-sm text-muted-foreground">
				<p>{m.assist_noAgents()}</p>
				<Button variant="outline" size="sm" onclick={onroster}>{m.chat_retry()}</Button>
			</div>
		{/if}
	{/if}
	{#each history as msg}
		<div class="chat-msg chat-msg--{msg.role}">
			{#if msg.content && msg.role === 'assistant' && msg.state !== 'streaming' && !financeMode}
				<!-- eslint-disable-next-line svelte/no-at-html-tags -- renderMarkdown sanitizes it (tests/utils/markdown.test.ts). -->
				<div class="chat-md">{@html renderMarkdown(msg.content, tenantID)}</div>
			{:else if msg.content}
				{#if msg.attachments?.length}
					<ul class="chat-attached" aria-label={m.assist_attached()}>
						<!-- Module history carries no label; show the type only. -->
						{#each msg.attachments as att (att.type + att.id)}<li>{att.label || att.type}</li>{/each}
					</ul>
				{/if}
				<p>{msg.content}</p>
			{:else if msg.state === 'streaming'}
				<p class="chat-typing" role="status" aria-live="polite"><span class="sr-only">{m.chat_assistantReplying()}</span>…</p>
			{/if}
			{#if msg.error && !msg.state}<p role="alert" class="chat-msg-error">{msg.error}</p>{/if}
			{#if msg.state === 'stopped'}
				<p class="chat-msg-note">{m.assist_stopped()}</p>
			{:else if msg.state === 'failed'}
				<p class="chat-msg-error">{msg.error}</p>
				{#if msg === history.at(-1)}
					<Button variant="outline" size="sm" onclick={() => send(true)} disabled={loading || readOnly}>{m.chat_retry()}</Button>
				{/if}
			{/if}
		</div>
		{#if msg.journalProposal}
			<section class="chat-proposal grid gap-2" aria-label={m.assist_journalProposal()}>
				<strong>{msg.journalProposal.description}</strong>
				<div class="flex flex-wrap gap-2">
					<Button size="sm" onclick={() => reviewJournal(msg)} disabled={reviewing || checkingFinanceSharing || !financeSharing || readOnly || !$writableModules.has('finance')}>
						{m.assist_journalReview()}
					</Button>
					<Button size="sm" variant="ghost" onclick={() => (msg.journalProposal = undefined)}>
						{m.common_cancel()}
					</Button>
				</div>
			</section>
		{/if}
		{#if msg.feedback}
			{@const draft = msg.feedback}
			<section class="chat-proposal grid gap-2" aria-label={m.assist_feedbackTitle()}>
				<strong>{m.assist_feedbackTitle()}</strong>
				{#if draft.outcome === 'sent'}
					<p role="status">{m.assist_feedbackSent()}</p>
				{:else if draft.outcome === 'cancelled'}
					<p role="status">{m.assist_feedbackCancelled()}</p>
				{:else}
					<p class="text-muted-foreground">{m.assist_feedbackRecipient()}</p>
					<Textarea rows={4} maxlength={8000} bind:value={draft.text}
						aria-label={m.assist_feedbackText()} readonly={draft.sending} />
					<label class="grid gap-1">
						{m.assist_feedbackPage()}
						<select class="rounded-md border bg-background p-1" bind:value={draft.page} disabled={draft.sending}>
							<option value="">{m.assist_feedbackNoPage()}</option>
							{#each feedbackPages as label (label)}<option value={label}>{label}</option>{/each}
						</select>
					</label>
					{#if draft.error}<p class="chat-proposal-error" role="alert">{draft.error}</p>{/if}
					<div class="flex flex-wrap gap-2">
						<Button size="sm" onclick={() => sendFeedback(draft)} disabled={draft.sending || !draft.text.trim() || readOnly}>
							{draft.sending ? m.assist_feedbackSending() : draft.error ? m.chat_retry() : m.assist_feedbackSend()}
						</Button>
						<Button variant="ghost" size="sm" onclick={() => (draft.outcome = 'cancelled')} disabled={draft.sending}>
							{m.common_cancel()}
						</Button>
					</div>
				{/if}
			</section>
		{/if}
	{/each}
</div>

<div class="chat-input-row">
	{#if agent?.id === 'matter' && financeSharing && !readOnly}
		<Button variant="outline" size="sm" class="mb-1 w-fit" onclick={toggleFinanceMode} disabled={checkingFinanceSharing} aria-pressed={financeMode}>
			{m.assist_financeMode()}
		</Button>
	{/if}
	{#if financeMode}
		<p class="mb-2 text-xs text-muted-foreground">{m.assist_financeModeHelp()}</p>
	{/if}
	{#if !financeMode && agent?.id !== 'feedback' && showFeedback && history.length > 0 && !readOnly}
		<Button variant="ghost" size="sm" class="mb-1 w-fit" onclick={draftFeedback}>
			<Flag aria-hidden="true" />{m.assist_draftFeedback()}
		</Button>
	{/if}
	{#if sharedPage}
		<p class="chat-page-chip">
			<Eye class="size-3.5" aria-hidden="true" />
			<span>{m.assist_pageChip({ page: sharedPage })}</span>
			<button type="button" aria-label={m.assist_pageStop()} title={m.assist_pageStop()} onclick={() => (followPage = false)}>
				<X class="size-3" aria-hidden="true" />
			</button>
		</p>
	{:else if !financeMode && !followPage && currentPage && agent && agent.id !== 'feedback'}
		<Button variant="ghost" size="sm" class="mb-1 h-7 w-fit px-2 text-xs" onclick={() => (followPage = true)}>
			<Eye aria-hidden="true" />{m.assist_pageShare()}
		</Button>
	{/if}
	{#if attachments.length}
		<ul class="chat-attach-chips" aria-label={m.assist_attached()}>
			{#each attachments as att (att.type + att.id)}
				<li>
					<span>{att.label}</span>
					<button type="button" aria-label={m.assist_attachRemove({ label: att.label })}
						onclick={() => (attachments = attachments.filter((item) => item !== att))}>
						<X class="size-3" aria-hidden="true" />
					</button>
				</li>
			{/each}
		</ul>
		{#if attachments.length >= MAX_ATTACHMENTS}<p class="mb-1 text-xs text-muted-foreground" role="status">{m.assist_attachLimit({ count: MAX_ATTACHMENTS })}</p>{/if}
	{/if}
	<div class="relative rounded-xl border bg-background p-1 focus-within:border-ring">
		{#if commandMatches.length}
			<ul id="chat-commands" role="listbox" aria-label={m.assist_commands()} class="chat-commands">
				{#each commandMatches as command, i (command.name)}
					<!-- svelte-ignore a11y_click_events_have_key_events -->
					<li id="chat-command-{i}" role="option" aria-selected={i === commandIndex}
						onmousedown={(e) => e.preventDefault()} onclick={() => runCommand(command)}>
						<span class="font-medium">{command.name}</span>
						<span class="text-muted-foreground">{command.hint()}</span>
					</li>
				{/each}
			</ul>
		{/if}
		<Textarea
			role={commandMatches.length ? 'combobox' : undefined}
			aria-expanded={commandMatches.length ? true : undefined}
			aria-controls={commandMatches.length ? 'chat-commands' : undefined}
			aria-activedescendant={commandMatches.length ? `chat-command-${commandIndex}` : undefined}
			class="min-w-0 max-h-32 min-h-10 resize-none border-0 bg-transparent shadow-none focus-visible:ring-0"
			bind:ref={inputEl} bind:value={input} aria-label={m.assist_message()}
			onkeydown={onKeydown}
			placeholder={readOnly ? m.assist_readOnly() : agent?.id === 'feedback' ? m.assist_feedbackPrompt() : sharedPage ? m.assist_placeholderPage({ page: sharedPage }) : m.assist_placeholder()}
			rows={1} maxlength={8000} disabled={loading || !agent || readOnly}
		/>
		<div class="flex min-w-0 items-center justify-between gap-2 px-1 pb-1">
			<div class="flex min-w-0 items-center gap-1">
				{#if attachTypes.length && !readOnly}
					<RecordPicker tenantId={tenantID} types={attachTypes} disabled={loading || attachments.length >= MAX_ATTACHMENTS}
						onpick={(record) => {
							if (!attachments.some((item) => item.type === record.type && item.id === record.id)) attachments = [...attachments, record];
							void tick().then(() => inputEl?.focus());
						}} />
				{/if}
				<Popover.Root bind:open={agentOpen} onOpenChange={(isOpen) => { if (!isOpen) query = ''; }}>
					<Popover.Trigger disabled={!agent} aria-label={m.assist_picker()}
						class={buttonVariants({ variant: 'ghost', size: 'sm', class: 'min-w-0 justify-start' })}>
						<AgentIcon aria-hidden="true" />
						<span class="truncate">{agent?.name ?? m.assist_picker()}</span>
						<ChevronDown aria-hidden="true" />
					</Popover.Trigger>
					<Popover.Content align="start" side="top" sideOffset={8} aria-label={m.assist_picker()} class="chat-popover w-72">
						<Input type="search" aria-label={m.assist_search()} placeholder={m.assist_search()} bind:value={query} />
						<div class="mt-1 max-h-56 overflow-y-auto">
							{#each filteredAgents as item (item.id)}
								<Button variant="ghost" class="h-auto w-full flex-col items-start gap-0 px-2 py-2" onclick={() => pickAgent(item.id)}>
									<span class="font-medium">{item.name}</span>
									<span class="text-xs text-muted-foreground">{item.description}</span>
								</Button>
							{:else}
								<p class="px-2 py-2 text-sm text-muted-foreground">{m.assist_noMatches()}</p>
							{/each}
						</div>
					</Popover.Content>
				</Popover.Root>
			</div>
			{#if loading}
				<Button variant="outline" size="sm" onclick={stop} aria-label={m.assist_stopReply()}>{m.assist_stop()}</Button>
			{:else}
				<Button size="icon-sm" onclick={() => send()} disabled={!input.trim() || !agent || readOnly} aria-label={m.assist_send()}>
					<ArrowUp aria-hidden="true" />
				</Button>
			{/if}
		</div>
	</div>
	<p class="chat-footer">{m.assist_footer()}</p>
</div>
