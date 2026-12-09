import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '$app/state';
import { HttpError } from '#lib/errors.ts';
import { tenantRole } from '#lib/stores/role.ts';
import { writableModules } from '#lib/stores/moduleWrite.ts';

const mocks = vi.hoisted(() => ({
	api: { requestModule: vi.fn(), fetchModuleFile: vi.fn(), listContacts: vi.fn(), getMyTenants: vi.fn() },
	finance: { listAccounts: vi.fn() },
	saveBlob: vi.fn(),
	confirm: vi.fn()
}));
vi.mock('#lib/api.ts', () => ({ api: mocks.api }));
vi.mock('../api.ts', () => ({ financeApi: mocks.finance, financeBase: (t: string) => `/api/v1/tenants/${t}/modules/finance` }));
vi.mock('#lib/utils/saveBlob.ts', () => ({ saveBlob: mocks.saveBlob }));
vi.mock('#lib/stores/confirm.svelte.ts', () => ({ confirmAction: mocks.confirm }));
vi.mock('#lib/stores/role.ts', async () => {
	const { writable } = await import('svelte/store');
	return { tenantRole: writable<string | null>(null), getMemberships: () => mocks.api.getMyTenants() };
});

import GroupsPage from './+page.svelte';
import SettingsPage from './[groupID]/+page.svelte';
import ReportsPage from './[groupID]/reports/+page.svelte';

const base = '/api/v1/tenants/f1/modules/finance/groups';
const memberships = [
	{ tenant: { id: 'f1', name: 'North LLP' }, role: 'owner' },
	{ tenant: { id: 'f2', name: 'South LLP' }, role: 'owner' },
	{ tenant: { id: 'f3', name: 'Viewer Firm' }, role: 'viewer' }
];
const group = { id: 'g1', name: 'Holdings', reporting_currency: 'CAD', firms: [{ tenant_id: 'f1', base_currency: 'CAD' }, { tenant_id: 'f2', base_currency: 'USD' }] };
const config = {
	unsupported_structure: false, unsupported_structure_reason: '',
	account_maps: null, contact_maps: null,
	intercompany_accounts: [{ TenantID: 'f1', AccountID: 'a1', Kind: 'receivable' }],
	rates: [{ FromCurrency: 'USD', ToCurrency: 'CAD', RateType: 'closing', RateDate: '2026-03-31', Rate: '1.35', Source: 'Bank of Canada' }]
};
const row = (code: string, source: object, translated: object, consolidated: string | null) => ({ kind: 'account', code, name: 'Cash', type: 'ASSET', source, translated, elimination: '0', adjustment: '0', consolidated });
const draft = {
	group_id: 'g1', report: 'consolidated-trial-balance', start_date: '2026-01-01', end_date: '2026-03-31', reporting_currency: 'CAD', status: 'draft',
	firms: [{ tenant_id: 'f1', name: 'North LLP', base_currency: 'CAD', source_reports: [] }, { tenant_id: 'f2', name: 'South LLP', base_currency: 'USD', source_reports: [] }],
	issues: [{ kind: 'missing_rate', firm_id: 'f2', detail: 'average rate USD/CAD on 2026-03-31' }, { kind: 'unmatched', firm_id: 'f1', detail: 'receivable/payable intercompany pair' }],
	rates: [{ firm_id: 'f2', from_currency: 'USD', to_currency: 'CAD', rate_type: 'average', rate_date: '2026-03-31', rate: null, status: 'missing_rate' },
		{ firm_id: 'f2', from_currency: 'USD', to_currency: 'CAD', rate_type: 'closing', rate_date: '2026-03-31', rate: '1.35', source: 'Bank of Canada', rate_id: 'r1', status: 'ok' }],
	intercompany_pairs: [{ mapping: 'receivable/payable', firm_a: 'f1', account_a: 'a1', amount_a: '100', amount_b: null, difference: null, status: 'unmatched' }],
	eliminations: [], adjustments: [],
	statement: { rows: [row('1000', { f1: '100', f2: '0' }, { f1: '100', f2: null }, null)], total_debits: null, total_credits: null, balanced: false }
};

function deferred<T>() {
	let resolve!: (v: T) => void;
	return { promise: new Promise<T>((done) => (resolve = done)), resolve };
}
function route(map: Record<string, unknown>) {
	mocks.api.requestModule.mockImplementation(async (method: string, path: string) => {
		const key = `${method} ${path.split('?')[0]}`;
		if (!(key in map)) throw new Error('unexpected ' + key);
		const v = map[key];
		if (v instanceof Error) throw v;
		return v;
	});
}

beforeEach(() => {
	tenantRole.set('owner');
	writableModules.set(new Set(['finance']));
	mocks.api.getMyTenants.mockResolvedValue(memberships);
	mocks.api.listContacts.mockResolvedValue([{ id: 'c1', name: 'South LLP (contact)' }]);
	mocks.finance.listAccounts.mockResolvedValue([{ id: 'a1', code: '1200', name: 'Intercompany receivable' }]);
	mocks.confirm.mockResolvedValue(true);
});
afterEach(() => { cleanup(); vi.resetAllMocks(); });

describe('Reporting groups list', () => {
	beforeEach(() => { page.url = new URL('http://localhost/finance/groups?tenant=f1'); page.params = {}; });

	it('shows loading, then groups, and offers only firms the person owns', async () => {
		const list = deferred<unknown>();
		mocks.api.requestModule.mockReturnValueOnce(list.promise);
		render(GroupsPage);
		expect(screen.getByRole('status')).toHaveTextContent('Loading reporting groups');
		list.resolve([group]);
		expect(await screen.findByText('Holdings')).toBeVisible();
		expect(screen.getByText('North LLP, South LLP')).toBeVisible();
		expect(screen.getByLabelText('North LLP', { selector: '#group-new-f1' })).toBeInTheDocument();
		expect(screen.queryByText('Viewer Firm')).toBeNull();
	});

	it('creates, renames and deletes a group through the API', async () => {
		route({ [`GET ${base}`]: [group], [`POST ${base}`]: group, [`PUT ${base}/g1`]: group, [`DELETE ${base}/g1`]: undefined });
		render(GroupsPage);
		await screen.findByText('Holdings');
		await fireEvent.input(screen.getByLabelText('Name', { selector: '#group-name' }), { target: { value: 'New group' } });
		await fireEvent.click(screen.getByLabelText('North LLP', { selector: '#group-new-f1' }));
		await fireEvent.click(screen.getByLabelText('South LLP', { selector: '#group-new-f2' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Create group' }));
		await waitFor(() => expect(mocks.api.requestModule).toHaveBeenCalledWith('POST', base, { name: 'New group', reporting_currency: 'CAD', firm_ids: ['f1', 'f2'] }));

		await fireEvent.click(screen.getByRole('button', { name: 'Edit Holdings' }));
		await fireEvent.input(screen.getByLabelText('Name', { selector: '#group-edit-name' }), { target: { value: 'Renamed' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(mocks.api.requestModule).toHaveBeenCalledWith('PUT', `${base}/g1`, { name: 'Renamed', firm_ids: ['f1', 'f2'] }));

		await fireEvent.click(screen.getByRole('button', { name: 'Delete Holdings' }));
		await waitFor(() => expect(mocks.api.requestModule).toHaveBeenCalledWith('DELETE', `${base}/g1`));
	});

	it('shows a refusal generically, without the server text or any firm', async () => {
		route({ [`GET ${base}`]: [], [`POST ${base}`]: new HttpError('Reporting group unavailable: Hidden Firm Inc', 403) });
		render(GroupsPage);
		await screen.findByText('No reporting groups yet.');
		await fireEvent.input(screen.getByLabelText('Name', { selector: '#group-name' }), { target: { value: 'X' } });
		await fireEvent.click(screen.getByLabelText('North LLP', { selector: '#group-new-f1' }));
		await fireEvent.click(screen.getByLabelText('South LLP', { selector: '#group-new-f2' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Create group' }));
		expect(await screen.findByText(/This reporting group is unavailable/)).toBeVisible();
		expect(screen.queryByText(/Hidden Firm/)).toBeNull();
	});

	it('clears group membership names after permission is revoked during a write', async () => {
		route({ [`GET ${base}`]: [group], [`DELETE ${base}/g1`]: new HttpError('South LLP revoked', 403) });
		render(GroupsPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Delete Holdings' }));
		expect(await screen.findByText(/This reporting group is unavailable/)).toBeVisible();
		expect(screen.queryByText(/South LLP/)).toBeNull();
		expect(screen.queryByRole('table')).toBeNull();
	});

	it('hides group changes from anyone but a Finance owner', async () => {
		tenantRole.set('admin');
		route({ [`GET ${base}`]: [group] });
		render(GroupsPage);
		await screen.findByText('Holdings');
		expect(screen.queryByRole('button', { name: 'Create group' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Delete Holdings' })).toBeNull();
		expect(screen.getByText(/Only an owner of every member firm/)).toBeVisible();
	});
});

describe('Group consolidation settings', () => {
	beforeEach(() => { page.url = new URL('http://localhost/finance/groups/g1?tenant=f1'); page.params = { groupID: 'g1' }; });

	it('lists settings and saves the whole configuration when a rate is removed or added', async () => {
		route({ [`GET ${base}/g1`]: group, [`GET ${base}/g1/consolidation`]: config, [`PUT ${base}/g1/consolidation`]: undefined });
		render(SettingsPage);
		expect(await screen.findByRole('heading', { name: 'Consolidation settings: Holdings' })).toBeVisible();
		expect(screen.getByText('1200 Intercompany receivable')).toBeVisible();
		expect(screen.getByText('Bank of Canada')).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Remove rate USD/CAD closing 2026-03-31' }));
		await waitFor(() => expect(mocks.api.requestModule).toHaveBeenCalledWith('PUT', `${base}/g1/consolidation`, expect.objectContaining({ rates: [], intercompany_accounts: config.intercompany_accounts })));

		await fireEvent.input(screen.getByLabelText('From currency'), { target: { value: 'usd' } });
		await fireEvent.input(screen.getByLabelText('Date'), { target: { value: '2026-03-31' } });
		await fireEvent.input(screen.getByLabelText('Rate'), { target: { value: '1.36' } });
		await fireEvent.input(screen.getByLabelText('Source'), { target: { value: 'BoC' } });
		await fireEvent.change(screen.getByLabelText('Rate type'), { target: { value: 'average' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add rate' }));
		await waitFor(() => expect(mocks.api.requestModule).toHaveBeenLastCalledWith('PUT', `${base}/g1/consolidation`, expect.objectContaining({
			rates: [{ FromCurrency: 'USD', ToCurrency: 'CAD', RateType: 'average', RateDate: '2026-03-31', Rate: '1.36', Source: 'BoC' }]
		})));
		expect(screen.getByText(/Group adjustments are read-only/)).toBeVisible();
	});

	it('shows a refused group generically and renders no settings', async () => {
		route({ [`GET ${base}/g1`]: new HttpError('Reporting group unavailable', 403), [`GET ${base}/g1/consolidation`]: new HttpError('x', 403) });
		render(SettingsPage);
		expect(await screen.findByText(/This reporting group is unavailable/)).toBeVisible();
		expect(screen.queryByRole('table')).toBeNull();
	});

	it('clears settings after permission is revoked during a save', async () => {
		route({ [`GET ${base}/g1`]: group, [`GET ${base}/g1/consolidation`]: config, [`PUT ${base}/g1/consolidation`]: new HttpError('South LLP revoked', 403) });
		render(SettingsPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Remove rate USD/CAD closing 2026-03-31' }));
		expect(await screen.findByText(/This reporting group is unavailable/)).toBeVisible();
		expect(screen.queryByText(/South LLP/)).toBeNull();
		expect(screen.queryByRole('table')).toBeNull();
	});

	it('is read-only for a non-owner', async () => {
		tenantRole.set('accountant');
		route({ [`GET ${base}/g1`]: group, [`GET ${base}/g1/consolidation`]: config });
		render(SettingsPage);
		await screen.findByText('Bank of Canada');
		expect(screen.queryByRole('button', { name: 'Add rate' })).toBeNull();
		expect(screen.queryByRole('button', { name: /Remove rate/ })).toBeNull();
	});
});

describe('Consolidated reports', () => {
	const path = `${base}/g1/reports/consolidated-trial-balance?as_of_date=2026-03-31`;
	beforeEach(() => { page.url = new URL('http://localhost/finance/groups/g1/reports?tenant=f1'); page.params = { groupID: 'g1' }; });

	async function open() {
		render(ReportsPage);
		await fireEvent.input(screen.getByLabelText('As of'), { target: { value: '2026-03-31' } });
		await waitFor(() => expect(mocks.api.requestModule).toHaveBeenCalledWith('GET', path));
	}

	it('shows loading, then a draft banner listing each issue and the management note', async () => {
		const pending = deferred<unknown>();
		mocks.api.requestModule.mockReturnValue(pending.promise);
		render(ReportsPage);
		expect(screen.getByRole('status')).toHaveTextContent('Loading report');
		expect(screen.getByText('Management reports')).toBeVisible();
		expect(screen.getByRole('link', { name: 'Read the v1 limitations' })).toHaveAttribute('href', expect.stringContaining('adr-014'));
		pending.resolve(draft);
		expect(await screen.findByText('Draft: not consolidated')).toBeVisible();
		expect(screen.getByText(/missing rate: average rate USD\/CAD on 2026-03-31/)).toBeVisible();
		expect(screen.getByText(/unmatched: receivable\/payable intercompany pair/)).toBeVisible();
		expect(screen.getAllByText('Bank of Canada').length).toBeGreaterThan(0);
		expect(screen.getByRole('columnheader', { name: 'South LLP translated (CAD)' })).toBeVisible();
		expect(screen.getByRole('link', { name: 'South LLP trial balance' })).toHaveAttribute('href', expect.stringContaining('as_of_date=2026-03-31'));
		expect(screen.getByRole('link', { name: 'South LLP income statement' })).toHaveAttribute('href', expect.stringContaining('start_date=2026-01-01&end_date=2026-03-31'));
	});

	it('shows a missing value as an em dash with a label, never as 0', async () => {
		mocks.api.requestModule.mockResolvedValue({ ...draft, statement: { rows: [row('1000', { f1: '100' }, { f1: '100', f2: null }, null)] } });
		await open();
		const cell = await screen.findByLabelText('No value: 1000 Cash, South LLP CAD');
		expect(cell).toHaveTextContent('—');
		expect(screen.getByLabelText('No value: 1000 Cash, South LLP')).toHaveTextContent('—');
		expect(screen.getByLabelText('No value: 1000 Cash, Consolidated')).toHaveTextContent('—');
		expect(screen.getByRole('rowheader', { name: '1000 Cash' }).closest('tr')).not.toHaveTextContent(/\b0\.00\b/);
	});

	it('exports each format the API supports for the same period', async () => {
		mocks.api.requestModule.mockResolvedValue(draft);
		const blob = new Blob(['x']);
		mocks.api.fetchModuleFile.mockResolvedValue(blob);
		await open();
		await screen.findByText('Draft: not consolidated');
		for (const format of ['csv', 'xlsx', 'pdf']) {
			await fireEvent.click(screen.getByRole('button', { name: 'Export ' + format.toUpperCase() }));
			await waitFor(() => expect(mocks.api.fetchModuleFile).toHaveBeenCalledWith(path + '&format=' + format));
			await waitFor(() => expect(mocks.saveBlob).toHaveBeenCalledWith(blob, `consolidated-trial-balance-2026-01-01_2026-03-31.${format}`));
		}
	});

	it('clears prior report data when an export is refused', async () => {
		mocks.api.requestModule.mockResolvedValue(draft);
		mocks.api.fetchModuleFile.mockRejectedValue(new HttpError('South LLP lost access', 403));
		await open();
		await fireEvent.click(await screen.findByRole('button', { name: 'Export CSV' }));
		expect(await screen.findByText(/This reporting group is unavailable/)).toBeVisible();
		expect(screen.queryByText(/South LLP/)).toBeNull();
		expect(screen.queryByRole('table')).toBeNull();
	});

	it('shows a refused report generically, without firm names or amounts', async () => {
		mocks.api.requestModule.mockRejectedValue(new HttpError('Reporting group unavailable: South LLP 100.00', 403));
		await open();
		expect(await screen.findByText(/This reporting group is unavailable/)).toBeVisible();
		expect(screen.queryByText(/South LLP/)).toBeNull();
		expect(screen.queryByRole('button', { name: 'Export CSV' })).toBeNull();
	});

	it('asks for a start and end for the income statement', async () => {
		mocks.api.requestModule.mockResolvedValue({ ...draft, report: 'consolidated-income-statement', statement: { revenue: [], expenses: [] } });
		render(ReportsPage);
		await fireEvent.change(screen.getByLabelText('Report'), { target: { value: 'consolidated-income-statement' } });
		await fireEvent.input(screen.getByLabelText('From'), { target: { value: '2026-01-01' } });
		await fireEvent.input(screen.getByLabelText('Through'), { target: { value: '2026-03-31' } });
		await waitFor(() => expect(mocks.api.requestModule).toHaveBeenCalledWith('GET', `${base}/g1/reports/consolidated-income-statement?start_date=2026-01-01&end_date=2026-03-31`));
	});
});
