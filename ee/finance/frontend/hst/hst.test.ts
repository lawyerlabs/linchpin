import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { page } from '$app/state';
import { HttpError } from '#lib/errors.ts';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';
import HSTPage from './+page.svelte';
import type { Workpaper } from './api.ts';

const mocks = vi.hoisted(() => ({
	hstApi: {
		actor: vi.fn(),
		list: vi.fn(),
		get: vi.fn(),
		prepare: vi.fn(),
		approve: vi.fn(),
		export: vi.fn()
	},
	saveBlob: vi.fn()
}));
vi.mock('./api.ts', () => ({ hstApi: mocks.hstApi }));
vi.mock('#lib/utils/saveBlob.ts', () => ({ saveBlob: mocks.saveBlob }));

const draft: Workpaper = {
	id: 'workpaper-a',
	period_start: '2026-01-01',
	period_end: '2026-03-31',
	version: 1,
	status: 'draft',
	method: 'regular',
	prepared_by: 'preparer',
	prepared_at: '2026-04-04T12:00:00Z',
	flags: [],
	lines: { '101': '2500.25', '115': '325.03' },
	sources: [],
	adjustments: []
};
const approved: Workpaper = {
	...draft,
	status: 'approved',
	reviewed_at: '2026-04-04T13:00:00Z',
	review_note: 'Agrees to trial balance'
};
const reviewLabel = 'Review 2026-03-31, version 1';

function deferred<T>() {
	let resolve!: (value: T) => void;
	const promise = new Promise<T>((done) => (resolve = done));
	return { promise, resolve };
}

async function openDraft() {
	const view = render(HSTPage);
	await fireEvent.click(await screen.findByRole('button', { name: reviewLabel }));
	await screen.findByRole('heading', { name: /2026-01-01 to 2026-03-31/ });
	return view;
}

describe('GST/HST workpapers', () => {
	beforeEach(() => {
		page.url = new URL('http://localhost/finance/hst?tenant=t1');
		tenantRole.set('owner');
		writableModules.set(new Set(['finance']));
		mocks.hstApi.actor.mockResolvedValue({ id: 'reviewer' });
		mocks.hstApi.list.mockResolvedValue([draft]);
		mocks.hstApi.get.mockResolvedValue(draft);
		mocks.hstApi.prepare.mockResolvedValue(draft);
		mocks.hstApi.approve.mockResolvedValue(approved);
		mocks.hstApi.export.mockResolvedValue(new Blob(['workpaper'], { type: 'text/csv' }));
	});
	afterEach(() => {
		cleanup();
		vi.resetAllMocks();
	});

	it('prepares a regular-method snapshot with a dated period and a documented adjustment', async () => {
		tenantRole.set('accountant');
		render(HSTPage);
		const form = within(screen.getByRole('form', { name: 'Prepare a workpaper' }));
		await fireEvent.input(form.getByLabelText('Period start'), { target: { value: '2026-01-01' } });
		await fireEvent.input(form.getByLabelText('Period end'), { target: { value: '2026-03-31' } });
		await fireEvent.click(form.getByRole('button', { name: 'Add adjustment' }));
		await fireEvent.change(form.getByLabelText('Return line'), { target: { value: '107' } });
		await fireEvent.input(form.getByLabelText('Amount'), { target: { value: '41.20' } });
		await fireEvent.input(form.getByLabelText('Reason'), { target: { value: 'ITC correction' } });
		await fireEvent.input(form.getByLabelText('Evidence reference'), { target: { value: 'receipt-24' } });
		const submit = form.getByRole('button', { name: 'Prepare workpaper' });
		expect(submit).toBeEnabled();
		await fireEvent.click(submit);
		expect(mocks.hstApi.prepare).toHaveBeenCalledWith('t1', {
			period_start: '2026-01-01', period_end: '2026-03-31', method: 'regular',
			adjustments: [{ line: '107', amount: '41.20', reason: 'ITC correction', evidence_reference: 'receipt-24' }],
			non_tax_reviews: [], settlement_reviews: []
		});
		expect(await screen.findByText('2500.25')).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Approve workpaper' })).not.toBeInTheDocument();
	});

	it('requires a review note and exports the approved snapshot using its firm and version', async () => {
		await openDraft();
		const approve = await screen.findByRole('button', { name: 'Approve workpaper' });
		expect(approve).toBeDisabled();
		await fireEvent.input(screen.getByLabelText('Approval note'), { target: { value: ' Agrees to trial balance ' } });
		await fireEvent.click(approve);
		expect(mocks.hstApi.approve).toHaveBeenCalledWith('t1', draft.id, 'Agrees to trial balance');
		expect(await screen.findByText('Agrees to trial balance')).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Export CSV' }));
		expect(mocks.hstApi.export).toHaveBeenCalledWith('t1', draft.id);
		await waitFor(() => expect(mocks.saveBlob).toHaveBeenCalledWith(expect.any(Blob), 'hst-2026-01-01-2026-03-31-v1.csv'));
	});

	it('retains read and export access when write access is unavailable', async () => {
		writableModules.set(new Set());
		await openDraft();
		expect(screen.queryByRole('form', { name: 'Prepare a workpaper' })).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Approve workpaper' })).not.toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Export draft CSV' })).toBeEnabled();
	});

	it('requires an independent approver even for an owner', async () => {
		mocks.hstApi.actor.mockResolvedValue({ id: draft.prepared_by });
		await openDraft();
		expect(await screen.findByText('Another owner or administrator must approve this workpaper.')).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Approve workpaper' })).not.toBeInTheDocument();
	});

	it('uses the server-provided settlement digest for a new version while unresolved flags block approval', async () => {
		const source = {
			source_id: 'settlement', source_type: 'BANK_TRANSACTION', journal_entry_id: 'journal-12', journal_line_id: 'line-12',
			entry_number: 'JE-12', entry_date: '2026-02-15', account_code: '2200', tax_code: '', currency: 'CAD',
			debit: '25', credit: '0', contribution: '0', settlement_review_digest: 'abc123'
		};
		mocks.hstApi.get.mockResolvedValue({ ...draft, sources: [source], flags: ['Review this settlement'] });
		await openDraft();
		expect(screen.getByText('Review this settlement')).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Approve workpaper' })).not.toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Review journal JE-12' }));
		const review = within(screen.getByRole('group', { name: 'JE-12 · Settlement review' }));
		await fireEvent.input(review.getByLabelText('Reason'), { target: { value: 'Offsets prior HST liability' } });
		await fireEvent.input(review.getByLabelText('Evidence reference'), { target: { value: 'CRA-12' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Prepare workpaper' }));
		expect(mocks.hstApi.prepare).toHaveBeenCalledWith('t1', expect.objectContaining({
			settlement_reviews: [{ journal_entry_id: 'journal-12', source_digest: 'abc123', reason: 'Offsets prior HST liability', evidence_reference: 'CRA-12' }],
			non_tax_reviews: []
		}));
	});

	it('discards a late CSV download after switching firms', async () => {
		const exportRequest = deferred<Blob>();
		mocks.hstApi.export.mockReturnValue(exportRequest.promise);
		mocks.hstApi.list.mockImplementation(async (firm) => firm === 't1' ? [draft] : []);
		await openDraft();
		await fireEvent.click(screen.getByRole('button', { name: 'Export draft CSV' }));
		page.url = new URL('http://localhost/finance/hst?tenant=t2');
		await screen.findByText('No workpapers yet.');
		exportRequest.resolve(new Blob(['private data']));
		await exportRequest.promise;
		expect(mocks.saveBlob).not.toHaveBeenCalled();
		expect(screen.queryByText('2500.25')).not.toBeInTheDocument();
	});

	it('drops an authorized snapshot after refocus finds it is no longer visible', async () => {
		await openDraft();
		mocks.hstApi.list.mockResolvedValue([]);
		await fireEvent(window, new Event('focus'));
		await screen.findByText('No workpapers yet.');
		expect(screen.queryByText('2500.25')).not.toBeInTheDocument();
	});

	it('does not download after leaving the HST page in the same firm', async () => {
		const exportRequest = deferred<Blob>();
		mocks.hstApi.export.mockReturnValue(exportRequest.promise);
		const view = await openDraft();
		await fireEvent.click(screen.getByRole('button', { name: 'Export draft CSV' }));
		view.unmount();
		exportRequest.resolve(new Blob(['private data']));
		await exportRequest.promise;
		expect(mocks.saveBlob).not.toHaveBeenCalled();
	});

	it('clears a snapshot if the backend refuses its export after visibility changes', async () => {
		mocks.hstApi.export.mockRejectedValue(new HttpError('Report unavailable for your access level', 403));
		await openDraft();
		mocks.hstApi.list.mockResolvedValue([]);
		await fireEvent.click(screen.getByRole('button', { name: 'Export draft CSV' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('You do not have permission');
		expect(screen.queryByText('2500.25')).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: reviewLabel })).not.toBeInTheDocument();
		expect(mocks.saveBlob).not.toHaveBeenCalled();
	});
});
