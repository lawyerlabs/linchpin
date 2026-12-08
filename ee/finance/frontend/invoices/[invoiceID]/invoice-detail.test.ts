import { HttpError } from '#lib/errors.ts';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '$app/state';
import Decimal from 'decimal.js';

const { financeMock, apiMock } = vi.hoisted(() => ({
	financeMock: {
		getInvoice: vi.fn(),
		listInvoices: vi.fn(),
		sendInvoice: vi.fn(),
		voidInvoice: vi.fn(),
		listCreditApplications: vi.fn(),
		applyCredit: vi.fn(),
		unapplyCredit: vi.fn(),
		downloadInvoicePdf: vi.fn()
	},
	apiMock: {
		listContacts: vi.fn()
	}
}));

vi.mock('../../api.ts', () => ({ financeApi: financeMock }));
vi.mock('#lib/api.ts', () => ({ api: apiMock }));

import InvoiceDetailPage from './+page.svelte';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';

const contact1 = {
	id: 'c1', name: 'Acme Corp', contact_type: 'CLIENT', is_active: true,
	country_code: 'CA', created_at: '', updated_at: ''
};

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
		tax_amount: new Decimal('13'),
		total: new Decimal('113'),
		amount_paid: new Decimal('0'),
		status: 'DRAFT',
		lines: [
			{
				id: 'l1',
				invoice_id: 'inv1',
				line_number: 1,
				description: 'Legal services',
				quantity: new Decimal('2'),
				unit_price: new Decimal('50'),
				discount_percent: new Decimal('0'),
				tax_rate: new Decimal('13'),
				tax_treatment: 'STANDARD',
				line_subtotal: new Decimal('100'),
				line_tax: new Decimal('13'),
				line_total: new Decimal('113')
			}
		],
		created_at: '2026-01-01T00:00:00Z',
		...overrides
	};
}

function makeCreditNote(overrides: object = {}) {
	return makeInvoice({
		id: 'cn1',
		invoice_number: 'CN-001',
		invoice_type: 'CREDIT_NOTE',
		status: 'SENT',
		...overrides
	});
}

function makeApplication(overrides: object = {}) {
	return {
		id: 'app1',
		credit_note_id: 'cn1',
		invoice_id: 'inv2',
		amount: new Decimal('50'),
		applied_at: '2026-01-05T00:00:00Z',
		reversed_at: null,
		...overrides
	};
}

describe('Finance invoice detail page', () => {
	beforeEach(() => {
		page.url = new URL('http://localhost/finance/invoices/inv1?tenant=t1');
		page.params = { invoiceID: 'inv1' };
		tenantRole.set('accountant');
		writableModules.set(new Set(['finance']));
		financeMock.getInvoice.mockResolvedValue(makeInvoice());
		apiMock.listContacts.mockResolvedValue([contact1]);
		financeMock.listCreditApplications.mockResolvedValue([]);
		financeMock.listInvoices.mockResolvedValue([]);
		financeMock.downloadInvoicePdf.mockResolvedValue(undefined);
	});
	afterEach(() => {
		cleanup();
		vi.clearAllMocks();
	});

	it('renders invoice header', async () => {
		render(InvoiceDetailPage);
		expect(await screen.findByText('INV-001')).toBeVisible();
		expect(screen.getByText(/DRAFT/)).toBeVisible();
	});

	it('renders invoice lines', async () => {
		render(InvoiceDetailPage);
		expect(await screen.findByText('Legal services')).toBeVisible();
		expect(screen.getByText('113')).toBeVisible(); // line total
	});

	it('shows contact name', async () => {
		render(InvoiceDetailPage);
		expect(await screen.findByText(/Acme Corp/)).toBeVisible();
	});

	it('shows Send button for DRAFT invoice', async () => {
		render(InvoiceDetailPage);
		expect(await screen.findByRole('button', { name: 'Send' })).toBeVisible();
	});

	it('hides Send button for non-DRAFT invoice', async () => {
		financeMock.getInvoice.mockResolvedValue(makeInvoice({ status: 'SENT' }));
		render(InvoiceDetailPage);
		await screen.findByText('INV-001');
		expect(screen.queryByRole('button', { name: 'Send' })).toBeNull();
	});

	it('calls sendInvoice and updates status', async () => {
		financeMock.sendInvoice.mockResolvedValue(makeInvoice({ status: 'SENT' }));
		financeMock.getInvoice
			.mockResolvedValueOnce(makeInvoice({ status: 'DRAFT' }))
			.mockResolvedValue(makeInvoice({ status: 'SENT' }));
		render(InvoiceDetailPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Send' }));
		expect(financeMock.sendInvoice).toHaveBeenCalledWith('t1', 'inv1');
		expect(await screen.findByText(/SENT/)).toBeVisible();
	});

	it('shows 409 error from send inline', async () => {
		financeMock.sendInvoice.mockRejectedValue(
			Object.assign(new Error('invoice is not in DRAFT state'), { status: 409 })
		);
		render(InvoiceDetailPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Send' }));
		expect(await screen.findByText('invoice is not in DRAFT state')).toBeVisible();
	});

	it('shows void confirm dialog and calls voidInvoice', async () => {
		financeMock.voidInvoice.mockResolvedValue(makeInvoice({ status: 'VOIDED' }));
		render(InvoiceDetailPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Void' }));
		expect(await screen.findByRole('heading', { name: 'Confirm void' })).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Void invoice' }));
		expect(financeMock.voidInvoice).toHaveBeenCalledWith('t1', 'inv1');
		expect(await screen.findByText(/VOIDED/)).toBeVisible();
	});

	it('shows 409 from void inline', async () => {
		financeMock.voidInvoice.mockRejectedValue(
			Object.assign(new Error('invoice is paid and cannot be voided'), { status: 409 })
		);
		render(InvoiceDetailPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Void' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Void invoice' }));
		expect(await screen.findByText('invoice is paid and cannot be voided')).toBeVisible();
	});

	it('hides Send/Void when user cannot write', async () => {
		writableModules.set(new Set());
		render(InvoiceDetailPage);
		await screen.findByText('INV-001');
		expect(screen.queryByRole('button', { name: 'Send' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Void' })).toBeNull();
	});

	it('downloads the PDF with the auth-bearing client', async () => {
		render(InvoiceDetailPage);
		await screen.findByText('INV-001');
		await fireEvent.click(screen.getByRole('button', { name: 'PDF' }));
		expect(financeMock.downloadInvoicePdf).toHaveBeenCalledWith('t1', 'inv1', 'INV-001');
	});

	it('shows a failed PDF download inline', async () => {
		financeMock.downloadInvoicePdf.mockRejectedValueOnce(new HttpError('Invoice not found', 409));
		render(InvoiceDetailPage);
		await screen.findByText('INV-001');
		await fireEvent.click(screen.getByRole('button', { name: 'PDF' }));
		expect(await screen.findByText('Invoice not found')).toBeVisible();
	});
});

describe('Finance credit note detail page', () => {
	beforeEach(() => {
		page.url = new URL('http://localhost/finance/invoices/cn1?tenant=t1');
		page.params = { invoiceID: 'cn1' };
		tenantRole.set('accountant');
		writableModules.set(new Set(['finance']));
		financeMock.getInvoice.mockResolvedValue(makeCreditNote());
		apiMock.listContacts.mockResolvedValue([contact1]);
		financeMock.listCreditApplications.mockResolvedValue([]);
		financeMock.listInvoices.mockResolvedValue([
			makeInvoice({
				id: 'inv2',
				invoice_number: 'INV-002',
				invoice_type: 'SALES',
				status: 'SENT',
				contact_id: 'c1',
				total: new Decimal('113'),
				currency: 'CAD'
			})
		]);
	});
	afterEach(() => {
		cleanup();
		vi.clearAllMocks();
	});

	it('shows Apply credit button for open credit note', async () => {
		render(InvoiceDetailPage);
		expect(await screen.findByRole('button', { name: 'Apply credit' })).toBeVisible();
	});

	it('offers Apply credit right after sending a draft credit note', async () => {
		financeMock.getInvoice
			.mockResolvedValueOnce(makeCreditNote({ status: 'DRAFT' }))
			.mockResolvedValue(makeCreditNote({ status: 'SENT' }));
		financeMock.sendInvoice.mockResolvedValue(makeCreditNote({ status: 'SENT' }));
		render(InvoiceDetailPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Send' }));
		expect(await screen.findByRole('button', { name: 'Apply credit' })).toBeVisible();
	});

	it('lets an OVERDUE credit note be applied', async () => {
		financeMock.getInvoice.mockResolvedValue(makeCreditNote({ status: 'OVERDUE' }));
		render(InvoiceDetailPage);
		expect(await screen.findByRole('button', { name: 'Apply credit' })).toBeVisible();
	});

	it('opens apply credit form', async () => {
		render(InvoiceDetailPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Apply credit' }));
		expect(await screen.findByRole('heading', { name: 'Apply credit to invoices' })).toBeVisible();
	});

	it('sends applyCredit with generated request_id', async () => {
		financeMock.applyCredit.mockResolvedValue([]);
		financeMock.getInvoice
			.mockResolvedValueOnce(makeCreditNote())
			.mockResolvedValue(makeCreditNote({ status: 'PAID' }));
		financeMock.listCreditApplications.mockResolvedValue([]);
		financeMock.listInvoices.mockResolvedValue([
			makeInvoice({ id: 'inv2', invoice_number: 'INV-002', status: 'SENT', contact_id: 'c1', total: new Decimal('113'), currency: 'CAD' })
		]);

		render(InvoiceDetailPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Apply credit' }));
		await screen.findByRole('heading', { name: 'Apply credit to invoices' });

		const amountInput = screen.getByLabelText('Amount');
		await fireEvent.input(amountInput, { target: { value: '50' } });

		await fireEvent.submit(amountInput.closest('form') as HTMLFormElement);

		expect(financeMock.applyCredit).toHaveBeenCalledWith(
			't1',
			'cn1',
			expect.objectContaining({
				request_id: expect.any(String),
				allocations: expect.arrayContaining([
					expect.objectContaining({ invoice_id: 'inv2', amount: '50' })
				])
			})
		);
	});

	it('reuses request_id on retry', async () => {
		// First call fails, second succeeds
		financeMock.applyCredit
			.mockRejectedValueOnce(new HttpError('credit note changed; retry', 409))
			.mockResolvedValue([]);
		financeMock.getInvoice.mockResolvedValue(makeCreditNote());
		financeMock.listCreditApplications.mockResolvedValue([]);
		financeMock.listInvoices.mockResolvedValue([
			makeInvoice({ id: 'inv2', status: 'SENT', contact_id: 'c1', total: new Decimal('50'), currency: 'CAD' })
		]);

		render(InvoiceDetailPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Apply credit' }));

		const amountInput = screen.getByLabelText('Amount');
		await fireEvent.input(amountInput, { target: { value: '30' } });

		const form = amountInput.closest('form') as HTMLFormElement;
		await fireEvent.submit(form);
		// Error shown
		await screen.findByText('credit note changed; retry');

		// Retry
		await fireEvent.submit(form);

		const calls = financeMock.applyCredit.mock.calls;
		expect(calls).toHaveLength(2);
		// Both calls use the same request_id
		expect(calls[0][2].request_id).toBe(calls[1][2].request_id);
		expect(calls[0][2].request_id).toBeTruthy();
	});

	it('shows existing credit applications', async () => {
		financeMock.listCreditApplications.mockResolvedValue([makeApplication()]);
		render(InvoiceDetailPage);
		const status = await screen.findByText('Active');
		expect(status).toBeVisible();
		expect(status.closest('tr')).toHaveTextContent('50');
	});

	it('calls unapplyCredit when Unapply is clicked', async () => {
		financeMock.listCreditApplications.mockResolvedValue([makeApplication()]);
		financeMock.unapplyCredit.mockResolvedValue(undefined);
		financeMock.getInvoice.mockResolvedValue(makeCreditNote());

		render(InvoiceDetailPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Unapply' }));
		expect(financeMock.unapplyCredit).toHaveBeenCalledWith('t1', 'app1');
	});
});
