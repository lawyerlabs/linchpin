<script lang="ts">
	/**
	 * The signed-in person's Linchpin API tokens for one workspace.
	 *
	 * The raw token exists only in `secret`, a variable local to this component, and only while the
	 * one-time view is open. It is cleared on Done, on navigation, on unmount and when the workspace
	 * changes, and a create response that arrives after a workspace switch is discarded.
	 */
	import { onDestroy, tick, untrack } from 'svelte';
	import { beforeNavigate } from '$app/navigation';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { api, type APIToken } from '#lib/api.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { confirmAction } from '#lib/stores/confirm.svelte.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';

	let { tenantId }: { tenantId: string } = $props();

	let tokens = $state<APIToken[]>([]);
	let isLoading = $state(true);
	let error = $state('');
	let notice = $state('');
	let showForm = $state(false);
	let name = $state('');
	let expires = $state('');
	let nameError = $state('');
	let expiresError = $state('');
	let isCreating = $state(false);
	let revokingId = $state('');
	let secret = $state('');
	let copyStatus = $state('');
	let loadGeneration = 0;
	let requestGeneration = 0;
	let secretHeading: HTMLElement | undefined = $state();

	const minExpiry = localDate(new Date(Date.now() + 24 * 60 * 60 * 1000));

	$effect(() => {
		const id = tenantId;
		untrack(() => {
			requestGeneration++;
			clearSecret();
			resetForm();
			notice = '';
			void load(id);
		});
	});
	beforeNavigate(() => clearSecret());
	onDestroy(() => clearSecret());

	function clearSecret() {
		secret = '';
		copyStatus = '';
	}

	function resetForm() {
		showForm = false;
		name = '';
		expires = '';
		nameError = '';
		expiresError = '';
		isCreating = false;
	}

	async function load(id: string) {
		const generation = ++loadGeneration;
		isLoading = true;
		error = '';
		tokens = [];
		try {
			const rows = await api.listAPITokens(id);
			if (generation === loadGeneration) tokens = rows;
		} catch (err) {
			if (generation === loadGeneration) error = parseApiError(err);
		} finally {
			if (generation === loadGeneration) isLoading = false;
		}
	}

	async function create(event: SubmitEvent) {
		event.preventDefault();
		const trimmed = name.trim();
		if (!trimmed) {
			nameError = m.apiAccess_tokenNameRequired();
			return;
		}
		const endsAt = expires ? endOfLocalDay(expires) : '';
		if (endsAt && new Date(endsAt).getTime() <= Date.now()) {
			expiresError = m.apiAccess_expiresFuture();
			return;
		}
		const requestedFor = tenantId;
		const generation = requestGeneration;
		nameError = '';
		expiresError = '';
		error = '';
		notice = '';
		isCreating = true;
		try {
			const result = await api.createAPIToken(requestedFor, {
				name: trimmed,
				...(endsAt ? { expires_at: endsAt } : {})
			});
			if (generation !== requestGeneration) return;
			tokens = [result.api_token, ...tokens];
			resetForm();
			secret = result.token;
			await tick();
			secretHeading?.focus();
		} catch (err) {
			if (generation === requestGeneration) error = parseApiError(err);
		} finally {
			if (generation === requestGeneration) isCreating = false;
		}
	}

	async function revoke(token: APIToken) {
		if (!(await confirmAction({ title: m.apiAccess_revoke(), body: m.apiAccess_revokeConfirm({ name: token.name }), confirmLabel: m.apiAccess_revoke(), destructive: true }))) return;
		const requestedFor = tenantId;
		const generation = requestGeneration;
		revokingId = token.id;
		error = '';
		notice = '';
		try {
			await api.revokeAPIToken(requestedFor, token.id);
			if (generation !== requestGeneration) return;
			tokens = tokens.filter((row) => row.id !== token.id);
			notice = m.apiAccess_revoked();
		} catch (err) {
			if (generation === requestGeneration) error = parseApiError(err);
		} finally {
			if (generation === requestGeneration) revokingId = '';
		}
	}

	async function copySecret() {
		try {
			await navigator.clipboard.writeText(secret);
			copyStatus = m.apiAccess_copied();
		} catch {
			copyStatus = m.apiAccess_copyFailed();
		}
	}

	function localDate(date: Date): string {
		const pad = (n: number) => String(n).padStart(2, '0');
		return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
	}

	/** The end of the chosen day in the person's own time zone, as an absolute instant. */
	function endOfLocalDay(day: string): string {
		return new Date(`${day}T23:59:59`).toISOString();
	}

	function formatDate(value?: string): string {
		return value ? new Date(value).toLocaleDateString() : '';
	}
</script>

<section id="tokens" aria-labelledby="tokens-heading" class="space-y-4">
	<div class="flex flex-wrap items-start justify-between gap-4">
		<div class="max-w-2xl space-y-1">
			<h2 id="tokens-heading" class="text-lg font-semibold">{m.apiAccess_tokensHeading()}</h2>
			<p class="text-sm text-muted-foreground">{m.apiAccess_tokensIntro()}</p>
		</div>
		{#if !showForm && !secret}
			<Button onclick={() => (showForm = true)}>{m.apiAccess_newToken()}</Button>
		{/if}
	</div>

	<ErrorAlert message={error} dismissible onDismiss={() => (error = '')} />
	<ErrorAlert message={notice} type="success" dismissible onDismiss={() => (notice = '')} />

	{#if secret}
		<Card.Root class="space-y-3 border-primary p-4" role="region" aria-labelledby="secret-heading">
			<h3 id="secret-heading" class="font-semibold" tabindex="-1" bind:this={secretHeading}>
				{m.apiAccess_secretHeading()}
			</h3>
			<p class="text-sm">{m.apiAccess_secretWarning()}</p>
			<Label for="new-api-token">{m.apiAccess_secretLabel()}</Label>
			<div class="flex flex-wrap gap-2">
				<Input
					id="new-api-token"
					class="min-w-0 flex-1 font-mono"
					readonly
					value={secret}
					autocomplete="off"
					spellcheck={false}
					onfocus={(event) => event.currentTarget.select()}
				/>
				<Button variant="outline" onclick={copySecret}>{m.apiAccess_copy()}</Button>
				<Button onclick={clearSecret}>{m.apiAccess_done()}</Button>
			</div>
			<p class="text-sm text-muted-foreground" aria-live="polite">{copyStatus}</p>
		</Card.Root>
	{/if}

	{#if showForm}
		<Card.Root class="p-4">
			<form class="grid gap-4 sm:grid-cols-[1fr_auto]" onsubmit={create} novalidate>
				<div class="space-y-1">
					<Label for="api-token-name">{m.apiAccess_tokenName()}</Label>
					<Input
						id="api-token-name"
						bind:value={name}
						maxlength={100}
						autocomplete="off"
						aria-invalid={nameError ? 'true' : undefined}
						aria-describedby={nameError ? 'api-token-name-error' : undefined}
					/>
					{#if nameError}
						<p id="api-token-name-error" class="text-sm text-destructive">{nameError}</p>
					{/if}
				</div>
				<div class="space-y-1">
					<Label for="api-token-expires">{m.apiAccess_expires()}</Label>
					<Input
						id="api-token-expires"
						type="date"
						min={minExpiry}
						bind:value={expires}
						aria-invalid={expiresError ? 'true' : undefined}
						aria-describedby={expiresError ? 'api-token-expires-hint api-token-expires-error' : 'api-token-expires-hint'}
					/>
					<p id="api-token-expires-hint" class="text-sm text-muted-foreground">{m.apiAccess_expiresHint()}</p>
					{#if expiresError}
						<p id="api-token-expires-error" class="text-sm text-destructive">{expiresError}</p>
					{/if}
				</div>
				<div class="flex gap-2 sm:col-span-2">
					<Button type="submit" disabled={isCreating}>{m.apiAccess_create()}</Button>
					<Button type="button" variant="outline" onclick={resetForm}>{m.apiAccess_cancel()}</Button>
				</div>
			</form>
		</Card.Root>
	{/if}

	{#if isLoading}
		<p class="text-sm text-muted-foreground">{m.common_loading()}</p>
	{:else if tokens.length === 0}
		<p class="text-sm text-muted-foreground">{m.apiAccess_noTokens()}</p>
	{:else}
		<Card.Root class="overflow-x-auto p-4">
			<Table.Root>
				<Table.Header>
					<Table.Row>
						<Table.Head>{m.apiAccess_colName()}</Table.Head>
						<Table.Head>{m.apiAccess_colPrefix()}</Table.Head>
						<Table.Head>{m.apiAccess_colCreated()}</Table.Head>
						<Table.Head>{m.apiAccess_colLastUsed()}</Table.Head>
						<Table.Head>{m.apiAccess_colExpires()}</Table.Head>
						<Table.Head><span class="sr-only">{m.apiAccess_revoke()}</span></Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each tokens as token (token.id)}
						<Table.Row>
							<Table.Cell>{token.name}</Table.Cell>
							<Table.Cell class="font-mono">{token.token_prefix}…</Table.Cell>
							<Table.Cell>{formatDate(token.created_at)}</Table.Cell>
							<Table.Cell>{token.last_used_at ? formatDate(token.last_used_at) : m.apiAccess_notUsed()}</Table.Cell>
							<Table.Cell>{token.expires_at ? formatDate(token.expires_at) : m.apiAccess_never()}</Table.Cell>
							<Table.Cell class="text-right">
								<Button
									variant="outline"
									size="sm"
									disabled={revokingId === token.id}
									aria-label={`${m.apiAccess_revoke()} ${token.name}`}
									onclick={() => revoke(token)}
								>
									{m.apiAccess_revoke()}
								</Button>
							</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		</Card.Root>
	{/if}
</section>
