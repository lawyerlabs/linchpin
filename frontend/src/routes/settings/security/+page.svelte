<script lang="ts">
	import PersonalPasskeys from '#lib/components/settings/PersonalPasskeys.svelte';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { api } from '#lib/api.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import * as m from '#lib/paraglide/messages.js';
import { confirmAction } from '#lib/stores/confirm.svelte.ts';

	let revokeError = $state('');
	let revoked = $state('');
	let revoking = $state(false);

	async function revokeSessions() {
		if (!(await confirmAction({ title: m.security_revokeAll(), body: m.security_revokeConfirm(), confirmLabel: m.security_revokeAll(), destructive: true }))) return;
		revoking = true;
		revokeError = '';
		revoked = '';
		try {
			await api.revokeAllSessions();
			revoked = m.security_revoked();
		} catch (err) {
			revokeError = parseApiError(err);
		} finally {
			revoking = false;
		}
	}
</script>

<svelte:head>
	<title>{m.settings_security()} - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="content">
	<SettingsPageHeader scope="personal" title={m.settings_security()} description={m.security_personalOnly()} />

	<PersonalPasskeys />

	<Card.Root class="space-y-4 p-4 md:p-6">
		<section aria-labelledby="sessions-heading" class="space-y-2">
			<h2 id="sessions-heading" class="text-lg font-semibold">{m.security_sessionsHeading()}</h2>
			<p class="text-sm text-muted-foreground">{m.security_sessionsIntro()}</p>
		</section>
		<ErrorAlert message={revokeError} dismissible onDismiss={() => (revokeError = '')} />
		<ErrorAlert message={revoked} type="success" dismissible onDismiss={() => (revoked = '')} />
		<div class="border-t pt-4">
			<Button variant="outline" class="max-md:min-h-11" disabled={revoking} onclick={revokeSessions}>{m.security_revokeAll()}</Button>
		</div>
	</Card.Root>

	<Card.Root class="space-y-4 p-4 md:p-6">
		<section aria-labelledby="recovery-heading" class="space-y-2">
			<h2 id="recovery-heading" class="text-lg font-semibold">{m.security_recoveryHeading()}</h2>
			<ol class="list-decimal space-y-1 pl-6 text-sm">
				<li>{m.security_recoveryRemove()}</li>
				<li>{m.security_recoverySessions()}</li>
				<li>{m.security_recoveryPassword()}</li>
			</ol>
			<p class="text-sm text-muted-foreground">{m.security_recoveryReset()}</p>
		</section>
	</Card.Root>
</SettingsPageFrame>
