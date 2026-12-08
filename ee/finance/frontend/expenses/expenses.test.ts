import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '$app/state';
import Decimal from 'decimal.js';

const { financeMock } = vi.hoisted(() => ({
	financeMock: {
		listExpenses: vi.fn(),
		createExpense: vi.fn(),
		submitExpense: vi.fn(),
		approveExpense: vi.fn(),
		rejectExpense: vi.fn(),
		postExpense: vi.fn()
	}
}));

vi.mock('../api.ts', () => ({ financeApi: financeMock }));

import ExpensesPage from './+page.svelte';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';

function makeExpense(overrides: object = {}) {
	return {
		id: 'e1',
		expense_number: 'EXP-00001',
		expense_date: '2026-11-01T00:00:00Z',
		merchant: 'Staples',
		description: '',
		expense_account_id: 'acct-exp',
		payment_account_id: 'acct-pay',
		amount: new Decimal('120'),
		currency: 'CAD',
		exchange_rate: new Decimal('1'),
		base_amount: new Decimal('120'),
		requires_receipt: false,
		status: 'DRAFT',
		created_at: '2026-11-01T00:00:00Z',
		updated_at: '2026-11-01T00:00:00Z',
		...overrides
	};
}

describe('Finance expenses page', () => {
	beforeEach(() => {
		page.url = new URL('http://localhost/finance/expenses?tenant=t1');
		tenantRole.set('owner');
		writableModules.set(new Set(['finance']));
		financeMock.listExpenses.mockResolvedValue([makeExpense()]);
	});
	afterEach(() => {
		cleanup();
		vi.clearAllMocks();
	});

	it('renders expense list', async () => {
		render(ExpensesPage);
		expect(await screen.findByText('EXP-00001')).toBeVisible();
		expect(screen.getByText('Staples')).toBeVisible();
		expect(screen.getByText('Draft')).toBeVisible();
		expect(screen.getByText('120.00 CAD')).toBeVisible();
	});

	it('shows New button for editor and hides for viewer', async () => {
		render(ExpensesPage);
		await screen.findByText('EXP-00001');
		expect(screen.getByRole('button', { name: 'New' })).toBeTruthy();
		cleanup();
		tenantRole.set('viewer');
		render(ExpensesPage);
		await screen.findByText('EXP-00001');
		expect(screen.queryByRole('button', { name: 'New' })).toBeNull();
	});

	it('creates an expense', async () => {
		financeMock.createExpense.mockResolvedValue(makeExpense({ id: 'e2', expense_number: 'EXP-00002' }));
		render(ExpensesPage);
		await screen.findByText('EXP-00001');
		await fireEvent.click(screen.getByRole('button', { name: 'New' }));

		await fireEvent.input(screen.getByLabelText('Merchant'), { target: { value: 'Amazon' } });
		await fireEvent.input(screen.getByLabelText('Amount'), { target: { value: '55.00' } });
		await fireEvent.input(screen.getByLabelText('Expense account ID'), { target: { value: 'uuid-exp' } });
		await fireEvent.input(screen.getByLabelText('Payment account ID'), { target: { value: 'uuid-pay' } });
		await fireEvent.submit(screen.getByLabelText('Merchant').closest('form') as HTMLFormElement);

		expect(financeMock.createExpense).toHaveBeenCalledWith('t1', expect.objectContaining({
			merchant: 'Amazon',
			amount: '55',
			expense_account_id: 'uuid-exp',
			payment_account_id: 'uuid-pay'
		}));
		expect(await screen.findByText('EXP-00002')).toBeVisible();
	});

	it('shows inline create error on 400', async () => {
		financeMock.createExpense.mockRejectedValue(Object.assign(new Error('merchant is required'), { status: 400 }));
		render(ExpensesPage);
		await screen.findByText('EXP-00001');
		await fireEvent.click(screen.getByRole('button', { name: 'New' }));
		await fireEvent.input(screen.getByLabelText('Amount'), { target: { value: '10' } });
		await fireEvent.input(screen.getByLabelText('Expense account ID'), { target: { value: 'x' } });
		await fireEvent.input(screen.getByLabelText('Payment account ID'), { target: { value: 'y' } });
		await fireEvent.submit(screen.getByLabelText('Amount').closest('form') as HTMLFormElement);
		expect(await screen.findByText('merchant is required')).toBeVisible();
	});

	it('submit action updates status', async () => {
		financeMock.submitExpense.mockResolvedValue(makeExpense({ status: 'SUBMITTED' }));
		render(ExpensesPage);
		await screen.findByText('EXP-00001');
		await fireEvent.click(screen.getByRole('button', { name: 'Submit EXP-00001' }));
		await waitFor(() => expect(screen.getByText('Submitted')).toBeVisible());
	});

	it('approve action updates status', async () => {
		financeMock.listExpenses.mockResolvedValue([makeExpense({ status: 'SUBMITTED' })]);
		financeMock.approveExpense.mockResolvedValue(makeExpense({ status: 'APPROVED' }));
		render(ExpensesPage);
		await screen.findByText('EXP-00001');
		await fireEvent.click(screen.getByRole('button', { name: 'Approve EXP-00001' }));
		await waitFor(() => expect(screen.getByText('Approved')).toBeVisible());
	});

	it('reject shows reason form then calls rejectExpense', async () => {
		financeMock.listExpenses.mockResolvedValue([makeExpense({ status: 'SUBMITTED' })]);
		financeMock.rejectExpense.mockResolvedValue(makeExpense({ status: 'REJECTED', rejection_reason: 'no receipt' }));
		render(ExpensesPage);
		await screen.findByText('EXP-00001');
		await fireEvent.click(screen.getByRole('button', { name: 'Reject EXP-00001' }));
		const reasonInput = await screen.findByLabelText(/Rejection reason/);
		await fireEvent.input(reasonInput, { target: { value: 'no receipt' } });
		await fireEvent.submit(reasonInput.closest('form') as HTMLFormElement);
		expect(financeMock.rejectExpense).toHaveBeenCalledWith('t1', 'e1', 'no receipt');
		await waitFor(() => expect(screen.getByText('Rejected')).toBeVisible());
	});

	it('post action updates status', async () => {
		financeMock.listExpenses.mockResolvedValue([makeExpense({ status: 'APPROVED' })]);
		financeMock.postExpense.mockResolvedValue(makeExpense({ status: 'POSTED', journal_entry_id: 'je1' }));
		render(ExpensesPage);
		await screen.findByText('EXP-00001');
		await fireEvent.click(screen.getByRole('button', { name: 'Post EXP-00001' }));
		await waitFor(() => expect(screen.getByText('Posted')).toBeVisible());
	});

	it('does not offer an accountant approve, reject or post', async () => {
		tenantRole.set('accountant');
		financeMock.listExpenses.mockResolvedValue([makeExpense({ status: 'SUBMITTED' }), makeExpense({ id: 'e2', expense_number: 'EXP-00002', status: 'APPROVED' })]);
		render(ExpensesPage);
		await screen.findByText('EXP-00001');
		expect(screen.queryByRole('button', { name: 'Approve EXP-00001' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Post EXP-00002' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Reject EXP-00001' })).toBeNull();
		expect(screen.getAllByText(/Only an owner or admin can post/)).toHaveLength(2);
	});

	it('shows empty state when no expenses', async () => {
		financeMock.listExpenses.mockResolvedValue([]);
		render(ExpensesPage);
		expect(await screen.findByText('No expenses yet.')).toBeVisible();
	});
});
