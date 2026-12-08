import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '$app/state';
import Decimal from 'decimal.js';

const { financeMock, apiMock } = vi.hoisted(() => ({
	financeMock: {
		listQuotes: vi.fn(),
		createQuote: vi.fn(),
		sendQuote: vi.fn(),
		acceptQuote: vi.fn(),
		rejectQuote: vi.fn(),
		convertQuote: vi.fn(),
		listTaxCodes: vi.fn()
	},
	apiMock: {
		listContacts: vi.fn()
	}
}));

vi.mock('../api.ts', () => ({ financeApi: financeMock }));
vi.mock('#lib/api.ts', () => ({ api: apiMock }));

import QuotesPage from './+page.svelte';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';

const contact1 = {
	id: 'c1',
	name: 'Acme Corp',
	contact_type: 'CLIENT',
	is_active: true,
	country_code: 'CA',
	created_at: '',
	updated_at: ''
};

const taxCode1 = {
	id: 'tc1',
	code: 'HST13',
	name: 'HST 13%',
	rate: new Decimal('13'),
	tax_type: 'SALES',
	itc_percent: new Decimal('0'),
	is_active: true,
	is_system: false
};

function makeQuote(overrides: Record<string, unknown> = {}) {
	return {
		id: 'q1',
		quote_number: 'Q-00001',
		contact_id: 'c1',
		quote_date: '2026-03-01T00:00:00Z',
		status: 'DRAFT',
		currency: 'CAD',
		exchange_rate: new Decimal('1'),
		subtotal: new Decimal('500'),
		vat_amount: new Decimal('65'),
		total: new Decimal('565'),
		created_at: '2026-03-01T00:00:00Z',
		lines: [],
		...overrides
	};
}

describe('Finance quotes page', () => {
	beforeEach(() => {
		page.url = new URL('http://localhost/finance/quotes?tenant=t1');
		tenantRole.set('accountant');
		writableModules.set(new Set(['finance']));
		financeMock.listQuotes.mockResolvedValue([makeQuote()]);
		financeMock.listTaxCodes.mockResolvedValue([taxCode1]);
		apiMock.listContacts.mockResolvedValue([contact1]);
	});
	afterEach(() => {
		cleanup();
		vi.clearAllMocks();
	});

	it('renders quote list', async () => {
		render(QuotesPage);
		expect(await screen.findByText('Q-00001')).toBeVisible();
		expect(screen.getByText('CAD 565')).toBeVisible();
		expect(screen.getByText('Draft')).toBeVisible();
	});

	it('shows contact name in list', async () => {
		render(QuotesPage);
		expect(await screen.findByText('Acme Corp')).toBeVisible();
	});

	it('shows New quote button when user can write', async () => {
		render(QuotesPage);
		await screen.findByText('Q-00001');
		expect(screen.getByRole('button', { name: 'New quote' })).toBeVisible();
	});

	it('hides New quote button for viewer', async () => {
		writableModules.set(new Set());
		render(QuotesPage);
		await screen.findByText('Q-00001');
		expect(screen.queryByRole('button', { name: 'New quote' })).toBeNull();
	});

	it('opens create form when New quote is clicked', async () => {
		render(QuotesPage);
		await screen.findByText('Q-00001');
		await fireEvent.click(screen.getByRole('button', { name: 'New quote' }));
		expect(screen.getByText('New quote', { selector: 'h2' })).toBeVisible();
	});

	it('submits create form and prepends new quote to list', async () => {
		const newQ = makeQuote({ id: 'q2', quote_number: 'Q-00002' });
		financeMock.createQuote.mockResolvedValue(newQ);
		render(QuotesPage);
		await screen.findByText('Q-00001');
		await fireEvent.click(screen.getByRole('button', { name: 'New quote' }));

		const contactSelect = screen.getByLabelText('Contact');
		await fireEvent.change(contactSelect, { target: { value: 'c1' } });

		await fireEvent.click(screen.getByRole('button', { name: 'Create quote' }));
		await waitFor(() =>
			expect(financeMock.createQuote).toHaveBeenCalledWith(
				't1',
				expect.objectContaining({ contact_id: 'c1' })
			)
		);
		expect(await screen.findByText('Q-00002')).toBeVisible();
	});

	it('shows error when create fails', async () => {
		financeMock.createQuote.mockRejectedValue(
			Object.assign(new Error('contact is required'), { status: 400 })
		);
		render(QuotesPage);
		await screen.findByText('Q-00001');
		await fireEvent.click(screen.getByRole('button', { name: 'New quote' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Create quote' }));
		expect(await screen.findByText('contact is required')).toBeVisible();
	});

	it('sends a draft quote', async () => {
		financeMock.sendQuote.mockResolvedValue(makeQuote({ status: 'SENT' }));
		render(QuotesPage);
		await screen.findByText('Q-00001');
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await waitFor(() => expect(financeMock.sendQuote).toHaveBeenCalledWith('t1', 'q1'));
		expect(await screen.findByText('Sent')).toBeVisible();
	});

	it('converts an accepted quote', async () => {
		financeMock.listQuotes.mockResolvedValue([makeQuote({ status: 'ACCEPTED' })]);
		financeMock.convertQuote.mockResolvedValue({
			quote: makeQuote({ status: 'CONVERTED', converted_to_invoice_id: 'inv1' }),
			invoice: { id: 'inv1', invoice_number: 'INV-001', status: 'DRAFT' }
		});
		render(QuotesPage);
		await screen.findByText('Q-00001');
		await fireEvent.click(screen.getByRole('button', { name: 'Convert' }));
		await waitFor(() => expect(financeMock.convertQuote).toHaveBeenCalledWith('t1', 'q1'));
		expect(await screen.findByText('Converted')).toBeVisible();
	});

	it('shows empty state when no quotes', async () => {
		financeMock.listQuotes.mockResolvedValue([]);
		render(QuotesPage);
		expect(await screen.findByText('No quotes yet.')).toBeVisible();
	});
});
