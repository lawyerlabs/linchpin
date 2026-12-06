import type { BackupRepositoryStatus, BackupStatus } from '#lib/api.ts';
import * as m from '#lib/paraglide/messages.js';

/** The Backups section of the self-hosting guide, which explains off-site copies. */
export const BACKUP_GUIDE_URL = 'https://github.com/lawyerlabs/linchpin/blob/main/docs/SELF_HOSTING.md#backups';

/** True when there is something to tell an owner: hosted and dev installs report `not_configured`. */
export function backupsReported(status: BackupStatus | null | undefined): status is BackupStatus {
	return !!status && status.state !== 'not_configured';
}

export function backupTitle(status: BackupStatus): string {
	switch (status.state) {
		case 'failing':
			return m.backup_failingTitle();
		case 'stale':
			return m.backup_staleTitle();
		default:
			return m.backup_okTitle();
	}
}

export function formatBackupTime(value: string | null): string {
	if (!value) return m.backup_never();
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return m.backup_never();
	return date.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

export function repositoryLabel(repo: BackupRepositoryStatus): string {
	return repo.name === 'offsite' ? m.backup_repoOffsite() : m.backup_repoLocal();
}

export function repositoryResult(repo: BackupRepositoryStatus): string {
	if (!repo.configured) return m.backup_resultNotConfigured();
	switch (repo.result) {
		case 'ok':
			return m.backup_resultOk();
		case 'failed':
			return m.backup_resultFailed();
		case 'running':
			return m.backup_resultRunning();
		default:
			return m.backup_resultNotConfigured();
	}
}

/** A plain-language reason for a failed repository, from its error code. */
export function repositoryProblem(repo: BackupRepositoryStatus): string {
	if (!repo.configured || repo.result !== 'failed') return '';
	switch (repo.error_code) {
		case 'dump_failed':
			return m.backup_errorDumpFailed();
		case 'repo_locked':
			return m.backup_errorRepoLocked();
		case 'repo_unreachable':
			return m.backup_errorRepoUnreachable();
		case 'auth_failed':
			return m.backup_errorAuthFailed();
		case 'backup_failed':
			return m.backup_errorBackupFailed();
		case 'prune_failed':
			return m.backup_errorPruneFailed();
		default:
			return m.backup_errorUnknown();
	}
}
