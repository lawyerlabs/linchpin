<script lang="ts" module>
	import { HttpError } from '#lib/errors.ts';
	import * as m from '#lib/paraglide/messages.js';

	/** The module list entry fields this card reads. */
	export type ActivatableModule = {
		id: string;
		activate?: boolean;
		access: { enabled: boolean; read: boolean; write: boolean };
	};

	/** 20 Crockford base32 characters once spaces and dashes are removed, ignoring case (no I, L, O or U). */
	export function isActivationCode(code: string): boolean {
		return /^[0-9A-HJKMNP-TV-Z]{20}$/i.test(code.replace(/[\s-]/g, ''));
	}

	/** Plain text for a refused activation. The server's own text is never shown, so nothing it echoes leaks. */
	export function activationError(err: unknown): string {
		const status = err instanceof HttpError ? err.status : 0;
		if (status === 400 || status === 403) return m.modules_activateCodeInvalid();
		if (status === 409) return m.modules_activateBoundElsewhere();
		if (status === 429) return m.modules_activateTooMany();
		return m.modules_activateUnavailable();
	}
</script>

<script lang="ts">
	/**
	 * A paid module's state in the workspace, and "Activate with a code" while it is not active or its paid period
	 * ended (read-only), so a lapsed workspace can renew. `onActivated` lets the page reload the module list.
	 */
	import { api } from '#lib/api.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';

	let {
		tenantId,
		module,
		title,
		description,
		onActivated
	}: {
		tenantId: string;
		module: ActivatableModule;
		title: string;
		description: string;
		onActivated?: () => void | Promise<void>;
	} = $props();

	let code = $state('');
	let busy = $state(false);
	let error = $state('');
	let notice = $state('');

	const active = $derived(module.access.enabled && module.access.write);
	const readOnly = $derived(module.access.enabled && module.access.read && !module.access.write);
	const inputId = $derived(`module-activation-code-${module.id}`);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		error = '';
		notice = '';
		if (!isActivationCode(code)) {
			error = m.modules_activateCodeInvalid();
			return;
		}
		busy = true;
		try {
			await api.activateModule(tenantId, module.id, code.trim());
			code = '';
			notice = m.modules_activateDone();
			// The app layout reloads the module list (navigation, read and write access) on this event.
			window.dispatchEvent(new CustomEvent('chat-agents-updated', { detail: tenantId }));
			await onActivated?.();
		} catch (err) {
			error = activationError(err);
		} finally {
			busy = false;
		}
	}
</script>

<section class="grid gap-3 rounded-lg border p-4" aria-labelledby="module-{module.id}-heading">
	<div class="flex flex-wrap items-start justify-between gap-2">
		<div class="grid gap-1">
			<h2 id="module-{module.id}-heading" class="text-base font-semibold">{title}</h2>
			<p class="text-sm text-muted-foreground">{description}</p>
		</div>
		{#if active}
			<Badge variant="secondary">{m.modules_stateActive()}</Badge>
		{:else if readOnly}
			<Badge variant="outline">{m.modules_stateReadOnly()}</Badge>
		{:else}
			<Badge variant="outline">{m.modules_stateInactive()}</Badge>
		{/if}
	</div>

	{#if notice}
		<p class="text-sm text-muted-foreground" role="status">{notice}</p>
	{:else if active}
		<p class="text-sm text-muted-foreground">{m.modules_stateActiveDesc()}</p>
	{:else if readOnly}
		<p class="text-sm text-muted-foreground">{m.modules_stateReadOnlyDesc()}</p>
	{/if}

	{#if !active}
		{#if module.activate}
			<form class="grid gap-2" onsubmit={submit}>
				<h3 class="text-sm font-semibold">{m.modules_activateTitle()}</h3>
				{#if error}
					<ErrorAlert message={error} type="error" onDismiss={() => (error = '')} />
				{/if}
				<label for={inputId} class="text-sm font-medium">{m.modules_activateCodeLabel()}</label>
				<Input
					id={inputId}
					autocomplete="off"
					autocapitalize="characters"
					spellcheck={false}
					maxlength={40}
					required
					bind:value={code}
					disabled={busy}
					aria-describedby="{inputId}-hint"
				/>
				<p id="{inputId}-hint" class="text-sm text-muted-foreground">{m.modules_activateCodeHint()}</p>
				<Button type="submit" class="w-fit" disabled={busy || !code.trim()}>{m.modules_activateSubmit()}</Button>
			</form>
		{:else}
			<p class="text-sm text-muted-foreground">{m.modules_activateNotAvailable()}</p>
		{/if}
	{/if}
</section>
