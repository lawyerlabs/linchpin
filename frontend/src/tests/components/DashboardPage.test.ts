import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { goto } from '$app/navigation';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import { HttpError } from '#lib/errors.ts';
import * as m from '#lib/paraglide/messages.js';
import type { TenantMembership } from '#lib/api.ts';
import { openCreateOrg } from '#lib/stores/createOrg.ts';

const { apiMock } = vi.hoisted(() => ({
	apiMock: {
		getMyTenants: vi.fn(),
		getDashboardSummary: vi.fn(),
		getRevenueExpenseChart: vi.fn(),
		getCashFlowAnalytics: vi.fn(),
		listDeadlines: vi.fn(),
		listTasks: vi.fn(),
		listWorkspaceMatters: vi.fn(),
		createTenant: vi.fn(),
		getCurrentUser: vi.fn(),
		updateCurrentUser: vi.fn(),
		completeOnboarding: vi.fn(),
		getTenant: vi.fn(),
		updateTenant: vi.fn(),
		listStarterTemplates: vi.fn(),
		installStarterTemplate: vi.fn()
	}
}));

vi.mock('#lib/api.ts', async () => {
	const actual = await vi.importActual<typeof import('#lib/api.ts')>('#lib/api.ts');
	return {
		...actual,
		api: apiMock
	};
});

vi.mock('$app/state', () => import('../helpers/page.svelte.ts'));

vi.mock('$app/navigation', () => ({
	goto: vi.fn()
}));

import DashboardPage from '../../routes/dashboard/+page.svelte';
import { page, setPageUrl } from '../helpers/page.svelte.ts';

const switchFirm = (id: string) => setPageUrl(`http://localhost/dashboard?tenant=${id}`);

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
		localStorage.clear();
		sessionStorage.clear();
		switchFirm('tenant-1');
		apiMock.listDeadlines.mockResolvedValue({ items: [], total: 0, limit: 5, offset: 0 });
		apiMock.listTasks.mockResolvedValue({ items: [], total: 0, limit: 5, offset: 0 });
		apiMock.listWorkspaceMatters.mockResolvedValue([]);
		apiMock.getCurrentUser.mockResolvedValue({ id: 'u1', email: 'user@example.test', name: 'Synthetic User', created_at: '' });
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

	it('shows the setup wizard instead of Today for an owner of an unfinished tenant', async () => {
		apiMock.getMyTenants.mockResolvedValue([
			{ ...membership, tenant: { ...membership.tenant, onboarding_completed: false } }
		]);

		render(DashboardPage);

		expect(await screen.findByRole('heading', { name: m.practiceOnboarding_title() })).toBeVisible();
		expect(screen.queryByRole('region', { name: 'Due & overdue' })).not.toBeInTheDocument();
	});

	it('never traps a member who cannot edit settings in the wizard', async () => {
		apiMock.getMyTenants.mockResolvedValue([
			{ ...membership, role: 'viewer', tenant: { ...membership.tenant, onboarding_completed: false } }
		]);

		render(DashboardPage);

		expect(await screen.findByRole('region', { name: 'Due & overdue' })).toBeVisible();
		expect(screen.queryByRole('heading', { name: m.practiceOnboarding_title() })).not.toBeInTheDocument();
	});

	it('clicking Create Organization opens the shell dialog via the openCreateOrg store', async () => {
		apiMock.getMyTenants.mockResolvedValue([]);
		openCreateOrg.set(false);

		render(DashboardPage);
		await screen.findByRole('heading', { name: m.dashboard_welcome() });
		expect(get(openCreateOrg)).toBe(false);

		await fireEvent.click(screen.getByRole('button', { name: m.dashboard_createOrganization() }));
		expect(get(openCreateOrg)).toBe(true);
	});

	it('reloads tenants when navigated to an unknown ?tenant= id (shell-created firm)', async () => {
		// First load: empty list. Then URL changes to a new id → guard reloads.
		apiMock.getMyTenants
			.mockResolvedValueOnce([])
			.mockResolvedValueOnce([{ ...membership, tenant: { ...membership.tenant, id: 'tenant-new', onboarding_completed: false } }]);
		vi.mocked(goto).mockImplementation(async (href) => { page.url = new URL(String(href)); });

		render(DashboardPage);
		await screen.findByRole('heading', { name: m.dashboard_welcome() });

		// Simulate layout navigating to new tenant after creation.
		switchFirm('tenant-new');
		await waitFor(() => expect(apiMock.getMyTenants).toHaveBeenCalledTimes(2));
		expect(await screen.findByRole('heading', { name: m.practiceOnboarding_title() })).toBeVisible();
	});

	it('stores the completed tenant in the list and keeps any setup notice after the wizard closes', async () => {
		const unfinished = { ...membership.tenant, onboarding_completed: false };
		const other = { ...membership, is_default: false, tenant: { ...membership.tenant, id: 'tenant-2', name: 'Other Firm' } };
		apiMock.getMyTenants.mockResolvedValue([{ ...membership, tenant: unfinished }, other]);
		apiMock.getCurrentUser.mockRejectedValue(new Error('down'));
		apiMock.completeOnboarding.mockResolvedValue({ success: true });
		apiMock.getTenant.mockResolvedValue({ ...membership.tenant, onboarding_completed: true });
		apiMock.updateTenant.mockResolvedValue(unfinished);
		apiMock.listStarterTemplates.mockResolvedValue([
			{ key: 'contract-review', name: 'Contract review', description: 'd', version: 1, reviewed: false, practice_areas: ['10'], stages: [], tasks: [] }
		]);
		apiMock.installStarterTemplate.mockRejectedValue(new Error('409'));

		render(DashboardPage);
		await fireEvent.click(await screen.findByRole('button', { name: m.practiceOnboarding_profileSkip() }));
		await fireEvent.click(screen.getByRole('button', { name: m.onboarding_continue() }));
		await screen.findByText('Contract review');
		await fireEvent.click(screen.getByRole('button', { name: m.onboarding_continue() }));
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		expect(await screen.findByRole('region', { name: 'Due & overdue' })).toBeVisible();
		expect(screen.getByText(m.practiceOnboarding_starterFailed())).toBeVisible();

		switchFirm('tenant-2');
		await waitFor(() => expect(apiMock.listTasks).toHaveBeenCalledWith('tenant-2', expect.anything()));
		switchFirm('tenant-1');
		await waitFor(() => expect(screen.getByRole('region', { name: 'Due & overdue' })).toBeVisible());
		expect(screen.queryByRole('heading', { name: m.practiceOnboarding_title() })).not.toBeInTheDocument();
	});

	it('a firm switch during the onboarding save keeps the new firm selected', async () => {
		const unfinished = { ...membership.tenant, onboarding_completed: false };
		const other = { ...membership, is_default: false, tenant: { ...membership.tenant, id: 'tenant-2', name: 'Other Firm' } };
		apiMock.getMyTenants.mockResolvedValue([{ ...membership, tenant: unfinished }, other]);
		apiMock.getCurrentUser.mockResolvedValue({ id: 'u1', email: 'user@example.test', name: 'Synthetic User', created_at: '' });
		let resolveComplete!: (v: unknown) => void;
		apiMock.completeOnboarding.mockReturnValue(new Promise((r) => (resolveComplete = r)));
		apiMock.getTenant.mockResolvedValue({ ...membership.tenant, onboarding_completed: true });

		render(DashboardPage);
		await screen.findByDisplayValue('Synthetic User');
		await fireEvent.click(screen.getByRole('button', { name: m.onboarding_continue() }));
		await screen.findByRole('heading', { name: m.practiceOnboarding_practice() });
		await fireEvent.click(screen.getByRole('button', { name: m.onboarding_continue() }));
		await fireEvent.click(await screen.findByRole('button', { name: m.onb_finishWithoutSample() }));
		await waitFor(() => expect(apiMock.completeOnboarding).toHaveBeenCalled());

		switchFirm('tenant-2');
		await waitFor(() => expect(apiMock.listTasks).toHaveBeenCalledWith('tenant-2', expect.anything()));
		vi.mocked(goto).mockClear();
		apiMock.listTasks.mockClear();
		resolveComplete({ success: true });
		await waitFor(() => expect(apiMock.getTenant).toHaveBeenCalled());
		await new Promise((r) => setTimeout(r, 0));

		// Today stays on tenant-2: it is not re-rendered for tenant-1 and the URL is untouched.
		expect(apiMock.listTasks).not.toHaveBeenCalledWith('tenant-1', expect.anything());
		expect(page.url.searchParams.get('tenant')).toBe('tenant-2');
		expect(screen.queryByRole('heading', { name: m.practiceOnboarding_title() })).not.toBeInTheDocument();
		expect(goto).not.toHaveBeenCalled();
		// The cache still learned that tenant-1 finished: switching back shows Today, not the wizard.
		switchFirm('tenant-1');
		await waitFor(() => expect(screen.getByRole('region', { name: 'Due & overdue' })).toBeVisible());
		expect(screen.queryByRole('heading', { name: m.practiceOnboarding_title() })).not.toBeInTheDocument();
	});

	it('welcomes invited staff even when the owner has not finished firm setup', async () => {
		apiMock.getMyTenants.mockResolvedValue([
			{ ...membership, role: 'viewer', tenant: { ...membership.tenant, onboarding_completed: false } }
		]);

		render(DashboardPage);

		expect(await screen.findByRole('region', { name: 'Firm welcome' })).toBeVisible();
	});

	it('finish later sets the wizard aside for this session and offers Resume setup', async () => {
		const unfinished = { ...membership.tenant, onboarding_completed: false };
		apiMock.getMyTenants.mockResolvedValue([{ ...membership, tenant: unfinished }]);
		apiMock.getTenant.mockResolvedValue(unfinished);

		render(DashboardPage);
		await screen.findByDisplayValue('Synthetic User');
		await fireEvent.click(screen.getByRole('button', { name: m.onb_skipLater() }));

		expect(await screen.findByRole('button', { name: m.onb_resumeSetup() })).toBeVisible();
		expect(screen.queryByRole('heading', { name: m.practiceOnboarding_title() })).not.toBeInTheDocument();
		expect(apiMock.completeOnboarding).not.toHaveBeenCalled();

		// A reload in the same session keeps setup set aside.
		cleanup();
		render(DashboardPage);
		await fireEvent.click(await screen.findByRole('button', { name: m.onb_resumeSetup() }));
		expect(await screen.findByRole('heading', { name: m.practiceOnboarding_title() })).toBeVisible();
		expect(screen.queryByRole('button', { name: m.onb_resumeSetup() })).not.toBeInTheDocument();
	});
});
