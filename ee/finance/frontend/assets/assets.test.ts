import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '$app/state';
import Decimal from 'decimal.js';

const { financeMock } = vi.hoisted(() => ({
	financeMock: {
		listAssets: vi.fn(),
		createAsset: vi.fn(),
		activateAsset: vi.fn()
	}
}));

vi.mock('../api.ts', () => ({ financeApi: financeMock }));

import AssetsPage from './+page.svelte';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';

function makeAsset(overrides: object = {}) {
	return {
		id: 'a1',
		tenant_id: 't1',
		asset_number: 'FA-00001',
		name: 'Office Laptop',
		status: 'DRAFT',
		purchase_date: '2026-01-01T00:00:00Z',
		purchase_cost: new Decimal('1200'),
		residual_value: new Decimal('0'),
		accumulated_depreciation: new Decimal('0'),
		book_value: new Decimal('1200'),
		disposal_proceeds: new Decimal('0'),
		depreciation_method: 'STRAIGHT_LINE',
		useful_life_months: 60,
		created_at: '2026-01-01T00:00:00Z',
		updated_at: '2026-01-01T00:00:00Z',
		...overrides
	};
}

describe('AssetsPage', () => {
	beforeEach(() => {
		vi.mocked(page).url = new URL('http://localhost/?tenant=t1');
		tenantRole.set('owner');
		writableModules.set(new Set(['finance']));
		financeMock.listAssets.mockResolvedValue([]);
		financeMock.createAsset.mockResolvedValue(makeAsset());
		financeMock.activateAsset.mockResolvedValue(makeAsset({ status: 'ACTIVE' }));
	});

	afterEach(() => {
		cleanup();
		vi.clearAllMocks();
	});

	it('shows empty state when no assets', async () => {
		render(AssetsPage);
		await waitFor(() => expect(screen.getByText(/no fixed assets/i)).toBeInTheDocument());
	});

	it('renders asset rows from API', async () => {
		financeMock.listAssets.mockResolvedValue([makeAsset()]);
		render(AssetsPage);
		await waitFor(() => expect(screen.getByText('FA-00001')).toBeInTheDocument());
		expect(screen.getByText('Office Laptop')).toBeInTheDocument();
		expect(screen.getByText('DRAFT')).toBeInTheDocument();
	});

	it('renders money fields that arrive as JSON strings', async () => {
		// book_value and residual_value match no decimal hint in ApiClient, so they stay strings.
		financeMock.listAssets.mockResolvedValue([
			makeAsset({
				purchase_cost: '1200.5',
				residual_value: '0',
				accumulated_depreciation: '300.25',
				book_value: '900.25',
				disposal_proceeds: '0'
			})
		]);
		render(AssetsPage);
		await waitFor(() => expect(screen.getByText('1200.50')).toBeInTheDocument());
		expect(screen.getByText('900.25')).toBeInTheDocument();
	});

	it('opens create form and submits', async () => {
		render(AssetsPage);
		await waitFor(() => expect(screen.getByText(/add asset/i)).toBeInTheDocument());

		fireEvent.click(screen.getByText(/add asset/i));
		expect(screen.getByLabelText(/name/i)).toBeInTheDocument();

		fireEvent.input(screen.getByLabelText(/name/i), { target: { value: 'Server' } });
		fireEvent.input(screen.getByLabelText(/purchase cost/i), { target: { value: '5000' } });
		fireEvent.click(screen.getByText(/^create$/i));

		await waitFor(() =>
			expect(financeMock.createAsset).toHaveBeenCalledWith(
				't1',
				expect.objectContaining({ name: 'Server', purchase_cost: '5000' })
			)
		);
	});

	it('activate button calls activateAsset', async () => {
		financeMock.listAssets.mockResolvedValue([makeAsset()]);
		render(AssetsPage);
		await waitFor(() => expect(screen.getByText(/activate/i)).toBeInTheDocument());

		fireEvent.click(screen.getByText(/activate/i));
		await waitFor(() =>
			expect(financeMock.activateAsset).toHaveBeenCalledWith('t1', 'a1')
		);
	});
});
