<script lang="ts">
  import * as Alert from "#lib/components/ui/alert/index.js";
  import * as Card from "#lib/components/ui/card/index.js";
  import * as Field from "#lib/components/ui/field/index.js";
  import { Button } from "#lib/components/ui/button/index.js";
  import { Checkbox } from "#lib/components/ui/checkbox/index.js";
  import { Input } from "#lib/components/ui/input/index.js";
  import { Label } from "#lib/components/ui/label/index.js";
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { credentialJSON, passkeyCancelled, passkeyErrorMessage, passkeysSupported, requestOptions } from '#lib/passkeys.ts';
	import { PUBLIC_DEMO_MODE } from '$app/env/public';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';

	const showInvitedNotice = $derived(page.url.searchParams.get('invited') === '1');

	// Public demo credentials are shown only when the deployment opts in; inputs stay blank.
	const showDemoNotice = PUBLIC_DEMO_MODE === 'true';
	const DEMO_EMAIL = 'demo1@example.com';
	const DEMO_PASSWORD = 'demo12345';

	let email = $state('');
	let password = $state('');
	let showPassword = $state(false);
	let error = $state('');
	let errorType = $state<'auth' | 'network' | 'server' | 'unknown'>('unknown');
	let isLoading = $state(false);
	let isRegister = $state(false);
	let name = $state('');
	let firmName = $state('');
	let rememberMe = $state(false);
	// Optimistic until the API answers, so an older API without the status route keeps sign-up.
	let registrationOpen = $state(true);
	let firstUser = $state(false);

	onMount(async () => {
		try {
			const status = await api.registrationStatus();
			registrationOpen = status.open;
			firstUser = status.first_user;
			if (firstUser) isRegister = true;
			else if (!registrationOpen) isRegister = false;
		} catch {
			// Leave the defaults; the register call itself still enforces policy.
		}
	});

	function parseError(err: unknown): { message: string; type: 'auth' | 'network' | 'server' | 'unknown' } {
		if (err instanceof Error) {
			const msg = err.message.toLowerCase();

			// Network/connection errors
			if (msg.includes('failed to fetch') || msg.includes('networkerror') || msg.includes('network')) {
				return {
					message: m.auth_errorNetwork?.() || 'Unable to connect to server. Please check your internet connection.',
					type: 'network'
				};
			}

			// JSON parsing error (usually means server returned HTML error page)
			if (msg.includes('unexpected token') || msg.includes('json') || msg.includes('<!doctype')) {
				return {
					message: m.auth_errorServer?.() || 'Server configuration error. Please try again later.',
					type: 'server'
				};
			}

			// Authentication errors
			if (msg.includes('invalid') || msg.includes('credentials') || msg.includes('unauthorized')) {
				return {
					message: m.auth_errorInvalidCredentials?.() || 'Invalid email or password. Please try again.',
					type: 'auth'
				};
			}

			// Email already exists
			if (msg.includes('email') && msg.includes('exists')) {
				return {
					message: m.auth_errorEmailExists?.() || 'An account with this email already exists.',
					type: 'auth'
				};
			}

			// Rate limiting
			if (msg.includes('rate') || msg.includes('too many')) {
				return {
					message: m.auth_errorRateLimit?.() || 'Too many attempts. Please wait a moment and try again.',
					type: 'auth'
				};
			}

			// Generic error with original message
			return { message: err.message, type: 'unknown' };
		}

		return {
			message: m.auth_errorUnknown?.() || 'An unexpected error occurred. Please try again.',
			type: 'unknown'
		};
	}

	let passkeyNotice = $state('');
	let canUsePasskey = $derived(passkeysSupported());

	async function signInWithPasskey() {
		error = '';
		passkeyNotice = '';
		isLoading = true;
		try {
			const { ceremony, options } = await api.beginPasskeyLogin();
			const credential = (await navigator.credentials.get({ publicKey: requestOptions(options) })) as PublicKeyCredential | null;
			if (!credential) throw new DOMException('cancelled', 'NotAllowedError');
			await api.finishPasskeyLogin(ceremony, credentialJSON(credential), rememberMe);
			window.location.href = '/dashboard';
		} catch (err) {
			if (passkeyCancelled(err)) {
				passkeyNotice = m.passkeys_cancelled();
			} else {
				error = passkeyErrorMessage(err);
				errorType = 'auth';
			}
		} finally {
			isLoading = false;
		}
	}

	async function handleSubmit(e: Event) {
		e.preventDefault();
		error = '';
		errorType = 'unknown';
		isLoading = true;

		try {
			if (isRegister) {
				if (firstUser) {
					const firm = firmName.trim();
					if (!firm) {
						error = m.auth_firmNameRequired();
						return;
					}
					await api.register(email, password, name, firm);
				} else {
					await api.register(email, password, name);
				}
			}
			await api.login(email, password, rememberMe);
			window.location.href = '/dashboard';
		} catch (err) {
			const parsed = parseError(err);
			error = parsed.message;
			errorType = parsed.type;
		} finally {
			isLoading = false;
		}
	}
</script>

<svelte:head>
	<title>{firstUser ? m.auth_createOwner() : isRegister ? m.auth_register() : m.auth_login()} - Linchpin</title>
</svelte:head>

<div class="login-page public-interface min-h-screen flex items-center justify-center p-(--public-shell-gutter)">
	<Card.Root class="login-card relative mx-auto w-full max-w-md p-(--public-card-padding)">
		<h1>{firstUser ? m.auth_createOwner() : isRegister ? m.auth_register() : m.auth_welcomeBack()}</h1>
		{#if firstUser}
			<p class="subtitle text-muted-foreground mb-6">{m.auth_createOwnerPrompt()}</p>
		{/if}

		{#if showDemoNotice}
			<Alert.Root class="demo-notice mb-4">
				<Alert.Description>{m.auth_demoNotice({ email: DEMO_EMAIL, password: DEMO_PASSWORD })}</Alert.Description>
			</Alert.Root>
		{/if}

		{#if showInvitedNotice}
			<Alert.Root class="invited-notice mb-4">
				<Alert.Description>Invitation accepted. Sign in to continue.</Alert.Description>
			</Alert.Root>
		{/if}

		{#if error}
			<Alert.Root
				variant={errorType === 'network' || errorType === 'server' ? 'warning' : 'destructive'}
				class="flex items-center gap-2"
			>
				<span class="error-icon shrink-0 mt-0.5">
					{#if errorType === 'network'}
						<svg
							xmlns="http://www.w3.org/2000/svg"
							width="18"
							height="18"
							viewBox="0 0 24 24"
							fill="none"
							stroke="currentColor"
							stroke-width="2"
							stroke-linecap="round"
							stroke-linejoin="round"
							><path d="M5 12.55a11 11 0 0 1 14.08 0" /><path
								d="M1.42 9a16 16 0 0 1 21.16 0"
							/><path d="M8.53 16.11a6 6 0 0 1 6.95 0" /><line
								x1="12"
								y1="20"
								x2="12.01"
								y2="20"
							/></svg
						>
					{:else if errorType === 'server'}
						<svg
							xmlns="http://www.w3.org/2000/svg"
							width="18"
							height="18"
							viewBox="0 0 24 24"
							fill="none"
							stroke="currentColor"
							stroke-width="2"
							stroke-linecap="round"
							stroke-linejoin="round"
							><rect x="2" y="2" width="20" height="8" rx="2" ry="2" /><rect
								x="2"
								y="14"
								width="20"
								height="8"
								rx="2"
								ry="2"
							/><line x1="6" y1="6" x2="6.01" y2="6" /><line
								x1="6"
								y1="18"
								x2="6.01"
								y2="18"
							/></svg
						>
					{:else}
						<svg
							xmlns="http://www.w3.org/2000/svg"
							width="18"
							height="18"
							viewBox="0 0 24 24"
							fill="none"
							stroke="currentColor"
							stroke-width="2"
							stroke-linecap="round"
							stroke-linejoin="round"
							><circle cx="12" cy="12" r="10" /><line x1="12" y1="8" x2="12" y2="12" /><line
								x1="12"
								y1="16"
								x2="12.01"
								y2="16"
							/></svg
						>
					{/if}
				</span>
				<span class="error-message text-sm">{error}</span>
			</Alert.Root>
		{/if}

		<form onsubmit={handleSubmit}>
			{#if isRegister}
				<Field.Field class="mb-3">
					<Label for="name">{m.common_name()}</Label>
					<Input type="text" id="name" bind:value={name} required placeholder={m.login_namePlaceholder()} />
				</Field.Field>
			{/if}

			{#if firstUser}
				<Field.Field class="mb-3">
					<Label for="firmName">{m.auth_firmName()}</Label>
					<Input type="text" id="firmName" autocomplete="organization" maxlength={120} bind:value={firmName} required />
				</Field.Field>
			{/if}

			<Field.Field class="mb-3">
				<Label for="email">{m.auth_email()}</Label>
				<Input
					type="email"
					id="email"
					autocomplete="username"
					bind:value={email}
					required
					placeholder={m.login_emailPlaceholder()}
				/>
			</Field.Field>

			<Field.Field class="mb-3">
				<Label for="password">{m.auth_password()}</Label>
				<div class="password-input-wrapper relative">
					<Input
						type={showPassword ? 'text' : 'password'}
						class="pr-12"
						id="password"
						autocomplete={isRegister ? 'new-password' : 'current-password'}
						bind:value={password}
						required
						minlength={isRegister ? 8 : undefined}
						placeholder={isRegister ? m.auth_passwordMinLength() : m.auth_password()}
					/>
					<Button
						variant="ghost"
						type="button"
						class="-translate-y-1/2 password-toggle absolute right-2 top-1/2 border-0 text-muted-foreground p-1 flex items-center justify-center"
						onclick={() => (showPassword = !showPassword)}
						aria-label={showPassword ? 'Hide password' : 'Show password'}
					>
						{#if showPassword}
							<svg
								xmlns="http://www.w3.org/2000/svg"
								width="20"
								height="20"
								viewBox="0 0 24 24"
								fill="none"
								stroke="currentColor"
								stroke-width="2"
								stroke-linecap="round"
								stroke-linejoin="round"
								><path
									d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19m-6.72-1.07a3 3 0 1 1-4.24-4.24"
								/><line x1="1" y1="1" x2="23" y2="23" /></svg
							>
						{:else}
							<svg
								xmlns="http://www.w3.org/2000/svg"
								width="20"
								height="20"
								viewBox="0 0 24 24"
								fill="none"
								stroke="currentColor"
								stroke-width="2"
								stroke-linecap="round"
								stroke-linejoin="round"
								><path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" /><circle
									cx="12"
									cy="12"
									r="3"
								/></svg
							>
						{/if}
					</Button>
				</div>
			</Field.Field>

			{#if !isRegister}
				<Field.Field class="remember-me mt-2 mb-4 mb-3">
					<label
						class="cursor-pointer checkbox-label flex items-center gap-2 text-sm text-muted-foreground"
					>
						<Checkbox aria-label={m.auth_rememberMe()} bind:checked={rememberMe} />
						<span>{m.auth_rememberMe()}</span>
					</label>
				</Field.Field>
			{/if}

			<Button class="w-full" type="submit" disabled={isLoading}>
				{#if isLoading}
					{m.common_loading()}
				{:else if firstUser}
					{m.auth_createOwner()}
				{:else if isRegister}
					{m.auth_register()}
				{:else}
					{m.auth_login()}
				{/if}
			</Button>
		</form>

		{#if !isRegister && !firstUser && canUsePasskey}
			<div class="passkey-login mt-4 space-y-2">
				<Button class="w-full" variant="outline" type="button" disabled={isLoading} onclick={signInWithPasskey}>
					{m.passkeys_signIn()}
				</Button>
				<p class="text-sm text-muted-foreground" role="status" aria-live="polite">{passkeyNotice}</p>
			</div>
		{/if}

		{#if !isRegister && !firstUser}
			<p class="sign-in-help mt-4 text-center text-sm text-muted-foreground">{m.auth_signInHelp()}</p>
		{/if}

		{#if registrationOpen && !firstUser}
		<p class="toggle-mode mt-6 text-center text-muted-foreground">
			{#if isRegister}
				{m.auth_hasAccount()}
				<Button
					variant="ghost"
					class="link-btn border-0 text-primary font-medium"
					type="button"
					onclick={() => (isRegister = false)}
				>
					{m.auth_login()}
				</Button>
			{:else}
				{m.auth_noAccount()}
				<Button
					variant="ghost"
					class="link-btn border-0 text-primary font-medium"
					type="button"
					onclick={() => (isRegister = true)}
				>
					{m.auth_register()}
				</Button>
			{/if}
		</p>
		{/if}
	</Card.Root>
</div>

<style>
	.login-page h1 {
		font-size: var(--public-size-section);
		font-weight: var(--font-weight-bold);
		line-height: var(--public-lh-section);
		letter-spacing: var(--public-tracking-section);
	}

	.login-page .subtitle {
		font-size: var(--public-size-body);
		line-height: var(--public-lh-body);
	}
</style>
