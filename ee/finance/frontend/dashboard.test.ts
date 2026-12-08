import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, within } from '@testing-library/svelte';
import { page } from '$app/state';
import { api } from '#lib/api.ts';
import { HttpError } from '#lib/errors.ts';
import DashboardPage from './+page.svelte';

vi.mock('#lib/api.ts', () => ({ api: { requestModule: vi.fn() } }));

const months = Array.from({ length: 12 }, (_, i) => {
	const month = `2026-${String(i + 1).padStart(2, '0')}`;
	return { month, start_date: `${month}-01`, end_date: `${month}-28`, partial: i === 11, revenue: String(100 + i), expenses: '40', net_income: String(60 + i), net_cash: String(i - 3) };
});
const sample = {
	as_of_date: '2026-12-15', start_date: '2026-01-01', currency: 'CAD',
	cards: { cash: '1500', receivables: '256.4', payables: '56.5', overdue_receivables: '53', net_income_mtd: '71' },
	months,
	top_customers: [{ contact_id: 'c1', contact_name: 'Acme Ltd', sales: '200' }],
	recent_activity: [{ entry_id: 'e1', entry_number: 'JE-00007', entry_date: '2026-12-02', description: 'Payment PMT-00001', source_type: 'PAYMENT', status: 'POSTED', amount: '60' }],
	restricted: []
};

const forecast = {
	as_of_date: '2026-12-15', currency: 'CAD', opening_cash: '1500',
	weeks: Array.from({ length: 13 }, (_, i) => ({ week: i + 1, start_date: '', end_date: `w${i + 1}`, opening_cash: '0', receipts: '0', payments: '0',
		expected_receipts: '0', expected_payments: '0', closing_cash: String(1500 + 10 * (i + 1)), closing_with_expected: String(1600 + 10 * (i + 1)) }))
};
const serve = (path: string) => Promise.resolve(path.includes('/cash-forecast') ? forecast : sample);

describe('Finance dashboard', () => {
	beforeEach(() => { page.url = new URL('http://localhost/finance?tenant=firm1'); });
	afterEach(() => { cleanup(); vi.resetAllMocks(); });

	it('shows cards, both charts with data tables, top customers and recent activity', async () => {
		vi.mocked(api.requestModule).mockImplementation((_m, path) => serve(path) as never);
		render(DashboardPage);
		expect(await screen.findByText('$256.40')).toBeVisible();
		expect(api.requestModule).toHaveBeenCalledWith('GET', '/api/v1/tenants/firm1/modules/finance/dashboard');
		expect(screen.getByText('Overdue receivables').nextElementSibling?.textContent).toBe('$53.00');
		expect(screen.getByRole('img', { name: 'Revenue and expenses by month' })).toBeInTheDocument();
		expect(screen.getByRole('img', { name: 'Net cash change by month' })).toBeInTheDocument();

		const bars = screen.getByRole('table', { name: 'Revenue and expenses by month' });
		expect(within(bars).getAllByRole('row')).toHaveLength(13);
		const partial = within(bars).getByRole('rowheader', { name: '2026-12 (to 2026-12-28)' }).closest('tr')!;
		expect(within(partial).getAllByRole('cell').map((cell) => cell.textContent)).toEqual(['$111.00', '$40.00']);
		const cash = screen.getByRole('table', { name: 'Net cash change by month' });
		expect(within(cash).getByRole('rowheader', { name: '2026-01' }).nextElementSibling?.textContent).toBe('-$3.00');

		const projected = await screen.findByRole('table', { name: '13-week cash forecast' });
		expect(api.requestModule).toHaveBeenCalledWith('GET', '/api/v1/tenants/firm1/modules/finance/reports/cash-forecast?as_of_date=2026-12-15');
		expect(within(projected).getAllByRole('row')).toHaveLength(15);
		expect(within(within(projected).getByRole('rowheader', { name: '2026-12-15 (actual)' }).closest('tr')!).getAllByRole('cell').map((c) => c.textContent)).toEqual(['$1,500.00', '$1,500.00']);
		expect(within(within(projected).getByRole('rowheader', { name: 'w13' }).closest('tr')!).getAllByRole('cell').map((c) => c.textContent)).toEqual(['$1,630.00', '$1,730.00']);

		expect(within(screen.getByRole('table', { name: 'Top customers' })).getByText('Acme Ltd')).toBeInTheDocument();
		expect(within(screen.getByRole('table', { name: 'Recent activity' })).getByText('JE-00007')).toBeInTheDocument();
	});

	it('shows empty states for a firm with no activity', async () => {
		vi.mocked(api.requestModule).mockImplementation((_m, path) => (path.includes('/cash-forecast') ? Promise.resolve(forecast) : Promise.resolve({ ...sample, top_customers: [], recent_activity: [] })) as never);
		render(DashboardPage);
		expect(await screen.findByText('No sales in this period.')).toBeVisible();
		expect(screen.getByText('No posted activity yet.')).toBeVisible();
	});

	it('withholds only the restricted sections', async () => {
		const partial = {
			...sample,
			cards: { ...sample.cards, receivables: null, overdue_receivables: null, net_income_mtd: null },
			months: months.map((month) => ({ ...month, revenue: null, expenses: null, net_income: null })),
			top_customers: null,
			restricted: ['income', 'receivables', 'top_customers']
		};
		vi.mocked(api.requestModule).mockImplementation((_m, path) => Promise.resolve(path.includes('/cash-forecast') ? forecast : partial) as never);
		render(DashboardPage);
		expect(await screen.findAllByText('Restricted')).toHaveLength(3);
		expect(screen.getByText('Net income, month to date').nextElementSibling?.textContent).toBe('Restricted');
		expect(screen.getByText('Receivables').nextElementSibling?.textContent).toBe('Restricted');
		expect(screen.getByText('Overdue receivables').nextElementSibling?.textContent).toBe('Restricted');
		expect(screen.getByText('Payables').nextElementSibling?.textContent).toBe('$56.50');
		expect(screen.queryByRole('img', { name: 'Revenue and expenses by month' })).toBeNull();
		expect(screen.getByRole('img', { name: 'Net cash change by month' })).toBeInTheDocument();
		expect(screen.queryByRole('table', { name: 'Top customers' })).toBeNull();
		expect(screen.getAllByText("Hidden because it includes entries on matters you don't have access to.")).toHaveLength(2);
		expect(within(screen.getByRole('table', { name: 'Recent activity' })).getByText('JE-00007')).toBeInTheDocument();
		expect(screen.queryByRole('alert')).toBeNull();
	});
	it('keeps the dashboard when only the forecast is refused', async () => {
		vi.mocked(api.requestModule).mockImplementation((_m, path) => (path.includes('/cash-forecast')
			? Promise.reject(new HttpError('Report unavailable for your access level', 403)) : Promise.resolve(sample)) as never);
		render(DashboardPage);
		expect(await screen.findByText(/Cash forecast unavailable/)).toBeVisible();
		expect(screen.getByText('$256.40')).toBeVisible();
		expect(screen.queryByRole('img', { name: '13-week cash forecast' })).toBeNull();
	});

	it('shows only the error when the dashboard is refused', async () => {
		vi.mocked(api.requestModule).mockRejectedValue(new HttpError('Report unavailable for your access level', 403));
		render(DashboardPage);
		expect(await screen.findByRole('alert')).toBeVisible();
		expect(screen.queryByRole('table')).toBeNull();
		expect(screen.queryByText('Cash')).toBeNull();
	});
});
