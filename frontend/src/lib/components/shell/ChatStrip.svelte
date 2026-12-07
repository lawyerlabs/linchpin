<script lang="ts">
	/**
	 * Opens and closes the AI assistant panel (ChatBubble). Desktop: a thin column on the
	 * right edge of the shell. Mobile: a small tab on the right edge.
	 */
	import Sparkles from '@lucide/svelte/icons/sparkles';
	import { m } from '#lib/paraglide/messages.js';

	let { open, onclick, controls, mobile }: { open: boolean; onclick: () => void; controls: string; mobile: boolean } = $props();
	const shortcut = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘J' : 'Ctrl J';
</script>

{#if mobile}
	{#if !open}
		<button type="button" class="chat-tab" aria-label={m.chat_title()} aria-expanded={open} aria-controls={controls} {onclick}>
			<Sparkles class="size-4" aria-hidden="true" />
		</button>
	{/if}
{:else}
	<button type="button" class="chat-strip" class:chat-strip--open={open} aria-label={m.chat_title()}
		aria-expanded={open} aria-controls={controls} aria-keyshortcuts="Control+J Meta+J" title="{m.chat_title()} ({shortcut})" {onclick}>
		<Sparkles class="size-4" aria-hidden="true" />
		<span class="chat-strip-label" aria-hidden="true">{m.workspace_ask()}</span>
		<kbd aria-hidden="true">{shortcut}</kbd>
	</button>
{/if}

<style>
	.chat-strip {
		position: sticky;
		top: 0;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: var(--spacing-sm);
		flex-shrink: 0;
		width: 2.75rem;
		height: 100dvh;
		padding: 0.85rem 0;
		border: 0;
		border-left: 1px solid var(--color-border);
		background: var(--sidebar);
		color: var(--primary);
		cursor: pointer;
		transition: background var(--duration-fast);
	}
	.chat-strip:hover,
	.chat-strip--open {
		background: var(--accent);
	}
	.chat-strip:focus-visible {
		outline: var(--focus-ring-width) solid var(--ring);
		outline-offset: calc(-1 * var(--focus-ring-offset));
	}
	.chat-strip-label {
		writing-mode: vertical-rl;
		transform: rotate(180deg);
		font-size: var(--legacy-text-xs);
		font-weight: var(--font-weight-medium);
		letter-spacing: 0.02em; /* slight caps tracking; no token at this step */
	}
	.chat-strip kbd {
		padding: 0 var(--spacing-xs);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-control);
		background: var(--background);
		color: var(--muted-foreground);
		font-family: inherit;
		font-size: 0.6rem;
		writing-mode: vertical-rl;
		transform: rotate(180deg);
	}

	/* Small tab on the right edge; sits above content, below sheets. */
	.chat-tab {
		position: fixed;
		top: 50%;
		right: 0;
		z-index: var(--z-dock);
		display: grid;
		place-items: center;
		width: 1.75rem;
		height: 3rem;
		transform: translateY(-50%);
		border: 1px solid var(--color-border);
		border-right: 0;
		border-radius: var(--radius-panel) 0 0 var(--radius-panel);
		background: var(--background);
		color: var(--primary);
		box-shadow: var(--shadow-sm);
		cursor: pointer;
	}
	.chat-tab:focus-visible {
		outline: var(--focus-ring-width) solid var(--ring);
		outline-offset: var(--focus-ring-offset);
	}
</style>
