import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '$app/state';
import Decimal from 'decimal.js';

// Hoist mocks so vi.mock can reference them
const { financeMock, apiMock } = vi.hoisted(() => ({
	financeMock: {
		listPayments: vi.fn(),
		createPayment: vi.fn(),
		allocatePayment: vi.fn(),
		reversePayment: vi.fn(),
		listInvoices: vi.fn()
	},
	apiMock: {
		listContacts: vi.fn()
	}
}));

vi.mock('../api.ts', () => ({ financeApi: financeMock }));
vi.mock('#lib/api.ts', () => ({ api: apiMock }));

import PaymentsPage from './+page.svelte';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';

const contact1 = { id: 'c1', name: 'Acme Corp', contact_type: 'CLIENT', is_active: true, country_code: 'CA', created_at: '', updated_at: '' };

function makePayment(overrides: object = {}) {
	return {
		id: 'p1',
		payment_number: 'PMT-001',
		payment_type: 'RECEIVED',
		contact_id: 'c1',
		payment_date: '2026-01-05T00:00:00Z',
		amount: new Decimal('250'),
		currency: 'CAD',
		exchange_rate: new Decimal('1'),
		base_amount: new Decimal('250'),
		created_at: '2026-01-05T00:00:00Z',
		allocations: [],
		...overrides
	};
}

function makeInvoice(overrides: object = {}) {
	return {
		id: 'inv1',
		invoice_number: 'INV-001',
		invoice_type: 'SALES',
		contact_id: 'c1',
		issue_date: '2026-01-01T00:00:00Z',
		due_date: '2026-01-15T00:00:00Z',
		currency: 'CAD',
		exchange_rate: new Decimal('1'),
		subtotal: new Decimal('100'),
		tax_amount: new Decimal('0'),
		total: new Decimal('100'),
		amount_paid: new Decimal('0'),
		status: 'SENT',
		lines: [],
		created_at: '2026-01-01T00:00:00Z',
		...overrides
	};
}

describe('Finance payments page', () => {
	beforeEach(() => {
		page.url = new URL('http://localhost/finance/payments?tenant=t1');
		tenantRole.set('accountant');
		writableModules.set(new Set(['finance']));
		financeMock.listPayments.mockResolvedValue([makePayment()]);
		financeMock.listInvoices.mockResolvedValue([makeInvoice(), makeInvoice({ id: 'inv2', invoice_number: 'INV-002', status: 'PAID' })]);
		apiMock.listContacts.mockResolvedValue([contact1]);
	});
	afterEach(() => {
		cleanup();
		vi.clearAllMocks();
	});

	it('renders received payments by default with status and amount', async () => {
		render(PaymentsPage);
		expect(await screen.findByText('PMT-001')).toBeVisible();
		expect(screen.getByText('250 CAD')).toBeVisible();
		expect(screen.getByText('Active')).toBeVisible();
		expect(financeMock.listPayments).toHaveBeenCalledWith('t1', expect.objectContaining({ type: 'RECEIVED' }));
	});

	it('switches to MADE payments when Made tab is clicked', async () => {
		financeMock.listPayments.mockImplementation(async (_t: string, f: { type: string }) =>
			f.type === 'MADE'
				? [makePayment({ id: 'p2', payment_number: 'PMT-M1', payment_type: 'MADE' })]
				: [makePayment()]
		);
		render(PaymentsPage);
		await screen.findByText('PMT-001');
		await fireEvent.click(screen.getByRole('tab', { name: 'Made' }));
		expect(await screen.findByText('PMT-M1')).toBeVisible();
		expect(financeMock.listPayments).toHaveBeenCalledWith('t1', expect.objectContaining({ type: 'MADE' }));
	});

	it('shows Reversed and Reversal statuses', async () => {
		financeMock.listPayments.mockResolvedValue([
			makePayment({ id: 'p1', payment_number: 'PMT-001', reversed_by_payment_id: 'p3' }),
			makePayment({ id: 'p3', payment_number: 'PMT-003', reversal_of_payment_id: 'p1' })
		]);
		render(PaymentsPage);
		expect(await screen.findByText('Reversed')).toBeVisible();
		expect(screen.getByText('Reversal')).toBeVisible();
	});

	it('creates a payment with string amount, type and allocation', async () => {
		financeMock.createPayment.mockResolvedValue(makePayment({ id: 'p9' }));
		render(PaymentsPage);
		await screen.findByText('PMT-001');
		await fireEvent.click(screen.getByRole('button', { name: 'New' }));

		await fireEvent.change(screen.getByLabelText('Contact'), { target: { value: 'c1' } });
		await waitFor(() => expect(screen.getByRole('option', { name: 'INV-001 (SENT)' })).toBeTruthy());
		await fireEvent.input(screen.getByLabelText('Amount'), { target: { value: '100.50' } });
		await fireEvent.change(screen.getByLabelText('Allocate to invoice (optional)'), { target: { value: 'inv1' } });
		await fireEvent.submit(screen.getByLabelText('Contact').closest('form') as HTMLFormElement);

		expect(financeMock.createPayment).toHaveBeenCalledWith(
			't1',
			expect.objectContaining({
				request_id: expect.any(String),
				payment_type: 'RECEIVED',
				contact_id: 'c1',
				amount: '100.5',
				allocations: [{ invoice_id: 'inv1', amount: '100.5' }]
			})
		);
	});

	it('shows inline error from create on 400', async () => {
		financeMock.createPayment.mockRejectedValue(Object.assign(new Error('amount must be positive'), { status: 400 }));
		render(PaymentsPage);
		await screen.findByText('PMT-001');
		await fireEvent.click(screen.getByRole('button', { name: 'New' }));
		await fireEvent.input(screen.getByLabelText('Amount'), { target: { value: '10' } });
		await fireEvent.submit(screen.getByLabelText('Contact').closest('form') as HTMLFormElement);
		expect(await screen.findByText('amount must be positive')).toBeVisible();
	});

	it('reverse submits payment date and reason', async () => {
		financeMock.reversePayment.mockResolvedValue({ original_payment: makePayment(), reversal_payment: makePayment({ id: 'p4' }) });
		render(PaymentsPage);
		await screen.findByText('PMT-001');
		await fireEvent.click(screen.getByRole('button', { name: 'Reverse PMT-001' }));
		await fireEvent.input(screen.getByLabelText('Reversal date'), { target: { value: '2026-02-01' } });
		await fireEvent.input(screen.getByLabelText('Reason'), { target: { value: 'NSF cheque' } });
		await fireEvent.submit(screen.getByLabelText('Reason').closest('form') as HTMLFormElement);

		expect(financeMock.reversePayment).toHaveBeenCalledWith('t1', 'p1', {
			payment_date: '2026-02-01',
			reason: 'NSF cheque'
		});
	});

	it('allocate submits invoice and amount for an unallocated remainder', async () => {
		financeMock.allocatePayment.mockResolvedValue(makePayment());
		render(PaymentsPage);
		await screen.findByText('PMT-001');
		await fireEvent.click(screen.getByRole('button', { name: 'Allocate PMT-001' }));
		await waitFor(() => expect(screen.getByRole('option', { name: 'INV-001 (SENT)' })).toBeTruthy());
		await fireEvent.change(screen.getByLabelText('Invoice'), { target: { value: 'inv1' } });
		await fireEvent.input(screen.getByLabelText(/Amount \(max/), { target: { value: '75' } });
		await fireEvent.submit(screen.getByLabelText('Invoice').closest('form') as HTMLFormElement);

		expect(financeMock.allocatePayment).toHaveBeenCalledWith('t1', 'p1', { invoice_id: 'inv1', amount: '75' });
	});

	it('hides write controls for viewer role', async () => {
		tenantRole.set('viewer');
		render(PaymentsPage);
		await screen.findByText('PMT-001');
		expect(screen.queryByRole('button', { name: 'New' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Reverse PMT-001' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Allocate PMT-001' })).toBeNull();
	});
});
