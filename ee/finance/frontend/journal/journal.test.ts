import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '$app/state';

const { financeMock } = vi.hoisted(() => ({
	financeMock: {
		listJournalEntries: vi.fn(),
		listAccounts: vi.fn(),
		postJournalEntry: vi.fn(),
		voidJournalEntry: vi.fn(),
		createJournalEntry: vi.fn()
	}
}));

vi.mock('../api.ts', () => ({ financeApi: financeMock }));

import JournalPage from './+page.svelte';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';

const draftEntry = {
	id: 'e1',
	entry_number: 'JE-1',
	entry_date: '2026-12-01T00:00:00Z',
	description: 'Rent',
	status: 'DRAFT',
	requires_evidence: false,
	lines: []
};

describe('Finance journal page', () => {
	beforeEach(() => {
		page.url = new URL('http://localhost/finance/journal?tenant=t1');
		tenantRole.set('accountant');
		writableModules.set(new Set(['finance']));
		financeMock.listJournalEntries.mockResolvedValue([draftEntry]);
		financeMock.listAccounts.mockResolvedValue([]);
		financeMock.postJournalEntry.mockResolvedValue({ ...draftEntry, status: 'POSTED' });
	});
	afterEach(() => {
		cleanup();
		vi.clearAllMocks();
	});

	it('requires a reason before posting an entry', async () => {
		tenantRole.set('admin');
		render(JournalPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Post JE-1' }));

		expect(financeMock.postJournalEntry).not.toHaveBeenCalled();
		expect(screen.getByText('A reason is required to post this entry.')).toBeVisible();
	});

	it('posts with the entered reason', async () => {
		tenantRole.set('admin');
		render(JournalPage);
		await fireEvent.input(await screen.findByLabelText('Reason'), { target: { value: 'Approved by partner' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Post JE-1' }));

		expect(financeMock.postJournalEntry).toHaveBeenCalledWith('t1', 'e1', 'Approved by partner');
	});

	it('shows a server refusal as written instead of swallowing it', async () => {
		tenantRole.set('admin');
		financeMock.postJournalEntry.mockRejectedValue(
			Object.assign(new Error('accounting period is closed'), { status: 409 })
		);
		render(JournalPage);
		await fireEvent.input(await screen.findByLabelText('Reason'), { target: { value: 'Late' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Post JE-1' }));

		expect(await screen.findByText('accounting period is closed')).toBeVisible();
	});

	it('tells an accountant that posting needs an owner or admin', async () => {
		render(JournalPage);

		expect(await screen.findByText(/Only an owner or admin can post/)).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Post JE-1' })).toBeNull();
		expect(screen.getByRole('button', { name: 'Save entry' })).toBeVisible();
	});

	it('hides write controls when the receipt is expired (readable, not writable)', async () => {
		writableModules.set(new Set());
		render(JournalPage);

		expect(await screen.findByText('JE-1')).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Post JE-1' })).toBeNull();
		expect(screen.queryByLabelText('Reason')).toBeNull();
	});

	it('hides write controls when the role is not yet known (fails closed)', async () => {
		tenantRole.set(null);
		render(JournalPage);

		expect(await screen.findByText('JE-1')).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Post JE-1' })).toBeNull();
	});

	it('drops a late response from the previous tenant on the same mounted page', async () => {
		let resolveOld!: (v: unknown) => void;
		financeMock.listJournalEntries
			.mockImplementationOnce(() => new Promise((r) => (resolveOld = r)))
			.mockResolvedValueOnce([{ ...draftEntry, id: 'n1', entry_number: 'JE-NEW' }]);
		render(JournalPage);
		// Tenant switches on the same mounted page while t1's request is still pending.
		page.url = new URL('http://localhost/finance/journal?tenant=t2');
		expect(await screen.findByText('JE-NEW')).toBeVisible();
		resolveOld([{ ...draftEntry, id: 'old', entry_number: 'JE-OLD' }]);
		await new Promise((r) => setTimeout(r, 20));

		expect(screen.queryByText('JE-OLD')).toBeNull();
		expect(screen.getByText('JE-NEW')).toBeVisible();
	});

	it('clears a half-typed draft when the tenant changes on the same page', async () => {
		render(JournalPage);
		await screen.findByText('JE-1');
		await fireEvent.input(screen.getByLabelText('Description'), { target: { value: 'tenant A rent' } });
		page.url = new URL('http://localhost/finance/journal?tenant=t2');

		await waitFor(() => expect(screen.getByLabelText('Description')).toHaveValue(''));
	});

	it('shows an invalid amount as a form error instead of throwing', async () => {
		render(JournalPage);
		await screen.findByText('JE-1');
		await fireEvent.input(document.getElementById('line-debit-0') as HTMLInputElement, { target: { value: 'abc' } });
		// Submit the form directly: jsdom's constraint validation blocks a click-submit while required fields are empty.
		await fireEvent.submit(screen.getByRole('button', { name: 'Save entry' }).closest('form') as HTMLFormElement);

		expect(await screen.findByText('Amounts must be plain non-negative numbers, such as 100 or 12.50.')).toBeVisible();
	});

	it('loads once per tenant without re-triggering itself (no effect loop)', async () => {
		render(JournalPage);
		expect(await screen.findByText('JE-1')).toBeVisible();
		await new Promise((r) => setTimeout(r, 20));

		expect(financeMock.listJournalEntries).toHaveBeenCalledTimes(1);
		expect(financeMock.listAccounts).toHaveBeenCalledTimes(1);
	});
});
