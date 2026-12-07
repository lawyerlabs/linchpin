<script lang="ts">
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, type UserInvitation } from '#lib/api.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';

	let token = $derived(page.url.searchParams.get('token') || '');
	let invitation = $state<UserInvitation | null>(null);
	let loadError = $state('');
	let isLoading = $state(true);
	let isSubmitting = $state(false);
	let formError = $state('');
	let name = $state('');
	let password = $state('');
	let confirmPassword = $state('');

	onMount(async () => {
		if (!token) {
			loadError = 'This invitation link is missing its token.';
			isLoading = false;
			return;
		}
		try {
			invitation = await api.getInvitation(token);
		} catch (err) {
			loadError = parseApiError(err);
		} finally {
			isLoading = false;
		}
	});

	async function handleSubmit(e: Event) {
		e.preventDefault();
		formError = '';
		if (password !== confirmPassword) {
			formError = 'Passwords do not match.';
			return;
		}
		isSubmitting = true;
		try {
			await api.acceptInvitation({
				token,
				name: name.trim() || undefined,
				password: password || undefined
			});
			const tid = invitation?.tenant_id;
			window.location.href = `/login?invited=1${tid ? `&tenant=${tid}` : ''}`;
		} catch (err) {
			formError = parseApiError(err);
		} finally {
			isSubmitting = false;
		}
	}
</script>

<svelte:head>
	<title>Accept invitation - Linchpin</title>
</svelte:head>

<div class="invite-page public-interface min-h-screen flex items-center justify-center p-(--public-shell-gutter)">
	<Card.Root class="invite-card relative mx-auto w-full max-w-md p-(--public-card-padding)">
		<h1>Join your team</h1>

		{#if isLoading}
			<p class="text-muted-foreground">Loading invitation…</p>
		{:else if loadError}
			<Alert.Root variant="destructive" role="alert">
				<Alert.Description>{loadError}</Alert.Description>
			</Alert.Root>
			<p class="mt-6 text-center text-muted-foreground">
				<a href="/login" class="text-primary font-medium">Go to sign in</a>
			</p>
		{:else if invitation}
			<p class="subtitle text-muted-foreground mb-6">
				You're invited to join <strong>{invitation.tenant_name || 'this firm'}</strong> as
				<strong>{invitation.role}</strong> with the email <strong>{invitation.email}</strong>.
			</p>

			{#if formError}
				<Alert.Root variant="destructive" role="alert" class="mb-4">
					<Alert.Description>{formError}</Alert.Description>
				</Alert.Root>
			{/if}

			<form onsubmit={handleSubmit}>
				<Field.Field class="mb-3">
					<Label for="invite-name">Name</Label>
					<Input id="invite-name" type="text" autocomplete="name" bind:value={name} placeholder="Your name" />
				</Field.Field>

				<Field.Field class="mb-3">
					<Label for="invite-password">Password</Label>
					<Input
						id="invite-password"
						type="password"
						autocomplete="new-password"
						bind:value={password}
						minlength={8}
						placeholder="At least 8 characters"
					/>
				</Field.Field>

				<Field.Field class="mb-4">
					<Label for="invite-confirm">Confirm password</Label>
					<Input
						id="invite-confirm"
						type="password"
						autocomplete="new-password"
						bind:value={confirmPassword}
						minlength={8}
					/>
				</Field.Field>

				<p class="text-sm text-muted-foreground mb-4">
					Already have a Linchpin account? Leave these blank and accept, then sign in.
				</p>

				<Button class="w-full" type="submit" disabled={isSubmitting}>
					{isSubmitting ? 'Accepting…' : 'Accept invitation'}
				</Button>
			</form>
		{/if}
	</Card.Root>
</div>

<style>
	.invite-page h1 {
		font-size: var(--public-size-section);
		font-weight: var(--font-weight-bold);
		line-height: var(--public-lh-section);
		letter-spacing: var(--public-tracking-section);
	}

	.invite-page .subtitle {
		font-size: var(--public-size-body);
		line-height: var(--public-lh-body);
	}
</style>
