import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import Decimal from 'decimal.js';
import { page } from '$app/state';

const { mock, ledger } = vi.hoisted(() => ({
	mock: {
		accounts: vi.fn(), createAccount: vi.fn(), transactions: vi.fn(), statement: vi.fn(), categorize: vi.fn(),
		suggestions: vi.fn(), matchPayment: vi.fn(), matchJournal: vi.fn(), unlinkPayment: vi.fn(), journalSource: vi.fn(), unlinkJournal: vi.fn(), uncategorize: vi.fn(),
		reconciliations: vi.fn(), createReconciliation: vi.fn(), previewReconciliation: vi.fn(), completeReconciliation: vi.fn()
	},
	ledger: { listAccounts: vi.fn() }
}));
vi.mock('./api.ts', () => ({ bankingApi: mock }));
vi.mock('../api.ts', () => ({ financeApi: ledger }));

import Banking from './+page.svelte';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';

const bank = { id: 'bank', currency: 'CAD', name: 'Operating', is_active: true, gl_account_id: 'cash' };
const transaction = { id: 'row', transaction_date: '2026-11-19T00:00:00Z', amount: '150', description: 'Client payment', status: 'UNMATCHED' };
const open = { id: 'rec', bank_account_id: 'bank', statement_date: '2026-11-30T00:00:00Z', opening_balance: '0', closing_balance: '150', status: 'IN_PROGRESS' };

function deferred<T>() {
	let resolve!: (value: T) => void;
	const promise = new Promise<T>((done) => { resolve = done; });
	return { promise, resolve };
}

describe('finance banking page', () => {
	beforeEach(() => {
		vi.resetAllMocks();
		page.url = new URL('http://localhost/finance/banking?tenant=t1');
		tenantRole.set('owner');
		writableModules.set(new Set(['finance']));
		mock.accounts.mockResolvedValue([bank]);
		mock.transactions.mockResolvedValue([transaction]);
		mock.reconciliations.mockResolvedValue([]);
		mock.suggestions.mockResolvedValue([]);
		ledger.listAccounts.mockResolvedValue([
			{ id: 'cash', name: 'Cash', code: '1001', account_type: 'ASSET', is_active: true },
			{ id: 'revenue', name: 'Revenue', code: '4000', account_type: 'REVENUE', is_active: true }
		]);
	});
	afterEach(cleanup);

	it('lets a writable firm create its first bank account', async () => {
		mock.accounts.mockResolvedValue([]);
		mock.createAccount.mockResolvedValue(bank);
		render(Banking);
		await fireEvent.click(await screen.findByRole('button', { name: 'Add bank account' }));
		await fireEvent.input(screen.getByLabelText('Account name'), { target: { value: 'Operating' } });
		await fireEvent.input(screen.getByLabelText('Account number'), { target: { value: '001234' } });
		await fireEvent.input(screen.getByLabelText('Currency (optional)'), { target: { value: 'cad' } });
		await screen.findByRole('option', { name: '1001 · Cash' });
		await fireEvent.change(screen.getByLabelText('Ledger account (optional)'), { target: { value: 'cash' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create bank account' }));
		await waitFor(() => expect(mock.createAccount).toHaveBeenCalledWith('t1', {
			name: 'Operating', account_number: '001234', currency: 'CAD', gl_account_id: 'cash'
		}));
		expect(await screen.findByText('Client payment')).toBeInTheDocument();
	});

	it('previews first, blocks invalid rows, and imports the checked file', async () => {
		const previewFile = new File(['bad'], 'bad.csv', { type: 'text/csv' });
		const valid = new File(['2026-11-19'], 'bank.csv', { type: 'text/csv' });
		mock.statement.mockResolvedValueOnce({ committed: false, transactions_imported: 1, duplicates_skipped: 0,
			row_errors: [{ row: 2, message: 'Invalid date' }] })
			.mockResolvedValueOnce({ committed: false, transactions_imported: 1, duplicates_skipped: 1,
				preview: [{ row: 1, date: '2026-11-19', amount: '150', outcome: 'NEW' }] })
			.mockResolvedValueOnce({ committed: true, transactions_imported: 1, duplicates_skipped: 1 });
		render(Banking);
		const input = await screen.findByLabelText(/Statement file/);
		await fireEvent.change(input, { target: { files: [previewFile] } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview import' }));
		expect(await screen.findByText('Row 2: Invalid date')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Import rows' })).not.toBeInTheDocument();
		await fireEvent.change(input, { target: { files: [valid] } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview import' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Import rows' }));
		expect(await screen.findByText('Imported 1 statement rows.')).toBeInTheDocument();
		expect(mock.statement.mock.calls).toEqual([
			['t1', 'bank', previewFile, true], ['t1', 'bank', valid, true], ['t1', 'bank', valid, false]
		]);
	});

	it('categorizes only the selected transaction and matches a visible payment', async () => {
		mock.suggestions.mockResolvedValue([{ payment_id: 'payment', payment_number: 'PAY-001', amount: '150', match_reason: 'Same amount' }]);
		render(Banking);
		await fireEvent.click(await screen.findByRole('checkbox', { name: 'Select Client payment' }));
		await screen.findByRole('option', { name: '4000 · Revenue' });
		await fireEvent.change(screen.getByLabelText('Ledger category'), { target: { value: 'revenue' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Categorize 1 selected' }));
		expect(await screen.findByText('Categorization saved.')).toBeInTheDocument();
		expect(mock.categorize).toHaveBeenCalledWith('t1', 'bank', ['row'], 'revenue');
		await fireEvent.click(screen.getByRole('button', { name: 'Match' }));
		await screen.findByRole('option', { name: /PAY-001/ });
		await fireEvent.change(screen.getByLabelText('Suggested payment'), { target: { value: 'payment' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Match payment' }));
		expect(await screen.findByText('Match saved.')).toBeInTheDocument();
		expect(mock.matchPayment).toHaveBeenCalledWith('t1', 'row', 'payment');
	});

	it('completes a balanced proof using the selected outstanding journal line', async () => {
		mock.reconciliations.mockResolvedValue([open]);
		mock.previewReconciliation.mockResolvedValue({ ...open, statement_proof: {
			ledger_balance: '175', activity: '150', transactions: [{ ...transaction, status: 'MATCHED' }],
			outstanding_lines: [{ id: 'line', entry_number: 'JE-0001', entry_date: '2026-11-30', amount: '25', description: 'Deposit in transit' }]
		} });
		mock.completeReconciliation.mockResolvedValue({ ...open, status: 'COMPLETED' });
		render(Banking);
		await fireEvent.click(await screen.findByRole('button', { name: 'Review statement proof' }));
		const complete = await screen.findByRole('button', { name: 'Complete reconciliation' });
		expect(complete).toBeDisabled();
		await fireEvent.click(screen.getByRole('checkbox', { name: /JE-0001/ }));
		expect(complete).toBeEnabled();
		await fireEvent.click(complete);
		expect(await screen.findByText('Reconciliation completed.')).toBeInTheDocument();
		expect(mock.completeReconciliation).toHaveBeenCalledWith('t1', 'rec', ['line']);
	});

	it('does not offer completion to an accountant', async () => {
		tenantRole.set('accountant');
		mock.reconciliations.mockResolvedValue([open]);
		mock.previewReconciliation.mockResolvedValue({ ...open, statement_proof: {
			ledger_balance: '150', activity: '150', transactions: [{ ...transaction, status: 'MATCHED' }], outstanding_lines: []
		} });
		render(Banking);
		await fireEvent.click(await screen.findByRole('button', { name: 'Review statement proof' }));
		expect(await screen.findByText(/Only an owner or admin can post/)).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Complete reconciliation' })).toBeNull();
	});

	it('uses the previous closing balance as an editable decimal string', async () => {
		mock.reconciliations.mockResolvedValue([{ ...open, status: 'COMPLETED', closing_balance: new Decimal('150.25') }]);
		mock.createReconciliation.mockResolvedValue(open);
		render(Banking);
		await waitFor(() => expect(screen.getByLabelText('Opening balance')).toHaveValue('150.25'));
		await fireEvent.input(screen.getByLabelText('Statement date'), { target: { value: '2026-12-31' } });
		await fireEvent.input(screen.getByLabelText('Closing balance'), { target: { value: '155.25' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Start reconciliation' }));
		await waitFor(() => expect(mock.createReconciliation).toHaveBeenCalledWith('t1', {
			bank_account_id: 'bank', statement_date: '2026-12-31', opening_balance: '150.25', closing_balance: '155.25'
		}));
	});

	it('ignores previous-account preview responses and hides writes in a read-only firm', async () => {
		const pending = deferred<unknown>();
		mock.accounts.mockResolvedValue([bank, { ...bank, id: 'other', name: 'Savings' }]);
		mock.statement.mockReturnValue(pending.promise);
		render(Banking);
		await fireEvent.change(await screen.findByLabelText(/Statement file/), { target: { files: [new File(['a'], 'bank.csv')] } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview import' }));
		await fireEvent.change(screen.getByLabelText('Bank account', { exact: true }), { target: { value: 'other' } });
		pending.resolve({ committed: false, transactions_imported: 1, duplicates_skipped: 0 });
		await waitFor(() => expect(mock.transactions).toHaveBeenCalledWith('t1', 'other'));
		expect(screen.queryByRole('button', { name: 'Import rows' })).not.toBeInTheDocument();
		writableModules.set(new Set());
		await waitFor(() => expect(screen.queryByRole('button', { name: 'Preview import' })).not.toBeInTheDocument());
		expect(screen.queryByRole('button', { name: 'Add bank account' })).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Match' })).not.toBeInTheDocument();
	});
});
