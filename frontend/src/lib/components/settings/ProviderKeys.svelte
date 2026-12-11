<script lang="ts">
	/**
	 * Workspace provider keys for owners and admins (ADR-007). The server never returns a secret:
	 * secret inputs always open empty, and what an admin types lives only in `draft` until it is
	 * sent. The draft is cleared on save, cancel, navigation, unmount and workspace switch.
	 */
	import { onDestroy, untrack } from 'svelte';
	import { beforeNavigate } from '$app/navigation';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { PUBLIC_DO_AFFILIATE_URL } from '$app/env/public';
	import { api, type ProviderKeyStatus } from '#lib/api.ts';
	import { HttpError } from '#lib/errors.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { confirmAction } from '#lib/stores/confirm.svelte.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { beginOpenRouterConnect } from '#lib/openrouter-connect.ts';

	let { tenantId }: { tenantId: string } = $props();

	let providers = $state<ProviderKeyStatus[]>([]);
	let isLoading = $state(true);
	let unavailable = $state(false);
	let error = $state('');
	let notice = $state('');
	let editing = $state('');
	let draft = $state<Record<string, string>>({});
	let agreed = $state(false);
	let formError = $state('');
	let busy = $state('');
	/** The admin's data-sharing agreement for Connect OpenRouter, given before leaving for openrouter.ai. */
	let openRouterAgreed = $state(false);
	/** Unsaved add-provider form for a new `ai.<slug>` entry; rendered with the list. */
	let adding = $state<ProviderKeyStatus | null>(null);
	let rows = $derived(adding ? [...providers, adding] : providers);
	let generation = 0;

	$effect(() => {
		const id = tenantId;
		untrack(() => {
			closeForm();
			openRouterAgreed = false;
			notice = '';
			void load(id);
		});
	});
	beforeNavigate(() => closeForm());
	onDestroy(() => closeForm());

	function closeForm() {
		editing = '';
		adding = null;
		draft = {};
		agreed = false;
		formError = '';
	}

	async function load(id: string) {
		const current = ++generation;
		isLoading = true;
		unavailable = false;
		error = '';
		providers = [];
		try {
			const rows = await api.listProviderKeys(id);
			if (current === generation) providers = rows;
		} catch (err) {
			if (current !== generation) return;
			if (err instanceof HttpError && err.status === 503) unavailable = true;
			else error = parseApiError(err);
		} finally {
			if (current === generation) isLoading = false;
		}
	}

	function openForm(provider: ProviderKeyStatus) {
		closeForm();
		editing = provider.id;
		for (const field of provider.fields) {
			draft[field.name] = field.secret ? '' : (field.value ?? '');
		}
	}

	async function save(event: SubmitEvent, provider: ProviderKeyStatus) {
		event.preventDefault();
		const values: Record<string, string> = {};
		for (const field of provider.fields) {
			const value = (draft[field.name] ?? '').trim();
			if (value && value !== (field.secret ? '' : (field.value ?? ''))) values[field.name] = value;
			if (!value && !field.configured && !field.optional) {
				formError = m.providerKeys_required({ label: field.label });
				return;
			}
		}
		if (!provider.acknowledgement && !agreed) {
			formError = m.providerKeys_ackRequired();
			return;
		}
		const current = generation;
		busy = provider.id;
		formError = '';
		error = '';
		notice = '';
		try {
			if (Object.keys(values).length > 0) await api.saveProviderKeys(tenantId, provider.id, values);
			if (!provider.acknowledgement) await api.acknowledgeProvider(tenantId, provider.id);
			if (current !== generation) return;
			closeForm();
			notice = m.providerKeys_saved();
			await load(tenantId);
		} catch (err) {
			if (current === generation) formError = parseApiError(err);
		} finally {
			// The reload above advances `generation`, so release this provider's buttons by id.
			if (busy === provider.id) busy = '';
		}
	}

	async function act(provider: ProviderKeyStatus, kind: 'remove' | 'withdraw') {
		const question =
			kind === 'remove'
				? m.providerKeys_removeConfirm({ name: provider.label })
				: m.providerKeys_withdrawConfirm({ name: provider.label });
		if (!(await confirmAction({ title: question, confirmLabel: kind === 'remove' ? m.providerKeys_remove() : m.providerKeys_withdraw(), destructive: true }))) return;
		const current = generation;
		busy = provider.id;
		error = '';
		notice = '';
		try {
			if (kind === 'remove') await api.removeProviderKeys(tenantId, provider.id);
			else await api.withdrawProviderAcknowledgement(tenantId, provider.id);
			if (current !== generation) return;
			notice = kind === 'remove' ? m.providerKeys_removed() : m.providerKeys_withdrawn();
			closeForm();
			await load(tenantId);
		} catch (err) {
			if (current === generation) error = parseApiError(err);
		} finally {
			// The reload above advances `generation`, so release this provider's buttons by id.
			if (busy === provider.id) busy = '';
		}
	}

	/** Opens the add form for a new named AI provider, saved as `ai.<slug>` (#342). */
	function addProvider() {
		const answer = window.prompt(m.providerKeys_addPrompt());
		if (answer === null) return;
		const name = answer.trim();
		const slug = name.toLowerCase().replace(/[^a-z0-9-]/g, '-').slice(0, 32);
		if (!/^[a-z0-9][a-z0-9-]{0,31}$/.test(slug)) {
			error = m.providerKeys_nameInvalid();
			return;
		}
		const id = `ai.${slug}`;
		if (providers.some((provider) => provider.id === id)) {
			error = m.providerKeys_nameTaken();
			return;
		}
		openNew(id, name, '');
	}

	const DIGITALOCEAN_ID = 'ai.digitalocean';
	/** DigitalOcean serverless inference speaks the OpenAI chat API at this root; the client adds /v1. */
	const DIGITALOCEAN_BASE_URL = 'https://inference.do-ai.run';
	let hasDigitalOcean = $derived(providers.some((provider) => provider.id === DIGITALOCEAN_ID));

	function connectDigitalOcean() {
		openNew(DIGITALOCEAN_ID, 'DigitalOcean', DIGITALOCEAN_BASE_URL);
	}

	const OPENROUTER_ID = 'ai.openrouter';
	/** OpenRouter's OpenAI-compatible root; the client adds /v1. Shared with the connect flow on the server. */
	const OPENROUTER_BASE_URL = 'https://openrouter.ai/api';
	let hasOpenRouter = $derived(providers.some((provider) => provider.id === OPENROUTER_ID));

	/** Sends the admin to openrouter.ai to approve Linchpin; the callback page saves the key. */
	async function connectOpenRouter() {
		if (!openRouterAgreed) return;
		busy = OPENROUTER_ID;
		error = '';
		notice = '';
		try {
			await beginOpenRouterConnect(tenantId);
		} catch (err) {
			error = parseApiError(err);
			busy = '';
		}
	}

	function pasteOpenRouterKey() {
		openNew(OPENROUTER_ID, 'OpenRouter', OPENROUTER_BASE_URL);
	}

	function openNew(id: string, name: string, baseUrl: string) {
		error = '';
		notice = '';
		closeForm();
		adding = {
			id,
			label: name,
			available: true,
			configured: false,
			fields: [
				{ name: 'label', label: m.providerKeys_nameLabel(), secret: false, configured: false },
				{ name: 'base_url', label: m.providerKeys_baseUrl(), secret: false, configured: false },
				{ name: 'model', label: m.providerKeys_model(), secret: false, configured: false, optional: true },
				{ name: 'api_key', label: m.providerKeys_apiKey(), secret: true, configured: false }
			]
		};
		editing = id;
		draft = { label: name, base_url: baseUrl, model: '', api_key: '' };
	}

	function isTestable(provider: ProviderKeyStatus) {
		return (provider.id === 'ai' || provider.id.startsWith('ai.')) && provider.configured && !!provider.acknowledgement;
	}

	async function testConnection(provider: ProviderKeyStatus) {
		const current = generation;
		busy = provider.id;
		error = '';
		notice = '';
		try {
			const result = await api.testProvider(tenantId, provider.id);
			if (current !== generation) return;
			notice = m.providerKeys_testOk({ count: result.models.length });
		} catch (err) {
			if (current === generation) error = parseApiError(err);
		} finally {
			if (current === generation) busy = '';
		}
	}

	function hasStoredValues(provider: ProviderKeyStatus) {
		return provider.fields.some((field) => field.configured);
	}

	function formatDate(value: string) {
		return new Date(value).toLocaleDateString();
	}
</script>

<ErrorAlert message={error} dismissible onDismiss={() => (error = '')} />
<ErrorAlert message={notice} type="success" dismissible onDismiss={() => (notice = '')} />

{#if isLoading}
	<p class="text-sm text-muted-foreground">{m.common_loading()}</p>
{:else if unavailable}
	<p class="max-w-2xl text-sm">{m.providerKeys_unavailable()}</p>
{:else}
	{#if !hasDigitalOcean}
		<Card.Root class="space-y-2 p-4" aria-labelledby="provider-connect-digitalocean">
			<h3 id="provider-connect-digitalocean" class="font-semibold">{m.providerKeys_doTitle()}</h3>
			<p class="text-sm text-muted-foreground">{m.providerKeys_doDescription()}</p>
			<div class="flex flex-wrap items-center gap-3">
				<Button size="sm" disabled={busy !== '' || adding !== null} onclick={connectDigitalOcean}>
					{m.providerKeys_doConnect()}
				</Button>
				{#if PUBLIC_DO_AFFILIATE_URL}
					<a class="text-sm underline" href={PUBLIC_DO_AFFILIATE_URL} target="_blank" rel="noopener noreferrer sponsored">
						{m.providerKeys_doSignUp()}
					</a>
				{/if}
			</div>
			{#if PUBLIC_DO_AFFILIATE_URL}
				<p class="text-xs text-muted-foreground">{m.providerKeys_doDisclosure()}</p>
			{/if}
		</Card.Root>
	{/if}
	{#if !hasOpenRouter && adding?.id !== OPENROUTER_ID}
		<Card.Root class="space-y-2 p-4" aria-labelledby="provider-connect-openrouter">
			<h3 id="provider-connect-openrouter" class="font-semibold">{m.providerKeys_orTitle()}</h3>
			<p class="text-sm text-muted-foreground">{m.providerKeys_orDescription()}</p>
			<p class="text-sm text-muted-foreground">{m.providerKeys_orWhy()}</p>
			<div class="flex items-start gap-2">
				<Checkbox id="provider-connect-openrouter-agree" bind:checked={openRouterAgreed} />
				<Label for="provider-connect-openrouter-agree" class="font-normal leading-snug">
					{m.providerKeys_ackLabel({ name: m.providerKeys_orTitle() })}
				</Label>
			</div>
			<div class="flex flex-wrap items-center gap-3">
				<Button size="sm" disabled={!openRouterAgreed || busy !== '' || adding !== null} onclick={connectOpenRouter}>
					{m.providerKeys_orConnect()}
				</Button>
				<Button variant="link" size="sm" disabled={busy !== '' || adding !== null} onclick={pasteOpenRouterKey}>
					{m.providerKeys_orPaste()}
				</Button>
			</div>
		</Card.Root>
	{/if}
	<div class="flex justify-end">
		<Button variant="link" size="sm" disabled={busy !== '' || adding !== null} onclick={addProvider}>
			{m.providerKeys_addProvider()}
		</Button>
	</div>
	<div class="grid gap-4">
		{#each rows as provider (provider.id)}
			<Card.Root class="space-y-3 p-4" aria-labelledby={`provider-${provider.id}`}>
				<div class="flex flex-wrap items-start justify-between gap-2">
					<div class="space-y-1">
						<h3 id={`provider-${provider.id}`} class="font-semibold">{provider.label}</h3>
						{#if provider.description}
							<p class="text-sm text-muted-foreground">{provider.description}</p>
						{/if}
					</div>
					<span class="text-sm font-medium">
						{provider.configured ? m.providerKeys_configured() : m.providerKeys_notConfigured()}
					</span>
				</div>

				{#if !provider.available}
					<p class="text-sm">{m.providerKeys_notOffered()}</p>
				{/if}

				{#if editing === provider.id}
					<form class="grid gap-3" onsubmit={(event) => save(event, provider)} novalidate>
						{#each provider.fields as field (field.name)}
							<div class="space-y-1">
								<Label for={`${provider.id}-${field.name}`}>{field.label}</Label>
								<Input
									id={`${provider.id}-${field.name}`}
									type={field.secret ? 'password' : 'text'}
									autocomplete="off"
									spellcheck={false}
									placeholder={field.secret && field.configured ? m.providerKeys_keepSecret() : ''}
									bind:value={draft[field.name]}
								/>
							</div>
						{/each}
						{#if !provider.acknowledgement}
							<div class="flex items-start gap-2">
								<Checkbox id={`${provider.id}-agree`} bind:checked={agreed} />
								<Label for={`${provider.id}-agree`} class="font-normal leading-snug">
									{m.providerKeys_ackLabel({ name: provider.label })}
								</Label>
							</div>
						{/if}
						{#if formError}
							<p class="text-sm text-destructive" role="alert">{formError}</p>
						{/if}
						<div class="flex gap-2">
							<Button type="submit" disabled={busy === provider.id}>{m.providerKeys_save()}</Button>
							<Button type="button" variant="outline" onclick={closeForm}>{m.providerKeys_cancel()}</Button>
						</div>
					</form>
				{:else}
					{#if hasStoredValues(provider)}
						<dl class="grid gap-1 text-sm sm:grid-cols-[max-content_1fr] sm:gap-x-4">
							{#each provider.fields.filter((field) => field.configured) as field (field.name)}
								<dt class="text-muted-foreground">{field.label}</dt>
								<dd class="break-all">
									{#if field.secret}
										{field.last4 ? m.providerKeys_secretSet({ last4: field.last4 }) : m.providerKeys_secretSetShort()}
									{:else}
										<span class="font-mono">{field.value}</span>
									{/if}
								</dd>
							{/each}
						</dl>
					{/if}
					{#if provider.available}
						<p class="text-sm text-muted-foreground">
							{provider.acknowledgement
								? m.providerKeys_ackOn({ date: formatDate(provider.acknowledgement.acknowledged_at) })
								: m.providerKeys_ackOff()}
						</p>
					{/if}
					<div class="flex flex-wrap gap-2">
						{#if provider.available}
							<Button variant="outline" size="sm" onclick={() => openForm(provider)}>
								{hasStoredValues(provider) ? m.providerKeys_edit() : m.providerKeys_setUp()}
							</Button>
						{/if}
						{#if hasStoredValues(provider)}
							<Button variant="outline" size="sm" disabled={busy === provider.id} onclick={() => act(provider, 'remove')}>
								{m.providerKeys_remove()}
							</Button>
						{/if}
						{#if isTestable(provider)}
							<Button variant="outline" size="sm" disabled={busy === provider.id} onclick={() => testConnection(provider)}>
								{m.providerKeys_test()}
							</Button>
						{/if}
						{#if provider.acknowledgement}
							<Button variant="outline" size="sm" disabled={busy === provider.id} onclick={() => act(provider, 'withdraw')}>
								{m.providerKeys_withdraw()}
							</Button>
						{/if}
					</div>
				{/if}
			</Card.Root>
		{/each}
	</div>
{/if}
