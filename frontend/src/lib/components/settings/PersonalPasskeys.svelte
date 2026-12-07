<script lang="ts">
	/**
	 * The signed-in person's own passkeys. Any signed-in person can manage them, whatever their
	 * workspace role; nobody else can. Adding or removing one asks for the current password, which
	 * lives only in this component's state and is cleared after each attempt.
	 */
	import { tick } from 'svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import SkeletonRows from '#lib/components/SkeletonRows.svelte';
	import { api, type Passkey } from '#lib/api.ts';
	import { HttpError } from '#lib/errors.ts';
	import { creationOptions, credentialJSON, passkeyCancelled, passkeyErrorMessage, passkeysSupported } from '#lib/passkeys.ts';
	import * as m from '#lib/paraglide/messages.js';

	let passkeys = $state<Passkey[]>([]);
	let isLoading = $state(true);
	let unavailable = $state(false);
	let supported = $state(true);
	let error = $state('');
	let notice = $state('');
	// The open form: adding a passkey, or confirming removal of one.
	let mode = $state<'' | 'add' | 'remove'>('');
	let target = $state<Passkey | null>(null);
	let label = $state('');
	let password = $state('');
	let busy = $state(false);
	let formHeading: HTMLElement | undefined = $state();
	let addButton: HTMLButtonElement | null = $state(null);

	$effect(() => {
		supported = passkeysSupported();
		void load();
	});

	async function load() {
		isLoading = true;
		error = '';
		try {
			passkeys = await api.listPasskeys();
		} catch (err) {
			if (err instanceof HttpError && err.status === 503) unavailable = true;
			else error = passkeyErrorMessage(err);
		} finally {
			isLoading = false;
		}
	}

	async function open(next: 'add' | 'remove', passkey: Passkey | null = null) {
		mode = next;
		target = passkey;
		label = '';
		password = '';
		error = '';
		notice = '';
		await tick();
		formHeading?.focus();
	}

	async function close() {
		mode = '';
		target = null;
		password = '';
		await tick();
		addButton?.focus();
	}

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (!password) {
			error = m.passkeys_passwordRequired();
			return;
		}
		busy = true;
		error = '';
		notice = '';
		const confirmPassword = password;
		password = '';
		try {
			if (mode === 'add') {
				const { ceremony, options } = await api.beginPasskeyRegistration(confirmPassword);
				const credential = (await navigator.credentials.create({ publicKey: creationOptions(options) })) as PublicKeyCredential | null;
				if (!credential) throw new DOMException('cancelled', 'NotAllowedError');
				const added = await api.finishPasskeyRegistration(ceremony, credentialJSON(credential), label.trim());
				passkeys = [...passkeys, added];
				notice = m.passkeys_added({ name: added.label });
			} else if (target) {
				await api.deletePasskey(target.id, confirmPassword);
				passkeys = passkeys.filter((row) => row.id !== target?.id);
				notice = m.passkeys_removed({ name: target.label });
			}
			await close();
		} catch (err) {
			error = passkeyErrorMessage(err);
			if (passkeyCancelled(err)) await close();
		} finally {
			busy = false;
		}
	}

	function formatDate(value?: string): string {
		return value ? new Date(value).toLocaleDateString() : '';
	}
</script>

<section aria-labelledby="passkeys-heading" class="space-y-4">
	<div class="flex flex-wrap items-start justify-between gap-4">
		<div class="max-w-2xl space-y-1">
			<h2 id="passkeys-heading" class="text-lg font-semibold">{m.passkeys_heading()}</h2>
			<p class="text-sm text-muted-foreground">{m.passkeys_intro()}</p>
		</div>
		{#if !unavailable && supported && !mode && !isLoading}
			<Button bind:ref={addButton} onclick={() => open('add')}>{m.passkeys_add()}</Button>
		{/if}
	</div>

	<ErrorAlert message={error} dismissible onDismiss={() => (error = '')} />
	<ErrorAlert message={notice} type="success" dismissible onDismiss={() => (notice = '')} />

	{#if unavailable}
		<p class="text-sm text-muted-foreground">{m.passkeys_unavailable()}</p>
	{:else}
		{#if !supported}
			<p class="text-sm text-muted-foreground">{m.passkeys_unsupported()}</p>
		{/if}

		{#if mode}
			<Card.Root class="p-4">
				<form class="space-y-4" onsubmit={submit} novalidate>
					<h3 id="passkey-form-heading" class="font-semibold" tabindex="-1" bind:this={formHeading}>
						{mode === 'add' ? m.passkeys_add() : m.passkeys_removeHeading({ name: target?.label ?? '' })}
					</h3>
					{#if mode === 'add'}
						<div class="space-y-1">
							<Label for="passkey-label">{m.passkeys_label()}</Label>
							<Input id="passkey-label" bind:value={label} maxlength={100} autocomplete="off" aria-describedby="passkey-label-hint" />
							<p id="passkey-label-hint" class="text-sm text-muted-foreground">{m.passkeys_labelHint()}</p>
						</div>
					{/if}
					<div class="space-y-1">
						<Label for="passkey-password">{m.passkeys_confirmPassword()}</Label>
						<Input id="passkey-password" type="password" bind:value={password} autocomplete="current-password" required />
					</div>
					<div class="flex gap-2">
						<Button type="submit" variant={mode === 'remove' ? 'destructive' : 'default'} disabled={busy}>
							{mode === 'add' ? m.passkeys_continue() : m.passkeys_remove()}
						</Button>
						<Button type="button" variant="outline" disabled={busy} onclick={close}>{m.apiAccess_cancel()}</Button>
					</div>
				</form>
			</Card.Root>
		{/if}

		{#if isLoading}
			<SkeletonRows rows={3} columns={3} />
		{:else if passkeys.length === 0}
			<p class="text-sm text-muted-foreground">{m.passkeys_none()}</p>
		{:else}
			<Card.Root class="overflow-x-auto p-4">
				<Table.Root>
					<Table.Header>
						<Table.Row>
							<Table.Head>{m.passkeys_colName()}</Table.Head>
							<Table.Head>{m.apiAccess_colCreated()}</Table.Head>
							<Table.Head>{m.apiAccess_colLastUsed()}</Table.Head>
							<Table.Head><span class="sr-only">{m.passkeys_remove()}</span></Table.Head>
						</Table.Row>
					</Table.Header>
					<Table.Body>
						{#each passkeys as passkey (passkey.id)}
							<Table.Row>
								<Table.Cell>{passkey.label}</Table.Cell>
								<Table.Cell>{formatDate(passkey.created_at)}</Table.Cell>
								<Table.Cell>{passkey.last_used_at ? formatDate(passkey.last_used_at) : m.apiAccess_notUsed()}</Table.Cell>
								<Table.Cell class="text-right">
									<Button
										variant="outline"
										size="sm"
										disabled={busy}
										aria-label={`${m.passkeys_remove()} ${passkey.label}`}
										onclick={() => open('remove', passkey)}
									>
										{m.passkeys_remove()}
									</Button>
								</Table.Cell>
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
			</Card.Root>
		{/if}
	{/if}
</section>
