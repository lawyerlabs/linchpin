import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '$app/state';
import Decimal from 'decimal.js';

const { financeMock } = vi.hoisted(() => ({
	financeMock: {
		listRecurring: vi.fn(),
		pauseRecurring: vi.fn(),
		resumeRecurring: vi.fn(),
		generateRecurring: vi.fn()
	}
}));

vi.mock('../api.ts', () => ({ financeApi: financeMock }));

import RecurringPage from './+page.svelte';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';

function makeTemplate(overrides: object = {}) {
	return {
		id: 'ri1',
		tenant_id: 't1',
		name: 'Monthly retainer',
		contact_id: 'c1',
		contact_name: 'Acme Corp',
		invoice_type: 'SALES',
		currency: 'CAD',
		frequency: 'MONTHLY',
		start_date: '2026-01-01T00:00:00Z',
		next_generation_date: '2026-02-01T00:00:00Z',
		payment_terms_days: 14,
		is_active: true,
		generated_count: 1,
		lines: [],
		...overrides
	};
}

describe('Finance recurring page', () => {
	beforeEach(() => {
		page.url = new URL('http://localhost/finance/recurring-invoices?tenant=t1');
		tenantRole.set('owner');
		writableModules.set(new Set(['finance']));
		financeMock.listRecurring.mockResolvedValue([makeTemplate()]);
		financeMock.pauseRecurring.mockResolvedValue(undefined);
		financeMock.resumeRecurring.mockResolvedValue(undefined);
		financeMock.generateRecurring.mockResolvedValue({
			recurring_invoice_id: 'ri1',
			generated_invoice_id: 'inv-new',
			generated_invoice_number: 'INV-00002',
			status: 'generated',
			email_status: 'SKIPPED'
		});
	});
	afterEach(() => {
		cleanup();
		vi.clearAllMocks();
	});

	it('renders template list', async () => {
		render(RecurringPage);
		await waitFor(() => expect(screen.getByText('Monthly retainer')).toBeInTheDocument());
		expect(screen.getByText('Acme Corp')).toBeInTheDocument();
		expect(screen.getByText('Monthly')).toBeInTheDocument();
		expect(screen.getByText('Active')).toBeInTheDocument();
		expect(screen.getByText('2026-02-01')).toBeInTheDocument();
	});

	it('shows loading state then table', async () => {
		render(RecurringPage);
		expect(screen.getByRole('status')).toBeInTheDocument();
		await waitFor(() => expect(screen.queryByRole('status')).not.toBeInTheDocument());
	});

	it('generate button calls api and shows result', async () => {
		render(RecurringPage);
		await waitFor(() => screen.getByLabelText('Generate invoice for Monthly retainer'));
		await fireEvent.click(screen.getByLabelText('Generate invoice for Monthly retainer'));
		await waitFor(() => expect(financeMock.generateRecurring).toHaveBeenCalledWith('t1', 'ri1'));
		await waitFor(() => expect(screen.getByText(/INV-00002/)).toBeInTheDocument());
	});

	it('pause button calls api', async () => {
		render(RecurringPage);
		await waitFor(() => screen.getByLabelText('Pause Monthly retainer'));
		await fireEvent.click(screen.getByLabelText('Pause Monthly retainer'));
		await waitFor(() => expect(financeMock.pauseRecurring).toHaveBeenCalledWith('t1', 'ri1'));
	});

	it('resume button shown for paused template', async () => {
		financeMock.listRecurring.mockResolvedValue([makeTemplate({ is_active: false })]);
		render(RecurringPage);
		await waitFor(() => screen.getByLabelText('Resume Monthly retainer'));
		await fireEvent.click(screen.getByLabelText('Resume Monthly retainer'));
		await waitFor(() => expect(financeMock.resumeRecurring).toHaveBeenCalledWith('t1', 'ri1'));
	});

	it('hides action buttons for viewers without write access', async () => {
		writableModules.set(new Set([]));
		render(RecurringPage);
		await waitFor(() => screen.getByText('Monthly retainer'));
		expect(screen.queryByLabelText('Generate invoice for Monthly retainer')).not.toBeInTheDocument();
	});

	it('shows empty state', async () => {
		financeMock.listRecurring.mockResolvedValue([]);
		render(RecurringPage);
		await waitFor(() => expect(screen.getByText('No recurring invoice templates found.')).toBeInTheDocument());
	});
});
