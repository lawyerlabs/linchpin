<script lang="ts">
	/**
	 * Email unlock for the AI assistant: the admin enters an email, receives a 6-digit code, then enters it.
	 * Reusable outside settings (onboarding) through `tenantId` and `onUnlocked`.
	 * `onUnlocked` fires right after the success notice is set; a parent that unmounts this
	 * component on unlock should announce success itself.
	 */
	import { api } from '#lib/api.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { HttpError } from '#lib/errors.ts';
	import * as m from '#lib/paraglide/messages.js';

	let { tenantId, onUnlocked }: { tenantId: string; onUnlocked?: () => void } = $props();
	let email = $state('');
	let code = $state('');
	let codeSent = $state(false);
	let busy = $state(false);
	let error = $state('');
	let notice = $state('');

	/** The server's own reason for a refused request; generic text for anything else. */
	function unlockError(err: unknown): string {
		if (err instanceof HttpError && err.status < 500 && err.message) return err.message;
		return m.assist_unlockFailed();
	}

	async function sendCode(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		busy = true;
		error = '';
		notice = '';
		try {
			await api.startAssistantUnlock(tenantId, email.trim());
			codeSent = true;
			notice = m.assist_unlockCodeSent();
		} catch (err) {
			error = unlockError(err);
		} finally {
			busy = false;
		}
	}

	async function confirmCode(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		busy = true;
		error = '';
		try {
			await api.confirmAssistantUnlock(tenantId, email.trim(), code.trim());
			notice = m.assist_unlockDone();
			onUnlocked?.();
		} catch (err) {
			error = unlockError(err);
		} finally {
			busy = false;
		}
	}
</script>

<section class="grid gap-3 border-b pb-4" aria-labelledby="assistant-unlock-heading">
	<h3 id="assistant-unlock-heading" class="text-sm font-semibold">{m.assist_unlockTitle()}</h3>
	{#if error}
		<ErrorAlert message={error} type="error" onDismiss={() => (error = '')} />
	{/if}
	{#if notice}
		<p class="text-sm text-muted-foreground" role="status">{notice}</p>
	{/if}
	{#if !codeSent}
		<form class="grid gap-2" onsubmit={sendCode}>
			<label for="assistant-unlock-email" class="text-sm font-medium">{m.assist_unlockEmailLabel()}</label>
			<Input id="assistant-unlock-email" type="email" autocomplete="email" required bind:value={email} disabled={busy} aria-describedby="assistant-unlock-consent" />
			<p id="assistant-unlock-consent" class="text-sm text-muted-foreground">{m.assist_unlockConsent()}</p>
			<Button type="submit" class="w-fit" disabled={busy || !email.trim()}>{m.assist_unlockSendCode()}</Button>
		</form>
	{:else}
		<form class="grid gap-2" onsubmit={confirmCode}>
			<label for="assistant-unlock-code" class="text-sm font-medium">{m.assist_unlockCodeLabel()}</label>
			<Input id="assistant-unlock-code" inputmode="numeric" autocomplete="one-time-code" pattern={'[0-9]{6}'} maxlength={6} required bind:value={code} disabled={busy} />
			<div class="flex gap-2">
				<Button type="submit" disabled={busy || !/^\d{6}$/.test(code.trim())}>{m.assist_unlockConfirm()}</Button>
				<Button type="button" variant="outline" disabled={busy} onclick={() => { codeSent = false; code = ''; error = ''; notice = ''; }}>{m.assist_unlockChangeEmail()}</Button>
			</div>
		</form>
	{/if}
</section>
