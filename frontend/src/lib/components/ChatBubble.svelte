<script lang="ts">
	import { onDestroy, onMount, tick } from 'svelte';
	import { IsMobile } from '#lib/hooks/is-mobile.svelte.ts';
	import { m } from '#lib/paraglide/messages.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.ts';
	import ArrowUp from '@lucide/svelte/icons/arrow-up';
	import Compass from '@lucide/svelte/icons/compass';
	import Eye from '@lucide/svelte/icons/eye';
	import Plus from '@lucide/svelte/icons/plus';
	import X from '@lucide/svelte/icons/x';
	import { Textarea } from '#lib/components/ui/textarea/index.ts';
	import * as Sheet from '#lib/components/ui/sheet/index.ts';
	import { tenantDisplayName, tenantMatterLabels } from '#lib/stores/role.ts';
	import { pageLabel } from '#lib/utils/aiPageContext.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type ChatAgent } from '#lib/api.ts';
	import { chatErrorMessage, chatNavigationTarget } from '#lib/utils/aiChat.ts';
	import { renderMarkdown } from '#lib/utils/markdown.ts';
	import ChatStrip from '#lib/components/shell/ChatStrip.svelte';
	import AssistantSurface from '#lib/components/AssistantSurface.svelte';
	import { journalProposalHandoff } from '#lib/stores/journalProposal.ts';

	interface HistoryMessage {
		role: 'user' | 'assistant';
		content: string;
		/** streaming: reply in flight; stopped: canceled by the user; failed: see error. */
		state?: 'streaming' | 'stopped' | 'failed';
		error?: string;
	}

	// Core serves only the Workspace Guide; other agents come from the assistant module.
	const GUIDE = 'guide';

	/** Assistant module access for this tenant; null when the module is absent or not readable. */
	let { open = $bindable(false), assistant = null }: { open?: boolean; assistant?: { readOnly: boolean } | null } = $props();
	let roster = $state<ChatAgent[]>([]);
	let financeSharingTenant = $state<string>();
	let checkingFinanceSharing = $state(false);
	let input = $state('');
	let loading = $state(false);
	let history = $state<HistoryMessage[]>([]);
	let guide = $state<ChatAgent>();
	let rosterState = $state<'loading' | 'ready' | 'error'>('loading');
	let rosterLoad = 0;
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
		controller?.abort();
	});
	onMount(() => {
		const update = (event: Event) => {
			if ((event as CustomEvent<string>).detail === tenantID && open) void loadRoster();
		};
		const refocus = () => {
			if (open && tenantID) void loadRoster();
		};
		window.addEventListener('chat-agents-updated', update);
		window.addEventListener('focus', refocus);
		return () => {
			window.removeEventListener('chat-agents-updated', update);
			window.removeEventListener('focus', refocus);
		};
	});

	// Matches ai.MaxHistoryMessages on the server.
	const MAX_HISTORY = 20;

	const tenantID = $derived(page.url.searchParams.get('tenant') ?? '');
	const pageContext = $derived(page.url.pathname.split('/').filter(Boolean)[0] ?? 'dashboard');
	const currentPage = $derived(pageLabel(pageContext, $tenantMatterLabels.plural));
	/** Cleared with the page chip's ×; a new chat shares the page again. */
	let followPage = $state(true);
	const sharedPage = $derived(followPage && guide ? currentPage : null);

	$effect(() => {
		tenantID;
		clearFinanceSharing();
	});

	$effect(() => {
		if (open && tenantID) {
			financeSharingTenant = undefined;
			journalProposalHandoff.set(null);
			void loadRoster();
		}
	});

	function clearFinanceSharing() {
		financeSharingTenant = undefined;
		journalProposalHandoff.set(null);
	}

	async function loadRoster() {
		const firm = tenantID;
		const version = ++rosterLoad;
		checkingFinanceSharing = true;
		try {
			const workspace = await api.getTenant(firm);
			if (version !== rosterLoad || firm !== tenantID) return;
			roster = workspace.chat_agents ?? [];
			if (workspace.finance_assistant_provider === true) financeSharingTenant = firm;
			else clearFinanceSharing();
			guide = roster.find((item) => item.id === GUIDE && item.enabled && item.available);
			rosterState = 'ready';
		} catch {
			if (version !== rosterLoad || firm !== tenantID) return;
			clearFinanceSharing();
			rosterState = 'error';
		} finally {
			if (version === rosterLoad && firm === tenantID) checkingFinanceSharing = false;
		}
	}

	function newChat() {
		if (controller) {
			controller.abort();
			controller = null;
			loading = false;
		}
		history = [];
		input = '';
		followPage = true;
	}

	function startPrompt(prompt: string) {
		input = prompt;
		void tick().then(() => inputEl?.focus());
	}

	function scrollToEnd() {
		if (chatEl) chatEl.scrollTop = chatEl.scrollHeight;
	}

	async function send(retry = false) {
		const msg = retry ? history.at(-2)?.content : input.trim();
		if (!msg || !tenantID || !guide || loading) return;

		// Earlier turns the model actually produced, newest last. Failed replies
		// are UI messages, not model output; the API rejects more than MAX_HISTORY.
		const historyToSend = (retry ? history.slice(0, -2) : history)
			.filter((m) => m.state !== 'failed' && m.content)
			.slice(-MAX_HISTORY)
			.map((m) => ({ role: m.role, content: m.content }));

		if (retry) {
			history.pop();
		} else {
			input = '';
			history.push({ role: 'user', content: msg });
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
				{ agent: GUIDE, message: msg, history: historyToSend, page_context: followPage ? pageContext : undefined },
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
			reply.content = result.text;
			reply.state = undefined;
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

	function stop() {
		controller?.abort();
		// The textarea is re-enabled once the request settles.
		setTimeout(() => inputEl?.focus(), 0);
	}

	function onKeydown(e: KeyboardEvent) {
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
		event.target instanceof Element && event.target.closest('#chat-panel')) {
		open = false;
	}
}} />


{#snippet panel()}
		{#if assistant}
			{#key tenantID}
			<AssistantSurface tenantID={tenantID} financeSharing={financeSharingTenant === tenantID} {checkingFinanceSharing} onfinancerefused={clearFinanceSharing} agents={roster} pageContext={pageContext} currentPage={currentPage}
				readOnly={assistant.readOnly} onclose={() => (open = false)} onroster={loadRoster} />
			{/key}
		{:else}
		<div class="chat-header">
			<h2 id="chat-heading" class="sr-only">{m.assist_title()}</h2>
			<Button variant="ghost" size="sm" onclick={newChat} disabled={!guide}>
				<Plus aria-hidden="true" />{m.assist_new()}
			</Button>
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
				{#if guide}
					<div class="chat-empty">
						<span class="chat-agent-icon"><Compass size={29} aria-hidden="true" /></span>
						<h3 class="text-xl font-semibold tracking-tight">{guide.name}</h3>
						<p class="max-w-[29ch] text-sm text-muted-foreground">{guide.description}</p>
						{#if guide.starters.length}
							<div class="mt-3 grid w-full max-w-72 gap-2">
								{#each guide.starters as prompt (prompt)}
									<Button variant="outline" class="h-auto justify-start whitespace-normal px-3 py-2 text-left"
										onclick={() => startPrompt(prompt)}>{prompt}</Button>
								{/each}
							</div>
						{/if}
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
						<p>{msg.content}</p>
					{:else if msg.state === 'streaming'}
						<p class="chat-typing" role="status" aria-live="polite"><span class="sr-only">{m.chat_assistantReplying()}</span>…</p>
					{/if}
					{#if msg.state === 'stopped'}
						<p class="chat-msg-note">{m.assist_stopped()}</p>
					{:else if msg.state === 'failed'}
						<p class="chat-msg-error">{msg.error}</p>
						{#if msg === history.at(-1)}
							<Button variant="outline" size="sm" onclick={() => send(true)} disabled={loading}>{m.chat_retry()}</Button>
						{/if}
					{/if}
				</div>
			{/each}
		</div>

		<div class="chat-input-row">
			{#if sharedPage}
				<p class="chat-page-chip">
					<Eye class="size-3.5" aria-hidden="true" />
					<span>{m.assist_pageChip({ page: sharedPage })}</span>
					<button type="button" aria-label={m.assist_pageStop()} title={m.assist_pageStop()} onclick={() => (followPage = false)}>
						<X class="size-3" aria-hidden="true" />
					</button>
				</p>
			{:else if !followPage && currentPage && guide}
				<Button variant="ghost" size="sm" class="mb-1 h-7 w-fit px-2 text-xs" onclick={() => (followPage = true)}>
					<Eye aria-hidden="true" />{m.assist_pageShare()}
				</Button>
			{/if}
			<div class="relative rounded-xl border bg-background p-1 focus-within:border-ring">
				<Textarea
					class="min-w-0 max-h-32 min-h-10 resize-none border-0 bg-transparent shadow-none focus-visible:ring-0"
					bind:ref={inputEl} bind:value={input} aria-label={m.assist_message()}
					onkeydown={onKeydown}
					placeholder={sharedPage ? m.assist_placeholderPage({ page: sharedPage }) : m.assist_placeholder()}
					rows={1} maxlength={8000} disabled={loading || !guide}
				/>
				<div class="flex min-w-0 items-center justify-end gap-2 px-1 pb-1">
					{#if loading}
						<Button variant="outline" size="sm" onclick={stop} aria-label={m.assist_stopReply()}>{m.assist_stop()}</Button>
					{:else}
						<Button size="icon-sm" onclick={() => send()} disabled={!input.trim() || !guide} aria-label={m.assist_send()}>
							<ArrowUp aria-hidden="true" />
						</Button>
					{/if}
				</div>
			</div>
			<p class="chat-footer">{m.assist_footer()}</p>
		</div>
		{/if}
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
	/* Global so AssistantSurface (module chat) and its popovers share the panel styles; every class is chat-prefixed. */
	:global {
		.chat-header {
			display: flex;
			align-items: center;
			gap: var(--spacing-sm);
			padding: 0.65rem;
			border-bottom: 1px solid var(--color-border);
		}

		.chat-popover {
			z-index: var(--z-popover);
			max-width: calc(100dvw - var(--spacing-lg));
			padding: 0.45rem;
			border: 1px solid var(--color-border);
			border-radius: 0.75rem;
			background: var(--color-surface);
			box-shadow: var(--shadow-lg);
		}

		.chat-empty {
			display: grid;
			justify-items: center;
			gap: var(--spacing-sm);
			margin: auto 0;
			padding: var(--spacing-md) var(--spacing-xs);
			text-align: center;
		}

		.chat-caps {
			display: grid;
			gap: 0.3rem;
			width: 100%;
			max-width: 18rem;
			margin-top: 0.75rem;
			padding: 0.75rem 0 0 var(--spacing-md);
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
			border-radius: var(--radius-pill);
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
			border-radius: var(--radius-pill);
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
			gap: var(--spacing-xs);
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
			padding: 0.1rem var(--spacing-xs) 0.1rem var(--spacing-sm);
			border: 1px solid var(--color-border);
			border-radius: var(--radius-pill);
			background: var(--accent);
			font-size: var(--legacy-text-sm);
		}
		.chat-attached li {
			padding-right: var(--spacing-sm);
			/* translucent overlay on user-bubble bg; no exact token — keep literal */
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
			border-radius: var(--radius-pill);
			background: transparent;
			color: var(--color-text-muted);
			cursor: pointer;
		}

		.chat-commands {
			position: absolute;
			right: 0;
			bottom: calc(100% + 0.35rem);
			left: 0;
			z-index: var(--z-raised);
			display: grid;
			margin: 0;
			padding: var(--spacing-xs);
			border: 1px solid var(--color-border);
			border-radius: 0.6rem;
			background: var(--color-surface, var(--background));
			box-shadow: var(--shadow-lg);
			list-style: none;
		}
		.chat-commands li {
			display: flex;
			gap: 0.6rem;
			padding: 0.35rem var(--spacing-sm);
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
			font-size: var(--legacy-text-xs);
			text-align: center;
		}

		.chat-agent-icon {
			display: grid;
			place-items: center;
			width: 4rem;
			height: 4rem;
			border-radius: var(--radius-panel);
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
			gap: var(--spacing-sm);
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
		.chat-md :where(p, ul, ol, pre, blockquote, table, h1, h2, h3, h4, hr) {
			margin: 0 0 var(--spacing-sm);
		}
		.chat-md :last-child {
			margin-bottom: 0;
		}
		.chat-md p {
			white-space: normal;
		}
		.chat-md :where(ul, ol) {
			padding-left: 1.25rem;
		}
		.chat-md ul {
			list-style: disc;
		}
		.chat-md ol {
			list-style: decimal;
		}
		.chat-md :where(h1, h2, h3, h4) {
			font-size: 1em; /* keep headings at body size; no token for relative em */
			font-weight: var(--font-weight-semibold);
		}
		.chat-md a {
			color: var(--ring);
			text-decoration: underline;
		}
		.chat-md code {
			padding: 0 var(--spacing-2xs);
			border-radius: var(--radius-control);
			background: var(--color-border);
			font-family: var(--font-mono, monospace);
			font-size: 0.9em; /* shrinks relative to parent; no token for relative em */
		}
		.chat-md pre {
			overflow-x: auto;
			padding: var(--spacing-sm);
			border-radius: var(--radius-control);
			background: var(--color-border);
		}
		.chat-md pre code {
			padding: 0;
			background: none;
		}
		.chat-md blockquote {
			padding-left: 0.6rem;
			border-left: 3px solid var(--color-border); /* 3px accent stripe; structural */
			color: var(--color-text-muted);
		}
		.chat-md table {
			display: block;
			overflow-x: auto;
			border-collapse: collapse;
			font-variant-numeric: tabular-nums;
		}
		.chat-md :where(th, td) {
			padding: var(--spacing-2xs) var(--spacing-xs);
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
			padding: 0.35rem var(--spacing-sm);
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
			margin: var(--spacing-sm) 0 0;
			padding: 0.35rem var(--spacing-sm);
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
	}
</style>
