<script lang="ts">
	/**
	 * Tells instance operators when backups are stale or failing, and, more softly, when there is no
	 * off-site copy. Each notice can be dismissed; a new failure or a later attempt shows it again.
	 * Shows nothing on installs that do not report backups.
	 */
	import { goto } from '$app/navigation';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { api, type BackupStatus } from '#lib/api.ts';
	import { BACKUP_GUIDE_URL, backupsReported } from '#lib/backups.ts';
	import { instanceOperator } from '#lib/stores/instanceOperator.ts';
	import * as m from '#lib/paraglide/messages.js';

	let { tenantId }: { tenantId: string } = $props();

	const DISMISSED_KEY = 'backup-notice-dismissed';

	let status = $state<BackupStatus | null>(null);
	let dismissed = $state(readDismissed());

	$effect(() => {
		if (!$instanceOperator) {
			status = null;
			return;
		}
		let current = true;
		Promise.resolve()
			.then(() => api.getBackupStatus())
			.then((loaded) => {
				if (current) status = loaded;
			})
			.catch(() => {
				if (current) status = null;
			});
		return () => {
			current = false;
		};
	});

	/** Identifies the notice on screen, so dismissing it does not hide a different one later. */
	function noticeKey(s: BackupStatus | null): string {
		if (!backupsReported(s)) return '';
		if (s.state === 'stale' || s.state === 'failing') return `${s.state}:${s.last_attempt_at ?? ''}:${s.last_success_at ?? ''}`;
		if (!s.offsite_configured) return 'offsite';
		return '';
	}

	let key = $derived(noticeKey(status));

	function readDismissed(): string {
		try {
			return localStorage.getItem(DISMISSED_KEY) ?? '';
		} catch {
			return '';
		}
	}

	function dismiss() {
		dismissed = key;
		try {
			localStorage.setItem(DISMISSED_KEY, key);
		} catch {
			// Storage unavailable: the notice stays hidden for this page only.
		}
	}
</script>

{#if key && key !== dismissed && status}
	<div class="container" data-testid="backup-health-banner">
		{#if status.state === 'failing' || status.state === 'stale'}
			<ErrorAlert
				type={status.state === 'failing' ? 'error' : 'warning'}
				message={status.state === 'failing' ? m.backup_bannerFailing() : m.backup_bannerStale()}
				onDismiss={dismiss}
				action={{
					label: m.backup_bannerDetails(),
					onClick: () => void goto(`/settings?tenant=${encodeURIComponent(tenantId)}#backup-status`)
				}}
			/>
		{:else}
			<ErrorAlert
				type="info"
				message={m.backup_offsiteMissing()}
				onDismiss={dismiss}
				action={{
					label: m.backup_offsiteGuide(),
					onClick: () => void window.open(BACKUP_GUIDE_URL, '_blank', 'noopener,noreferrer')
				}}
			/>
		{/if}
	</div>
{/if}
