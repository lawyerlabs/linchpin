<!--
	OpenRouter sends the admin back here after the sign-in (OAuth PKCE). The page posts the code to the API,
	which checks the sign-in cookie, exchanges the code for a key and saves it. The key never reaches the browser.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { replaceState } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { HttpError } from '#lib/errors.ts';
	import { takeOpenRouterTenant } from '#lib/openrouter-connect.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { parseApiError } from '#lib/utils/tenant.ts';

	let status = $state<'working' | 'done' | 'failed'>('working');
	let error = $state('');
	let tenantId = $state('');
	let backHref = $derived(tenantId ? `/settings/api-access?tenant=${encodeURIComponent(tenantId)}#providers` : '/settings/api-access');

	onMount(() => {
		const code = page.url.searchParams.get('code') ?? '';
		// The workspace from this tab's sign-in; the address bar's workspace is only a fallback, and a
		// wrong one fails safely because the sign-in cookie belongs to one workspace.
		tenantId = takeOpenRouterTenant() || (page.url.searchParams.get('tenant') ?? '');
		// The code is single use; keep it out of the address bar and history.
		if (code) {
			const clean = new URL(page.url.href);
			clean.searchParams.delete('code');
			clean.searchParams.delete('state');
			try {
				replaceState(clean, {});
			} catch {
				// The router may not be ready; the code expires anyway.
			}
		}
		if (!code) {
			fail(m.openRouterCallback_cancelled());
		} else if (!tenantId) {
			fail(m.openRouterCallback_noWorkspace());
		} else {
			void complete(tenantId, code);
		}
	});

	function fail(message: string) {
		status = 'failed';
		error = message;
	}

	async function complete(id: string, code: string) {
		try {
			await api.completeOpenRouterConnect(id, code);
			status = 'done';
		} catch (err) {
			fail(err instanceof HttpError && err.status === 502 ? m.openRouterCallback_unavailable() : parseApiError(err));
		}
	}
</script>

<svelte:head>
	<title>{m.openRouterCallback_title()} - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="content">
	<SettingsPageHeader scope="workspace" title={m.openRouterCallback_title()} description={m.apiAccess_providersIntro()} />
	{#if status === 'working'}
		<p class="text-sm text-muted-foreground" role="status">{m.openRouterCallback_working()}</p>
	{:else if status === 'done'}
		<ErrorAlert message={m.openRouterCallback_success()} type="success" />
	{:else}
		<ErrorAlert message={error} />
	{/if}
	{#if status !== 'working'}
		<a class="text-sm underline" href={backHref}>{m.openRouterCallback_back()}</a>
	{/if}
</SettingsPageFrame>
