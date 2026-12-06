<script lang="ts">
  import { Button } from "#lib/components/ui/button/index.js";
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import * as m from '#lib/paraglide/messages.js';

	function handleGoHome() {
		goto('/');
	}

	function handleGoBack() {
		history.back();
	}

	function handleRetry() {
		location.reload();
	}

	$effect(() => {
		// Log error for debugging (in dev mode)
		if (import.meta.env.DEV && page.error) {
			console.error('Page error:', page.error);
		}
	});
</script>

<svelte:head>
	<title>{m.errors_loadFailed()} - Linchpin</title>
</svelte:head>

<div class="error-container min-h-screen flex items-center justify-center p-8 bg-muted">
	<div
		class="rounded-xl border bg-card p-6 error-card max-w-[400px] w-full text-center p-10 rounded-lg"
	>
		<div class="error-icon text-muted-foreground mb-6 flex justify-center">
			{#if page.status === 404}
				<svg
					xmlns="http://www.w3.org/2000/svg"
					viewBox="0 0 24 24"
					fill="none"
					stroke="currentColor"
					stroke-width="2"
					width="64"
					height="64"
				>
					<circle cx="11" cy="11" r="8" />
					<path d="m21 21-4.35-4.35" />
					<path d="M8 8l6 6" />
					<path d="M14 8l-6 6" />
				</svg>
			{:else if page.status === 403}
				<svg
					xmlns="http://www.w3.org/2000/svg"
					viewBox="0 0 24 24"
					fill="none"
					stroke="currentColor"
					stroke-width="2"
					width="64"
					height="64"
				>
					<rect width="18" height="11" x="3" y="11" rx="2" ry="2" />
					<path d="M7 11V7a5 5 0 0 1 10 0v4" />
					<circle cx="12" cy="16" r="1" />
				</svg>
			{:else}
				<svg
					xmlns="http://www.w3.org/2000/svg"
					viewBox="0 0 24 24"
					fill="none"
					stroke="currentColor"
					stroke-width="2"
					width="64"
					height="64"
				>
					<circle cx="12" cy="12" r="10" />
					<path d="M12 8v4" />
					<path d="M12 16h.01" />
				</svg>
			{/if}
		</div>

		<h1 class="text-4xl error-status font-bold text-foreground">{page.status}</h1>

		<p class="error-message text-muted-foreground text-base">
			{#if page.status === 404}
				{m.errors_notFound()}
			{:else if page.status === 403}
				{m.errors_accessDenied()}
			{:else if page.status === 401}
				{m.errors_sessionExpired()}
			{:else}
				{page.error?.message || m.errors_loadFailed()}
			{/if}
		</p>

		<div class="error-actions flex gap-3 justify-center flex-wrap">
			{#if page.status === 401}
				<Button href="/login">
					{m.auth_login()}
				</Button>
			{:else}
				<Button variant="outline" onclick={handleGoBack}>
					{m.common_back()}
				</Button>
				<Button onclick={handleRetry}>
					{m.common_retry()}
				</Button>
			{/if}
		</div>

		<div class="error-home mt-6">
			<Button variant="ghost" class="link-btn border-0 text-sm" onclick={handleGoHome}>
				{m.common_goHome()}
			</Button>
		</div>
	</div>
</div>
