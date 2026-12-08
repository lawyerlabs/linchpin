import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '$app/state';

const { financeMock } = vi.hoisted(() => ({
	financeMock: {
		listTaxCodes: vi.fn(),
		getTaxCodeDefaults: vi.fn(),
		createTaxCode: vi.fn(),
		updateTaxCode: vi.fn()
	}
}));

vi.mock('../api.ts', () => ({ financeApi: financeMock }));

import TaxCodesPage from './+page.svelte';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';
import Decimal from 'decimal.js';

const hst = {
	id: 'tc1',
	code: 'HST',
	name: 'Harmonized Sales Tax',
	kind: 'TAXABLE' as const,
	rate: new Decimal('13'),
	applies_to: 'BOTH' as const,
	itc_percent: new Decimal('0'),
	is_active: true,
	is_system: false
};

const exempt = {
	id: 'tc2',
	code: 'EX',
	name: 'Exempt',
	kind: 'EXEMPT' as const,
	rate: new Decimal('0'),
	applies_to: 'BOTH' as const,
	itc_percent: new Decimal('0'),
	is_active: true,
	is_system: true
};

describe('Finance tax codes page', () => {
	beforeEach(() => {
		page.url = new URL('http://localhost/finance/tax-codes?tenant=t1');
		tenantRole.set('accountant');
		writableModules.set(new Set(['finance']));
		financeMock.listTaxCodes.mockResolvedValue([hst, exempt]);
		financeMock.getTaxCodeDefaults.mockResolvedValue({ accounts: {}, contacts: {} });
		financeMock.createTaxCode.mockResolvedValue({ ...hst, id: 'tc3', code: 'GST' });
		financeMock.updateTaxCode.mockResolvedValue({ ...hst, name: 'HST Updated' });
	});
	afterEach(() => {
		cleanup();
		vi.clearAllMocks();
	});

	it('lists tax codes with rate', async () => {
		render(TaxCodesPage);
		expect(await screen.findByText('HST')).toBeVisible();
		expect(screen.getByText('13%')).toBeVisible();
		expect(screen.getByText('EX')).toBeVisible();
	});

	it('shows create form when user can edit', async () => {
		render(TaxCodesPage);
		await screen.findByText('HST');
		expect(screen.getByRole('heading', { name: 'New tax code' })).toBeVisible();
	});

	it('hides create form when not writable', async () => {
		writableModules.set(new Set());
		render(TaxCodesPage);
		await screen.findByText('HST');
		expect(screen.queryByRole('heading', { name: 'New tax code' })).toBeNull();
	});

	it('hides edit button for system codes', async () => {
		render(TaxCodesPage);
		await screen.findByText('EX');
		expect(screen.queryByRole('button', { name: 'Edit EX' })).toBeNull();
	});

	it('submits create form with correct payload', async () => {
		render(TaxCodesPage);
		await screen.findByText('New tax code');

		await fireEvent.input(screen.getByLabelText('Code'), { target: { value: 'GST' } });
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Goods and Services Tax' } });
		await fireEvent.input(screen.getByLabelText('Rate (%)'), { target: { value: '5' } });
		await fireEvent.submit(screen.getByLabelText('Code').closest('form') as HTMLFormElement);

		expect(financeMock.createTaxCode).toHaveBeenCalledWith(
			't1',
			expect.objectContaining({ code: 'GST', name: 'Goods and Services Tax', rate: '5' })
		);
	});

	it('shows inline error on 400', async () => {
		financeMock.createTaxCode.mockRejectedValue(
			Object.assign(new Error('code and name are required'), { status: 400 })
		);
		render(TaxCodesPage);
		await screen.findByText('New tax code');
		await fireEvent.submit(screen.getByLabelText('Code').closest('form') as HTMLFormElement);

		expect(await screen.findByText('code and name are required')).toBeVisible();
	});

	it('shows inline error on 409 rate conflict', async () => {
		render(TaxCodesPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Edit HST' }));
		financeMock.updateTaxCode.mockRejectedValue(
			Object.assign(new Error("the tax code's rate was changed by someone else; reload it and try again"), { status: 409 })
		);
		await fireEvent.submit(screen.getByLabelText('Name').closest('form') as HTMLFormElement);

		expect(await screen.findByText(/rate was changed by someone else/)).toBeVisible();
	});

	it('shows rate effective-from field only when rate changes', async () => {
		render(TaxCodesPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Edit HST' }));

		expect(screen.queryByLabelText(/effective from/i)).toBeNull();

		const rateInput = screen.getByLabelText('Rate (%)');
		await fireEvent.input(rateInput, { target: { value: '15' } });

		expect(await screen.findByLabelText(/effective from/i)).toBeVisible();
	});

	it('drops late response from previous tenant', async () => {
		let resolveOld!: (v: unknown) => void;
		financeMock.listTaxCodes
			.mockImplementationOnce(() => new Promise((r) => (resolveOld = r)))
			.mockResolvedValueOnce([{ ...hst, code: 'NEW-TC' }]);
		render(TaxCodesPage);
		page.url = new URL('http://localhost/finance/tax-codes?tenant=t2');
		expect(await screen.findByText('NEW-TC')).toBeVisible();
		resolveOld([{ ...hst, code: 'OLD-TC' }]);
		await new Promise((r) => setTimeout(r, 20));

		expect(screen.queryByText('OLD-TC')).toBeNull();
		expect(screen.getByText('NEW-TC')).toBeVisible();
	});
});
