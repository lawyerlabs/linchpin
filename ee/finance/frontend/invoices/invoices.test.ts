import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '$app/state';
import Decimal from 'decimal.js';

// Hoist mocks so vi.mock can reference them
const { financeMock, apiMock } = vi.hoisted(() => ({
	financeMock: {
		listInvoices: vi.fn(),
		getInvoice: vi.fn(),
		createInvoice: vi.fn(),
		sendInvoice: vi.fn(),
		voidInvoice: vi.fn(),
		listCreditApplications: vi.fn(),
		applyCredit: vi.fn(),
		unapplyCredit: vi.fn(),
		listTaxCodes: vi.fn(),
		invoicePdfUrl: vi.fn()
	},
	apiMock: {
		listContacts: vi.fn()
	}
}));

vi.mock('../api.ts', () => ({ financeApi: financeMock }));
vi.mock('#lib/api.ts', () => ({ api: apiMock }));

import InvoicesPage from './+page.svelte';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';

const contact1 = { id: 'c1', name: 'Acme Corp', contact_type: 'CLIENT', is_active: true, country_code: 'CA', created_at: '', updated_at: '' };
const contact2 = { id: 'c2', name: 'Beta Ltd', contact_type: 'CLIENT', is_active: true, country_code: 'CA', created_at: '', updated_at: '' };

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
		lines: [],
		created_at: '2026-01-01T00:00:00Z',
		...overrides
	};
}

const taxCode1 = {
	id: 'tc1',
	code: 'HST',
	name: 'HST',
	kind: 'TAXABLE' as const,
	rate: new Decimal('13'),
	applies_to: 'BOTH' as const,
	itc_percent: new Decimal('0'),
	is_active: true,
	is_system: false
};

describe('Finance invoices list page', () => {
	beforeEach(() => {
		page.url = new URL('http://localhost/finance/invoices?tenant=t1');
		tenantRole.set('accountant');
		writableModules.set(new Set(['finance']));
		financeMock.listInvoices.mockResolvedValue([makeInvoice()]);
		financeMock.listTaxCodes.mockResolvedValue([taxCode1]);
		apiMock.listContacts.mockResolvedValue([contact1, contact2]);
	});
	afterEach(() => {
		cleanup();
		vi.clearAllMocks();
	});

	it('renders invoice list', async () => {
		render(InvoicesPage);
		// findAllByText because the visible cell and the sr-only span both contain the number
		const matches = await screen.findAllByText('INV-001');
		expect(matches.length).toBeGreaterThanOrEqual(1);
		expect(matches.some((el) => (el as HTMLElement).closest('td'))).toBe(true);
		expect(screen.getByText('113 CAD')).toBeVisible();
		expect(screen.getByText('DRAFT')).toBeVisible();
	});

	it('shows contact name in list', async () => {
		render(InvoicesPage);
		expect(await screen.findByText('Acme Corp')).toBeVisible();
	});

	it('requests SALES type for Invoices tab by default', async () => {
		render(InvoicesPage);
		await screen.findAllByText('INV-001');
		expect(financeMock.listInvoices).toHaveBeenCalledWith(
			't1',
			expect.objectContaining({ type: 'SALES' })
		);
	});

	it('switches type filter when Bills tab is clicked', async () => {
		financeMock.listInvoices.mockResolvedValue([
			makeInvoice({ id: 'bill1', invoice_number: 'BILL-001', invoice_type: 'PURCHASE' })
		]);
		render(InvoicesPage);
		await screen.findAllByText('BILL-001');
		await fireEvent.click(screen.getByRole('tab', { name: 'Bills' }));
		await waitFor(() =>
			expect(financeMock.listInvoices).toHaveBeenCalledWith(
				't1',
				expect.objectContaining({ type: 'PURCHASE' })
			)
		);
	});

	it('shows New button when user can write', async () => {
		render(InvoicesPage);
		await screen.findAllByText('INV-001');
		expect(screen.getByRole('button', { name: 'New' })).toBeVisible();
	});

	it('hides New button when user cannot write', async () => {
		writableModules.set(new Set());
		render(InvoicesPage);
		await screen.findAllByText('INV-001');
		expect(screen.queryByRole('button', { name: 'New' })).toBeNull();
	});

	it('opens create form when New is clicked', async () => {
		render(InvoicesPage);
		await screen.findAllByText('INV-001');
		await fireEvent.click(screen.getByRole('button', { name: 'New' }));
		expect(screen.getByRole('heading', { name: /new invoice/i })).toBeVisible();
	});

	it('submits create form with correct payload', async () => {
		financeMock.createInvoice.mockResolvedValue(makeInvoice({ id: 'inv2', invoice_number: 'INV-002' }));
		render(InvoicesPage);
		await screen.findAllByText('INV-001');
		await fireEvent.click(screen.getByRole('button', { name: 'New' }));

		// Fill contact
		const contactSelect = screen.getByLabelText('Contact');
		await fireEvent.change(contactSelect, { target: { value: 'c1' } });

		// Fill line 0
		await fireEvent.input(screen.getByLabelText('Description'), { target: { value: 'Legal services' } });
		await fireEvent.input(screen.getByLabelText('Qty'), { target: { value: '2' } });
		await fireEvent.input(screen.getByLabelText('Unit price'), { target: { value: '500' } });

		await fireEvent.submit(screen.getByLabelText('Contact').closest('form') as HTMLFormElement);

		expect(financeMock.createInvoice).toHaveBeenCalledWith(
			't1',
			expect.objectContaining({
				invoice_type: 'SALES',
				contact_id: 'c1',
				lines: expect.arrayContaining([
					expect.objectContaining({
						description: 'Legal services',
						quantity: '2',
						unit_price: '500'
					})
				])
			})
		);
	});

	it('shows inline error on 400 from create', async () => {
		financeMock.createInvoice.mockRejectedValue(
			Object.assign(new Error('contact is required'), { status: 400 })
		);
		render(InvoicesPage);
		await screen.findAllByText('INV-001');
		await fireEvent.click(screen.getByRole('button', { name: 'New' }));
		await fireEvent.submit(screen.getByLabelText('Contact').closest('form') as HTMLFormElement);
		expect(await screen.findByText('contact is required')).toBeVisible();
	});

	it('hides create form permissions for viewer role', async () => {
		writableModules.set(new Set(['finance']));
		tenantRole.set('viewer');
		render(InvoicesPage);
		await screen.findAllByText('INV-001');
		expect(screen.queryByRole('button', { name: 'New' })).toBeNull();
	});
});
