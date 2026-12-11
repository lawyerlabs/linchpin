<script lang="ts">
	/**
	 * Backup health for instance operators of a self-hosted install. Renders nothing when the
	 * install does not report backups, or when the status can't be loaded.
	 */
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import { api, type BackupStatus } from '#lib/api.ts';
	import {
		BACKUP_GUIDE_URL,
		backupTitle,
		backupsReported,
		formatBackupTime,
		repositoryLabel,
		repositoryProblem,
		repositoryResult
	} from '#lib/backups.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { instanceOperator } from '#lib/stores/instanceOperator.ts';

	let status = $state<BackupStatus | null>(null);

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

	const icons = { ok: CircleCheck, stale: TriangleAlert, failing: CircleAlert, not_configured: CircleCheck };
	const tones = { ok: 'text-success', stale: 'text-warning', failing: 'text-destructive', not_configured: '' };
</script>

{#if backupsReported(status)}
	{@const Icon = icons[status.state]}
	<section
		id="backup-status"
		class="mb-4 rounded-xl border bg-card p-4"
		aria-labelledby="backup-status-title"
		data-state={status.state}
	>
		<h2 id="backup-status-title">{m.backup_cardTitle()}</h2>
		<p class="flex items-center gap-2 font-medium {tones[status.state]}">
			<Icon class="size-4 shrink-0" aria-hidden="true" />
			<span>{backupTitle(status)}</span>
		</p>
		<p>{m.backup_lastSuccess({ time: formatBackupTime(status.last_success_at) })}</p>
		<p class="text-muted-foreground text-sm">
			{m.backup_lastAttempt({ time: formatBackupTime(status.last_attempt_at) })}
		</p>
		{#if status.state === 'failing'}
			<p>{m.backup_failingHelp()}</p>
		{:else if status.state === 'stale'}
			<p>{m.backup_staleHelp()}</p>
		{/if}

		{#if status.repositories.length > 0}
			<ul class="mt-2 grid gap-1 text-sm">
				{#each status.repositories as repo (repo.name)}
					<li data-repository={repo.name}>
						<span class="font-medium">{repositoryLabel(repo)}:</span>
						{repositoryResult(repo)}
						{#if repositoryProblem(repo)}<span class="text-muted-foreground">{repositoryProblem(repo)}</span>{/if}
					</li>
				{/each}
			</ul>
		{/if}

		{#if !status.offsite_configured}
			<p class="mt-3 rounded-lg border border-info/30 bg-info/10 p-2 text-sm text-info" data-testid="backup-offsite-notice">
				{m.backup_offsiteMissing()}
				<a href={BACKUP_GUIDE_URL} target="_blank" rel="noopener noreferrer" class="underline">{m.backup_offsiteGuide()}</a>
			</p>
		{/if}
	</section>
{/if}
