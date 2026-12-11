import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import type { BackupRepositoryStatus, BackupStatus } from '#lib/api.ts';

const mockApi = vi.hoisted(() => ({ getBackupStatus: vi.fn() }));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));
const goto = vi.hoisted(() => vi.fn());
vi.mock('$app/navigation', () => ({ goto }));

import BackupStatusCard from '#lib/components/settings/BackupStatusCard.svelte';
import BackupHealthBanner from '#lib/components/BackupHealthBanner.svelte';
import { BACKUP_GUIDE_URL } from '#lib/backups.ts';
import { instanceOperator } from '#lib/stores/instanceOperator.ts';

const repo = (name: 'local' | 'offsite', extra: Partial<BackupRepositoryStatus> = {}): BackupRepositoryStatus => ({
	name,
	configured: true,
	result: 'ok',
	last_success_at: '2026-12-04T03:00:41Z',
	last_attempt_at: '2026-12-04T03:00:00Z',
	error_code: '',
	...extra
});

const status = (extra: Partial<BackupStatus> = {}): BackupStatus => ({
	state: 'ok',
	last_success_at: '2026-12-04T03:00:41Z',
	last_attempt_at: '2026-12-04T03:00:00Z',
	offsite_configured: true,
	repositories: [repo('local'), repo('offsite')],
	...extra
});

const notConfigured: BackupStatus = {
	state: 'not_configured',
	last_success_at: null,
	last_attempt_at: null,
	offsite_configured: false,
	repositories: []
};

const noOffsite = (extra: Partial<BackupStatus> = {}) =>
	status({
		offsite_configured: false,
		repositories: [repo('local'), repo('offsite', { configured: false, result: 'not_configured', last_success_at: null, last_attempt_at: null })],
		...extra
	});

const failingOffsite = status({
	state: 'failing',
	last_success_at: '2026-12-03T03:00:41Z',
	repositories: [repo('local'), repo('offsite', { result: 'failed', error_code: 'repo_unreachable' })]
});

let store: Map<string, string>;

beforeEach(() => {
	setLocale(baseLocale, { reload: false });
	vi.clearAllMocks();
	store = new Map();
	vi.mocked(localStorage.getItem).mockImplementation((key) => store.get(key) ?? null);
	vi.mocked(localStorage.setItem).mockImplementation((key, value) => void store.set(key, String(value)));
	instanceOperator.set(true);
});
afterEach(() => cleanup());

async function settle() {
	await waitFor(() => expect(mockApi.getBackupStatus).toHaveBeenCalled());
	// Let the loaded status reach the component before asserting it renders nothing.
	await new Promise((resolve) => setTimeout(resolve, 20));
	await tick();
}

describe('BackupStatusCard', () => {
	it('does not request backup status for non-operators', async () => {
		instanceOperator.set(false);
		render(BackupStatusCard);
		await tick();
		expect(mockApi.getBackupStatus).not.toHaveBeenCalled();
	});

	it('shows healthy backups with both copies', async () => {
		mockApi.getBackupStatus.mockResolvedValue(status());
		render(BackupStatusCard);
		expect(await screen.findByText('Backups are working')).toBeVisible();
		expect(screen.getByRole('heading', { name: 'Backups' })).toBeVisible();
		expect(screen.getByText(/^Last full backup: /)).toBeVisible();
		expect(screen.getByText(/^Last attempt: /)).toBeVisible();
		expect(screen.getByText('Copy on this server:')).toBeVisible();
		expect(screen.getByText('Off-site copy:')).toBeVisible();
		expect(screen.queryByTestId('backup-offsite-notice')).toBeNull();
	});

	it('explains a stale backup in plain words', async () => {
		mockApi.getBackupStatus.mockResolvedValue(status({ state: 'stale', last_success_at: null }));
		render(BackupStatusCard);
		expect(await screen.findByText('Backups have not finished recently')).toBeVisible();
		expect(screen.getByText('Last full backup: none yet')).toBeVisible();
		expect(screen.getByText(/A backup should finish every night/)).toBeVisible();
	});

	it('names the failing copy and the reason without technical detail', async () => {
		mockApi.getBackupStatus.mockResolvedValue(failingOffsite);
		const { container } = render(BackupStatusCard);
		expect(await screen.findByText('The latest backup failed')).toBeVisible();
		expect(screen.getByText(/Recent work may not be backed up/)).toBeVisible();
		const offsite = container.querySelector('[data-repository="offsite"]');
		expect(offsite).toHaveTextContent('Failed');
		expect(offsite).toHaveTextContent('The backup storage could not be reached.');
		expect(container.querySelector('[data-repository="local"]')).toHaveTextContent('Working');
		expect(container).not.toHaveTextContent('repo_unreachable');
	});

	it('suggests an off-site copy and links to the guide', async () => {
		mockApi.getBackupStatus.mockResolvedValue(noOffsite());
		render(BackupStatusCard);
		expect(await screen.findByTestId('backup-offsite-notice')).toHaveTextContent('kept only on this server');
		const link = screen.getByRole('link', { name: 'How to keep a copy somewhere else' });
		expect(link).toHaveAttribute('href', BACKUP_GUIDE_URL);
		expect(BACKUP_GUIDE_URL).toContain('SELF_HOSTING.md#backups');
		expect(screen.getByText('Off-site copy:').parentElement).toHaveTextContent('Not set up');
	});

	it('renders nothing when the install does not report backups', async () => {
		mockApi.getBackupStatus.mockResolvedValue(notConfigured);
		const { container } = render(BackupStatusCard);
		await settle();
		expect(container.querySelector('section')).toBeNull();
	});

	it('renders nothing when the status cannot be loaded', async () => {
		mockApi.getBackupStatus.mockRejectedValue(new Error('Insufficient permissions'));
		const { container } = render(BackupStatusCard);
		await settle();
		expect(container.querySelector('section')).toBeNull();
	});
});

describe('BackupHealthBanner', () => {
	it('does not request backup status for non-operators', async () => {
		instanceOperator.set(false);
		render(BackupHealthBanner, { tenantId: 't-1' });
		await tick();
		expect(mockApi.getBackupStatus).not.toHaveBeenCalled();
	});

	it('warns about failing backups and links to the status', async () => {
		mockApi.getBackupStatus.mockResolvedValue(failingOffsite);
		render(BackupHealthBanner, { tenantId: 't-1' });
		expect(await screen.findByText('The latest backup failed. Recent work may not be backed up.')).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'See backup status' }));
		expect(goto).toHaveBeenCalledWith('/settings?tenant=t-1#backup-status');
	});

	it('warns about stale backups', async () => {
		mockApi.getBackupStatus.mockResolvedValue(status({ state: 'stale' }));
		render(BackupHealthBanner, { tenantId: 't-1' });
		expect(await screen.findByText('Backups have not finished in over a day.')).toBeVisible();
	});

	it('stays dismissed until a later attempt changes the notice', async () => {
		mockApi.getBackupStatus.mockResolvedValue(failingOffsite);
		const first = render(BackupHealthBanner, { tenantId: 't-1' });
		await screen.findByText(/The latest backup failed/);
		await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
		expect(screen.queryByTestId('backup-health-banner')).toBeNull();
		first.unmount();

		render(BackupHealthBanner, { tenantId: 't-1' });
		await settle();
		expect(screen.queryByTestId('backup-health-banner')).toBeNull();
		cleanup();

		mockApi.getBackupStatus.mockResolvedValue({ ...failingOffsite, last_attempt_at: '2026-12-05T03:00:00Z' });
		render(BackupHealthBanner, { tenantId: 't-1' });
		expect(await screen.findByText(/The latest backup failed/)).toBeVisible();
	});

	it('shows a softer, dismissible notice when there is no off-site copy', async () => {
		const open = vi.spyOn(window, 'open').mockReturnValue(null);
		mockApi.getBackupStatus.mockResolvedValue(noOffsite());
		render(BackupHealthBanner, { tenantId: 't-1' });
		expect(await screen.findByText(/kept only on this server/)).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'How to keep a copy somewhere else' }));
		expect(open).toHaveBeenCalledWith(BACKUP_GUIDE_URL, '_blank', 'noopener,noreferrer');
		await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
		expect(screen.queryByTestId('backup-health-banner')).toBeNull();
		expect(store.get('backup-notice-dismissed')).toBe('offsite');
		open.mockRestore();
	});

	it.each([
		['healthy backups', status()],
		['an install without backup reporting', notConfigured]
	])('shows nothing for %s', async (_name, loaded) => {
		mockApi.getBackupStatus.mockResolvedValue(loaded);
		render(BackupHealthBanner, { tenantId: 't-1' });
		await settle();
		expect(screen.queryByTestId('backup-health-banner')).toBeNull();
	});

	it('shows nothing when the status request fails', async () => {
		mockApi.getBackupStatus.mockRejectedValue(new Error('Insufficient permissions'));
		render(BackupHealthBanner, { tenantId: 't-1' });
		await settle();
		expect(screen.queryByTestId('backup-health-banner')).toBeNull();
	});
});
