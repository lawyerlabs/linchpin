<script lang="ts">
	import { onDestroy, onMount, tick } from 'svelte';
	import { IsMobile } from '#lib/hooks/is-mobile.svelte.ts';
	import { m } from '#lib/paraglide/messages.js';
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
	import * as Sheet from '#lib/components/ui/sheet/index.ts';
	import { tenantDisplayName, tenantMatterLabels } from '#lib/stores/role.ts';
	import { pageLabel, pageSuggestions } from '#lib/utils/aiPageContext.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type AIChatAttachment, type AIChatRequest, type ChatAgent } from '#lib/api.ts';
	import RecordPicker from '#lib/components/assist/RecordPicker.svelte';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { chatErrorMessage, chatNavigationTarget } from '#lib/utils/aiChat.ts';
	import { renderMarkdown } from '#lib/utils/markdown.ts';
	import ChatStrip from '#lib/components/shell/ChatStrip.svelte';

	interface FeedbackDraft {
		id: string;
		text: string;
		page: string;
		reply: boolean;
		replyAddress?: string;
		request?: AIChatRequest;
		sending: boolean;
		outcome?: 'sent' | 'cancelled';
		error?: string;
	}

	interface HistoryMessage {
		role: 'user' | 'assistant';
		content: string;
		savedText?: string;
		attachments?: AIChatAttachment[];
		feedback?: FeedbackDraft;
		/** streaming: reply in flight; stopped: canceled by the user; failed: see error. */
		state?: 'streaming' | 'stopped' | 'failed';
		error?: string;
	}

	interface Chat {
		id: number;
		remoteID?: string;
		title?: string;
		updated?: string;
		agent: string;
		messages: HistoryMessage[];
	}

	const agentIcons: Record<string, typeof Sparkles> = {
		matter: Briefcase, guide: Compass, feedback: Flag
	};
	const feedbackPages = ['Dashboard', 'Matters', 'Tasks', 'Contacts', 'Settings'];

	const amountFormat = new Intl.NumberFormat(undefined, { minimumFractionDigits: 2 });
	const formatAmount = (v: string) => amountFormat.format(v as Intl.StringNumericLiteral);

	let { open = $bindable(false) }: { open?: boolean } = $props();
	let input = $state('');
	let attachments = $state<AIChatAttachment[]>([]);
	// Matches ai.MaxAttachments and ai.AttachmentTypes on the server.
	const MAX_ATTACHMENTS = 5;
	const ATTACHMENT_TYPES: Record<string, AIChatAttachment['type'][]> = { matter: ['matter', 'task'] };
	let loading = $state(false);
	let chats = $state<Chat[]>([]);
	let current = $state<Chat>();
	const history = $derived(current?.messages ?? []);
	let nextChatID = 0;
	let roster = $state<ChatAgent[]>([]);
	let rosterState = $state<'loading' | 'ready' | 'error'>('loading');
	const enabledAgents = $derived(roster.filter((agent) => agent.enabled && agent.available));
	const agent = $derived(enabledAgents.find((item) => item.id === current?.agent));
	const showFeedback = $derived(enabledAgents.some((item) => item.id === 'feedback'));
	const AgentIcon = $derived(agentIcons[agent?.id ?? ''] ?? Sparkles);
	let retention = $state(0);
	let historyError = $state('');
	let historyVersion = 0;
	let openingChat = 0;
	const savedChats = $derived(chats.filter((chat) => chat.remoteID || chat.messages.length > 0)
		.sort((a, b) => (b.updated ?? '').localeCompare(a.updated ?? '') || b.id - a.id));
	let historyOpen = $state(false);
	let agentOpen = $state(false);
	let query = $state('');
	let rosterLoad = 0;
	const filteredAgents = $derived(enabledAgents.filter((item) =>
		`${item.name} ${item.description}`.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase())
	));
	let chatEl: HTMLElement | undefined = $state();
	let inputEl: HTMLTextAreaElement | null = $state(null);
	let closeButton: HTMLButtonElement | null = $state(null);
	let previousFocus: HTMLElement | null = null;
	const mobile = new IsMobile();
	const desktopWidth = 'clamp(20rem, 34vw, 27rem)';
	let viewportHeight = $state<number>();
	let viewportTop = $state(0);

	$effect(() => {
		if (!open || !mobile.current || !window.visualViewport) return;
		const viewport = window.visualViewport;
		const update = () => {
			viewportHeight = viewport.height;
			viewportTop = viewport.offsetTop;
		};
		update();
		viewport.addEventListener('resize', update);
		viewport.addEventListener('scroll', update);
		return () => {
			viewport.removeEventListener('resize', update);
			viewport.removeEventListener('scroll', update);
		};
	});

	$effect(() => {
		if (open) {
			if (document.activeElement instanceof HTMLElement) previousFocus = document.activeElement;
			void tick().then(() => { if (!mobile.current && open) closeButton?.focus(); });
		} else if (!mobile.current) {
			restoreFocus();
		}
	});

	function restoreFocus() {
		previousFocus?.focus();
		previousFocus = null;
	}
	let controller: AbortController | null = null;

	onDestroy(() => {
		rosterLoad++;
		historyVersion++;
		openingChat++;
		controller?.abort();
	});
	onMount(() => {
		const update = (event: Event) => {
			if ((event as CustomEvent<string>).detail === tenantID && open) void loadRoster();
		};
		window.addEventListener('chat-agents-updated', update);
		return () => window.removeEventListener('chat-agents-updated', update);
	});

	// Matches ai.MaxHistoryMessages on the server.
	const MAX_HISTORY = 20;

	const tenantID = $derived(page.url.searchParams.get('tenant') ?? '');
	const pageContext = $derived(page.url.pathname.split('/').filter(Boolean)[0] ?? 'dashboard');
	const currentPage = $derived(pageLabel(pageContext, $tenantMatterLabels.plural));
	/** Cleared with the page chip's ×; a new chat shares the page again. */
	let followPage = $state(true);
	const sharedPage = $derived(followPage && agent && agent.id !== 'feedback' ? currentPage : null);
	const attachTypes = $derived(agent ? ATTACHMENT_TYPES[agent.id] ?? [] : []);
	const forPage = $derived(sharedPage ? pageSuggestions(pageContext) : []);
	const suggestions = $derived(forPage.length ? forPage : agent?.starters ?? []);

	$effect(() => {
		if (open && tenantID) void loadRoster();
	});

	async function loadRoster() {
		const version = ++rosterLoad;
		try {
			const workspace = await api.getTenant(tenantID);
			if (version !== rosterLoad) return;
			retention = workspace.chat_retention_days ?? 0;
			roster = workspace.chat_agents ?? [];
			rosterState = 'ready';
			if (!enabledAgents.some((item) => item.id === current?.agent)) {
				newChat(enabledAgents[0]?.id);
			}
		} catch {
			if (version !== rosterLoad) return;
			rosterState = 'error';
		}
	}

	function selectChat(chat: Chat | undefined) {
		openingChat++;
		if (controller) {
			const reply = history.at(-1);
			if (reply?.state === 'streaming') reply.state = 'stopped';
			controller.abort();
			controller = null;
			loading = false;
		}
		current = chat;
		input = '';
		attachments = [];
		void tick().then(scrollToEnd);
	}

	function newChat(agentID = agent?.id) {
		chats = chats.filter((chat) => chat.remoteID || chat.messages.length > 0);
		if (!agentID) {
			selectChat(undefined);
			return;
		}
		followPage = true;
		chats.push({ id: ++nextChatID, agent: agentID, messages: [] });
		selectChat(chats[chats.length - 1]);
	}

	function pickAgent(agentID: string) {
		agentOpen = false;
		query = '';
		if (agentID !== current?.agent) newChat(agentID);
	}

	async function refreshHistory() {
		if (!retention) return;
		const version = ++historyVersion;
		historyError = '';
		try {
			const rows = await api.listChatHistory(tenantID);
			if (version !== historyVersion) return;
			const known = new Set(rows.map((row) => row.id));
			if (current?.remoteID && !known.has(current.remoteID)) newChat();
			chats = chats.filter((chat) => !chat.remoteID || known.has(chat.remoteID));
			for (const row of rows) {
				const existing = chats.find((chat) => chat.remoteID === row.id);
				if (existing) {
					existing.updated = row.updated_at;
				} else {
					chats.push({ id: ++nextChatID, remoteID: row.id, agent: row.agent,
						title: row.title, updated: row.updated_at, messages: [] });
				}
			}
		} catch (err) {
			if (version === historyVersion) historyError = parseApiError(err);
		}
	}

	async function openChat(chat: Chat) {
		const version = ++openingChat;
		historyError = '';
		if (chat.remoteID && (chat !== current || !loading)) {
			try {
				const messages = await api.getChatHistory(tenantID, chat.remoteID);
				if (version !== openingChat || !historyOpen) return;
				chat.messages = messages.map((saved, index) => {
					const local = chat.messages[index];
					return local?.role === saved.role && (local.savedText ?? local.content) === saved.content ? local : saved;
				});
			} catch (err) {
				if (version === openingChat) historyError = parseApiError(err);
				return;
			}
		}
		historyOpen = false;
		if (chat !== current) selectChat(chat);
	}

	async function deleteChat(chat: Chat) {
		if (!window.confirm(m.assist_deleteConfirm())) return;
		historyError = '';
		try {
			if (chat.remoteID) await api.deleteChatHistory(tenantID, chat.remoteID);
			historyVersion++;
			openingChat++;
			if (chat === current) newChat();
			chats = chats.filter((item) => item !== chat);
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
		// Send on an exact command runs it rather than asking the model.
		const command = !retry && COMMANDS.find((c) => c.name === input.trim());
		if (command) return runCommand(command);
		const msg = retry ? history.at(-2)?.content : input.trim();
		const sentAttachments = retry ? history.at(-2)?.attachments ?? [] : attachments;
		if (!msg || !tenantID || !current || !agent || loading) return;
		const feedback = agent.id === 'feedback';
		const thread = current;

		// Earlier turns the model actually produced, newest last. Failed replies
		// are UI messages, not model output; the API rejects more than MAX_HISTORY.
		const historyToSend = (retry ? history.slice(0, -2) : history)
			.filter((m) => m.state !== 'failed' && m.content)
			.slice(-MAX_HISTORY)
			.map((m) => ({ role: m.role, content: m.content, ...(m.attachments?.length ? { attachments: m.attachments } : {}) }));

		if (retry) {
			history.pop();
		} else {
			input = '';
			attachments = [];
			history.push({ role: 'user', content: msg, ...(sentAttachments.length ? { attachments: sentAttachments } : {}) });
		}
		history.push({ role: 'assistant', content: '', state: 'streaming' });
		// The proxied entry, so updates below re-render it.
		const reply = history[history.length - 1];
		const tenant = tenantID;
		const ctrl = new AbortController();
		controller = ctrl;
		loading = true;
		setTimeout(scrollToEnd, 0);

		try {
			const result = await api.streamAIChat(
				tenant,
				{
					agent: agent.id,
					...(retention ? { save_conversation: true, conversation_id: thread.remoteID } : {}),
					message: msg,
					history: feedback ? [] : historyToSend,
					page_context: feedback || !followPage ? undefined : pageContext,
					...(sentAttachments.length && attachTypes.length ? { attachments: sentAttachments.map(({ type, id, label }) => ({ type, id, label })) } : {})
				},
				{
					signal: ctrl.signal,
					onDelta: (text) => {
						if (controller !== ctrl || ctrl.signal.aborted || tenantID !== tenant) return;
						reply.content += text;
						scrollToEnd();
					}
				}
			);

			if (controller !== ctrl || ctrl.signal.aborted || tenantID !== tenant) return;
			if (result.conversation_id) {
				historyVersion++;
				thread.remoteID = result.conversation_id;
				thread.updated = new Date().toISOString();
			}
			if (result.history_save_failed) reply.error = m.assist_saveFailed();
			reply.content = result.text;
			reply.state = undefined;
			if (feedback && result.feedback_preview && result.feedback_id) {
				reply.savedText = result.text + "\n\n" + result.feedback_preview;
				reply.feedback = {
					id: result.feedback_id, text: result.feedback_preview, page: '', reply: false,
					replyAddress: result.feedback_reply_address, sending: false
				};
			}
			const target = result.navigate?.path ? chatNavigationTarget(result.navigate.path, tenant) : null;
			if (target) {
				await goto(target);
			}
		} catch (err) {
			if (controller !== ctrl) return;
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

	async function sendFeedback(draft: FeedbackDraft) {
		if (!draft.text.trim() || draft.sending || draft.outcome || agent?.id !== 'feedback') return;
		draft.sending = true;
		draft.error = undefined;
		try {
			draft.request ??= {
				agent: 'feedback', message: draft.text, history: [],
				send_feedback: true, feedback_id: draft.id,
				feedback_page: draft.page || undefined, feedback_reply: draft.reply
			};
			await api.streamAIChat(tenantID, draft.request, { onDelta: () => {} });
			draft.outcome = 'sent';
		} catch (err) {
			draft.error = parseApiError(err);
		} finally {
			draft.sending = false;
		}
	}

	function stop() {
		controller?.abort();
		// The textarea is re-enabled once the request settles.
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

<svelte:window onkeydown={(event) => {
	// Ctrl/⌘ J toggles the panel, except while typing in a field outside it.
	if ((event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'j') {
		const target = event.target instanceof HTMLElement ? event.target : null;
		const typing = target && (target.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName));
		if (typing && !target.closest('#chat-panel')) return;
		event.preventDefault();
		open = !open;
		return;
	}
	if (open && !mobile.current && event.key === 'Escape' && !event.defaultPrevented &&
		event.target instanceof Element && event.target.closest('#chat-panel') && !historyOpen && !agentOpen) {
		open = false;
	}
}} />


{#snippet panel()}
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
						{#if retention}<p class="px-2 pb-1 text-xs text-muted-foreground">{m.assist_historyDays({ days: retention })}</p>{/if}
						{#if historyError}<p class="px-2 text-xs text-destructive" role="alert">{historyError}</p>{/if}
						{#if savedChats.length === 0}
							<p class="px-2 py-2 text-sm text-muted-foreground">{m.assist_historyEmpty()}</p>
						{:else}
							<div class="max-h-56 overflow-y-auto">
								{#each savedChats as chat (chat.id)}
									<div class="flex items-center">
									<Button variant="ghost" class="h-auto min-w-0 flex-1 flex-col items-start gap-0 px-2 py-2"
										aria-current={chat === current ? 'true' : undefined} onclick={() => openChat(chat)}>
										<span class="w-full truncate text-left">{chat.title ?? chat.messages[0]?.content}</span>
										<span class="text-xs text-muted-foreground">{roster.find((item) => item.id === chat.agent)?.name ?? chat.agent}</span>
									</Button>
									<Button variant="ghost" size="icon-sm" disabled={chat === current && loading} aria-label={m.assist_deleteChat({ title: chat.title ?? chat.messages[0]?.content ?? '' })} onclick={() => deleteChat(chat)}><X aria-hidden="true" /></Button>
									</div>
								{/each}
							</div>
						{/if}
					</Popover.Content>
				</Popover.Root>
			</div>
			<p class="min-w-0 flex-1 truncate text-right text-xs text-muted-foreground" title={$tenantDisplayName}>
				{$tenantDisplayName}
			</p>
			{#if mobile.current}
				<Sheet.Close bind:ref={closeButton} class={buttonVariants({ variant: 'ghost', size: 'icon' })} aria-label={m.chat_close()}>
					<X aria-hidden="true" />
				</Sheet.Close>
			{:else}
				<Button bind:ref={closeButton} variant="ghost" size="icon" onclick={() => (open = false)} aria-label={m.chat_close()}>
					<X aria-hidden="true" />
				</Button>
			{/if}
		</div>

		<!-- role=log is a polite live region; aria-busy holds announcements until
		     a reply is complete so screen readers do not read every token. -->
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
						{#if !tenantID}
							<p>{m.assist_noWorkspace()}</p>
						{:else if rosterState === 'error'}
							<p role="alert">{m.assist_rosterError()}</p>
							<Button variant="outline" size="sm" onclick={loadRoster}>{m.chat_retry()}</Button>
						{:else if rosterState === 'loading'}
							<p role="status">{m.common_loading()}</p>
						{:else}
							<p>{m.assist_noAgents()}</p>
							<a class="underline" href="/settings/users?tenant={encodeURIComponent(tenantID)}&tab=agents#chat-agents">{m.assist_manageAgents()}</a>
						{/if}
					</div>
				{/if}
			{/if}
			{#each history as msg}
				<div class="chat-msg chat-msg--{msg.role}">
					{#if msg.content && msg.role === 'assistant' && msg.state !== 'streaming'}
						<!-- eslint-disable-next-line svelte/no-at-html-tags -- renderMarkdown sanitizes it (tests/utils/markdown.test.ts). -->
						<div class="chat-md">{@html renderMarkdown(msg.content, tenantID)}</div>
					{:else if msg.content}
						{#if msg.attachments?.length}
							<ul class="chat-attached" aria-label={m.assist_attached()}>
								{#each msg.attachments as att (att.type + att.id)}<li>{att.label}</li>{/each}
							</ul>
						{/if}
						<p>{msg.content}</p>
					{:else if msg.state === 'streaming'}
						<p class="chat-typing" role="status" aria-live="polite"><span class="sr-only">{m.chat_assistantReplying()}</span>…</p>
					{/if}
					{#if msg.error && !msg.state}<p role="alert" class="chat-msg-error">{msg.error}</p>{/if}
					{#if msg.state === 'stopped'}
						<p class="chat-msg-note">Stopped.</p>
					{:else if msg.state === 'failed'}
						<p class="chat-msg-error">{msg.error}</p>
						{#if msg === history.at(-1)}
							<Button variant="outline" size="sm" onclick={() => send(true)} disabled={loading}>{m.chat_retry()}</Button>
						{/if}
					{/if}
				</div>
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
								aria-label={m.assist_feedbackText()} readonly={!!draft.request} />
							<label class="grid gap-1">
								{m.assist_feedbackPage()}
								<select class="rounded-md border bg-background p-1" bind:value={draft.page} disabled={!!draft.request}>
									<option value="">{m.assist_feedbackNoPage()}</option>
									{#each feedbackPages as label (label)}<option value={label}>{label}</option>{/each}
								</select>
							</label>
							{#if draft.replyAddress}
								<label class="flex items-start gap-2 break-all">
									<input type="checkbox" bind:checked={draft.reply} disabled={!!draft.request} />
									{m.assist_feedbackReply({ email: draft.replyAddress })}
								</label>
							{/if}
							{#if draft.error}<p class="chat-proposal-error" role="alert">{draft.error}</p>{/if}
							<div class="flex flex-wrap gap-2">
								<Button size="sm" onclick={() => sendFeedback(draft)} disabled={draft.sending || !draft.text.trim() || !agent}>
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
			{#if agent?.id !== 'feedback' && showFeedback && history.length > 0}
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
			{:else if !followPage && currentPage && agent && agent.id !== 'feedback'}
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
							<!-- Keys are handled on the textarea via aria-activedescendant; click is for pointer and AT. -->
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
					aria-activedescendant={commandMatches.length ? `chat-command-${commandIndex}` : undefined} class="min-w-0 max-h-32 min-h-10 resize-none border-0 bg-transparent shadow-none focus-visible:ring-0"
					bind:ref={inputEl} bind:value={input} aria-label={m.assist_message()}
					onkeydown={onKeydown}
					placeholder={agent?.id === 'feedback' ? m.assist_feedbackPrompt() : sharedPage ? m.assist_placeholderPage({ page: sharedPage }) : m.assist_placeholder()}
					rows={1} maxlength={8000} disabled={loading || !agent}
				/>
				<div class="flex min-w-0 items-center justify-between gap-2 px-1 pb-1">
					<div class="flex min-w-0 items-center gap-1">
					{#if attachTypes.length}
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
									<Button variant={item.id === agent?.id ? 'secondary' : 'ghost'}
										class="h-auto w-full justify-start whitespace-normal text-left"
										aria-current={item.id === agent?.id ? 'true' : undefined} onclick={() => pickAgent(item.id)}>
										{item.name}
									</Button>
								{:else}
									<p class="p-2 text-sm text-muted-foreground">{m.assist_noMatches()}</p>
								{/each}
							</div>
						</Popover.Content>
					</Popover.Root>
					</div>
					{#if loading}
						<Button variant="outline" size="sm" onclick={stop} aria-label={m.assist_stopReply()}>{m.assist_stop()}</Button>
					{:else}
						<Button size="icon-sm" onclick={() => send()} disabled={!input.trim() || !agent} aria-label={m.assist_send()}>
							<ArrowUp aria-hidden="true" />
						</Button>
					{/if}
				</div>
			</div>
			<p class="chat-footer">{m.assist_footer()}</p>
		</div>
{/snippet}

{#if mobile.current}
	<Sheet.Root bind:open>
		<Sheet.Content id="chat-panel" side="right" showCloseButton={false}
			onOpenAutoFocus={(event) => { event.preventDefault(); closeButton?.focus(); }}
			onCloseAutoFocus={(event) => { event.preventDefault(); restoreFocus(); }}
			class="flex gap-0 overflow-hidden border-0 bg-background p-0 data-[side=right]:border-0"
			style={`width: 100%; max-width: none; bottom: auto; top: ${viewportTop}px; height: ${viewportHeight ? `${viewportHeight}px` : '100dvh'}`}>
			<Sheet.Title class="sr-only">{m.assist_title()}</Sheet.Title>
			{@render panel()}
		</Sheet.Content>
	</Sheet.Root>
{:else if open}
	<aside id="chat-panel" aria-labelledby="chat-heading"
		class="sticky top-0 flex h-dvh shrink-0 flex-col border-l bg-background" style:width={desktopWidth}>
		{@render panel()}
	</aside>
{/if}

<ChatStrip {open} mobile={mobile.current} controls="chat-panel" onclick={() => (open = !open)} />

<style>

	.chat-header {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		padding: 0.65rem;
		border-bottom: 1px solid var(--color-border);
	}

	:global(.chat-popover) {
		z-index: 60;
		max-width: calc(100dvw - 1.5rem);
		padding: 0.45rem;
		border: 1px solid var(--color-border);
		border-radius: 0.75rem;
		background: var(--color-surface);
		box-shadow: 0 8px 22px rgb(15 23 42 / 14%);
	}

	.chat-empty {
		display: grid;
		justify-items: center;
		gap: 0.5rem;
		margin: auto 0;
		padding: 1rem 0.25rem;
		text-align: center;
	}

	.chat-caps {
		display: grid;
		gap: 0.3rem;
		width: 100%;
		max-width: 18rem;
		margin-top: 0.75rem;
		padding: 0.75rem 0 0 1rem;
		border-top: 1px solid var(--color-border);
		color: var(--color-text-muted);
		font-size: var(--legacy-text-sm);
		list-style: disc;
		text-align: left;
	}

	.chat-page-chip {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		max-width: 100%;
		margin: 0 0 0.4rem;
		padding: 0.15rem 0.3rem 0.15rem 0.55rem;
		border: 1px solid var(--color-border);
		border-radius: 999px;
		background: var(--color-surface);
		color: var(--color-text);
		font-size: var(--legacy-text-sm);
	}
	.chat-page-chip span {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.chat-page-chip button {
		display: grid;
		place-items: center;
		width: 1.25rem;
		height: 1.25rem;
		border: 0;
		border-radius: 999px;
		background: transparent;
		color: var(--color-text-muted);
		cursor: pointer;
	}
	.chat-page-chip button:hover {
		background: var(--color-border);
		color: var(--color-text);
	}

	.chat-attach-chips,
	.chat-attached {
		display: flex;
		flex-wrap: wrap;
		gap: 0.25rem;
		margin: 0 0 0.4rem;
		padding: 0;
		list-style: none;
	}
	.chat-attach-chips li,
	.chat-attached li {
		display: inline-flex;
		align-items: center;
		gap: 0.2rem;
		max-width: 14rem;
		padding: 0.1rem 0.25rem 0.1rem 0.5rem;
		border: 1px solid var(--color-border);
		border-radius: 999px;
		background: var(--accent);
		font-size: var(--legacy-text-sm);
	}
	.chat-attached li {
		padding-right: 0.5rem;
		background: rgb(255 255 255 / 15%);
		border-color: rgb(255 255 255 / 35%);
	}
	.chat-attach-chips span {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.chat-attach-chips button {
		display: grid;
		place-items: center;
		width: 1.1rem;
		height: 1.1rem;
		border: 0;
		border-radius: 999px;
		background: transparent;
		color: var(--color-text-muted);
		cursor: pointer;
	}

	.chat-commands {
		position: absolute;
		right: 0;
		bottom: calc(100% + 0.35rem);
		left: 0;
		z-index: 10;
		display: grid;
		margin: 0;
		padding: 0.25rem;
		border: 1px solid var(--color-border);
		border-radius: 0.6rem;
		background: var(--color-surface, var(--background));
		box-shadow: 0 6px 20px rgb(0 0 0 / 12%);
		list-style: none;
	}
	.chat-commands li {
		display: flex;
		gap: 0.6rem;
		padding: 0.35rem 0.5rem;
		border-radius: 0.4rem;
		font-size: var(--legacy-text-sm);
		cursor: pointer;
	}
	.chat-commands li[aria-selected='true'] {
		background: var(--accent);
	}

	.chat-footer {
		margin: 0.4rem 0 0;
		color: var(--color-text-muted);
		font-size: 0.7rem;
		text-align: center;
	}

	.chat-agent-icon {
		display: grid;
		place-items: center;
		width: 4rem;
		height: 4rem;
		border-radius: 1.125rem;
		background: var(--color-primary);
		color: var(--color-surface);
		margin-bottom: 0.35rem;
	}

	.chat-messages {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		padding: 0.75rem;
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		background: var(--color-surface);
	}

	.chat-msg {
		max-width: 88%;
	}

	.chat-msg p {
		margin: 0;
		font-size: var(--legacy-text-base);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		line-height: 1.5;
	}

	.chat-md {
		font-size: var(--legacy-text-base);
		line-height: 1.5;
		overflow-wrap: anywhere;
	}
	.chat-md :global(:where(p, ul, ol, pre, blockquote, table, h1, h2, h3, h4, hr)) {
		margin: 0 0 0.5rem;
	}
	.chat-md :global(:last-child) {
		margin-bottom: 0;
	}
	.chat-md :global(p) {
		white-space: normal;
	}
	.chat-md :global(:where(ul, ol)) {
		padding-left: 1.25rem;
	}
	.chat-md :global(ul) {
		list-style: disc;
	}
	.chat-md :global(ol) {
		list-style: decimal;
	}
	.chat-md :global(:where(h1, h2, h3, h4)) {
		font-size: 1em;
		font-weight: 600;
	}
	.chat-md :global(a) {
		color: var(--ring);
		text-decoration: underline;
	}
	.chat-md :global(code) {
		padding: 0 0.2rem;
		border-radius: 0.2rem;
		background: var(--color-border);
		font-family: var(--font-mono, monospace);
		font-size: 0.9em;
	}
	.chat-md :global(pre) {
		overflow-x: auto;
		padding: 0.5rem;
		border-radius: 0.35rem;
		background: var(--color-border);
	}
	.chat-md :global(pre code) {
		padding: 0;
		background: none;
	}
	.chat-md :global(blockquote) {
		padding-left: 0.6rem;
		border-left: 3px solid var(--color-border);
		color: var(--color-text-muted);
	}
	.chat-md :global(table) {
		display: block;
		overflow-x: auto;
		border-collapse: collapse;
		font-variant-numeric: tabular-nums;
	}
	.chat-md :global(:where(th, td)) {
		padding: 0.2rem 0.4rem;
		border: 1px solid var(--color-border);
		text-align: left;
	}

	.chat-msg--user {
		align-self: flex-end;
		background: var(--color-primary);
		color: var(--color-surface);
		padding: 0.45rem 0.7rem;
		border-radius: 1rem 1rem 0.2rem 1rem;
	}

	.chat-msg--assistant {
		align-self: flex-start;
		color: var(--color-text);
	}

	.chat-typing,
	.chat-msg p.chat-msg-note {
		color: var(--color-text-muted);
	}

	.chat-msg p.chat-msg-note {
		font-size: var(--legacy-text-sm);
		font-style: italic;
	}

	.chat-msg p.chat-msg-error {
		padding: 0.35rem 0.5rem;
		border-radius: var(--legacy-radius-xs);
		background: var(--color-error-soft);
		color: var(--color-error);
		font-size: var(--legacy-text-sm);
	}

	.chat-proposal {
		align-self: stretch;
		border: 1px solid var(--color-border);
		border-radius: var(--legacy-radius-sm);
		padding: 0.6rem 0.75rem;
		font-size: var(--legacy-text-sm);
		color: var(--color-text);
	}
	.chat-proposal-error {
		margin: 0.5rem 0 0;
		padding: 0.35rem 0.5rem;
		border-radius: var(--legacy-radius-xs);
		background: var(--color-error-soft);
		color: var(--color-error);
	}

	.chat-input-row {
		flex-shrink: 0;
		padding: 0.6rem 0.75rem max(0.6rem, env(safe-area-inset-bottom));
		border-top: 1px solid var(--color-border);
		background: var(--color-surface);
		border-radius: 0 0 var(--legacy-radius-md) var(--legacy-radius-md);
	}

</style>
