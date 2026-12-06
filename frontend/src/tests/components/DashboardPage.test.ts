import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import { HttpError } from '#lib/errors.ts';
import * as m from '#lib/paraglide/messages.js';
import type { TenantMembership } from '#lib/api.ts';

const { apiMock } = vi.hoisted(() => ({
	apiMock: {
		getMyTenants: vi.fn(),
		getDashboardSummary: vi.fn(),
		getRevenueExpenseChart: vi.fn(),
		getCashFlowAnalytics: vi.fn(),
		listDeadlines: vi.fn(),
		listTasks: vi.fn(),
		listWorkspaceMatters: vi.fn()
	}
}));

vi.mock('#lib/api.ts', async () => {
	const actual = await vi.importActual<typeof import('#lib/api.ts')>('#lib/api.ts');
	return {
		...actual,
		api: apiMock
	};
});

vi.mock('$app/state', () => ({
	page: { url: new URL('http://localhost/dashboard?tenant=tenant-1') }
}));

vi.mock('$app/navigation', () => ({
	goto: vi.fn()
}));

import DashboardPage from '../../routes/dashboard/+page.svelte';

const membership: TenantMembership = {
	tenant: {
		id: 'tenant-1',
		name: 'Synthetic Corp',
		slug: 'synthetic-corp',
		schema_name: 'tenant_synthetic',
		settings: {
			country_code: 'CA',
			timezone: 'America/Toronto',
			date_format: 'YYYY-MM-DD'
		},
		is_active: true,
		onboarding_completed: true,
		created_at: '2026-01-01T00:00:00Z',
		updated_at: '2026-01-01T00:00:00Z'
	},
	role: 'owner',
	is_default: true
};

describe('DashboardPage states', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		vi.clearAllMocks();
		apiMock.listDeadlines.mockResolvedValue({ items: [], total: 0, limit: 5, offset: 0 });
		apiMock.listTasks.mockResolvedValue({ items: [], total: 0, limit: 5, offset: 0 });
		apiMock.listWorkspaceMatters.mockResolvedValue([]);
	});

	afterEach(() => {
		cleanup();
	});

	it('renders the empty organization state when the user has no tenants', async () => {
		apiMock.getMyTenants.mockResolvedValue([]);

		render(DashboardPage);

		await screen.findByRole('heading', { name: m.dashboard_welcome() });
		expect(screen.getByText(m.dashboard_createFirst())).toBeInTheDocument();
		expect(screen.queryByRole('alert')).not.toBeInTheDocument();
	});

	it('displays an operator-visible alert when loading organizations fails', async () => {
		apiMock.getMyTenants.mockRejectedValue(new HttpError('Dashboard service unavailable', 500));

		render(DashboardPage);

		const alert = await screen.findByRole('alert');
		expect(alert).toHaveTextContent(m.errors_serverError());
	});

	it('keeps Today practice panels and skips Finance requests in practice-only mode', async () => {
		apiMock.getMyTenants.mockResolvedValue([membership]);

		render(DashboardPage);

		expect(await screen.findByRole('region', { name: 'Due & overdue' })).toBeVisible();
		expect(screen.queryByRole('heading', { name: 'Finance' })).not.toBeInTheDocument();
		expect(apiMock.getDashboardSummary).not.toHaveBeenCalled();
		expect(apiMock.getRevenueExpenseChart).not.toHaveBeenCalled();
		expect(apiMock.getCashFlowAnalytics).not.toHaveBeenCalled();
	});

});
