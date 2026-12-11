import { afterEach, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { load as loadMatter } from '../../routes/matters/[matterID]/+page';
import MatterPage from '../../routes/matters/[matterID]/+page.svelte';
import { todayInTimezone } from '../../lib/workflows/labels.ts';

const api = vi.hoisted(() => ({
	getTenant: vi.fn(), getMatter: vi.fn(), listMatterActivity: vi.fn(),
	getContact: vi.fn(), getMyTenants: vi.fn(), listMatterTasks: vi.fn(),
}));
vi.mock('#lib/api.ts', () => ({ api }));

// mockReset (not clearAllMocks): mockResolvedValue defaults and Once chains must not leak across tests.
afterEach(() => { cleanup(); Object.values(api).forEach((fn) => fn.mockReset()); });

const setup = (matter: Record<string, unknown>) => {
	api.getTenant.mockResolvedValue({});
	api.getMatter.mockResolvedValue(matter);
	api.listMatterActivity.mockResolvedValue([]);
	api.getMyTenants.mockResolvedValue([]);
	api.listMatterTasks.mockResolvedValue({ items: [], total: 0, limit: 5, offset: 0 });
	return loadMatter({
		params: { matterID: matter.id as string },
		depends: () => {},
		url: new URL('https://example.test/matters/m1?tenant=t1'),
	} as unknown as Parameters<typeof loadMatter>[0]);
};

it('shows Matter details by default and fetches client details only when that tab opens', async () => {
	api.getContact.mockResolvedValue({
		id: 'c1', name: 'Example Co.', email: 'client@example.test',
		contact_type: 'CUSTOMER', country_code: 'CA',
	});
	const data = await setup({ id: 'm1', name: 'Lease', reference: 'MAT-1', contact_id: 'c1', client_name: 'Example Co.' });
	render(MatterPage, { data });

	expect(screen.getByRole('tab', { name: 'Matter details' })).toHaveAttribute('aria-selected', 'true');
	expect(screen.getByRole('link', { name: 'Example Co.' })).toHaveAttribute('href', '/contacts/c1/matters?tenant=t1');
	expect(api.getContact).not.toHaveBeenCalled();

	fireEvent.click(screen.getByRole('tab', { name: 'Client details' }));
	expect(await screen.findByRole('link', { name: 'Example Co.' })).toHaveAttribute('href', '/contacts/c1/matters?tenant=t1');
	expect(await screen.findByText('client@example.test')).toBeInTheDocument();
	// Only persisted fields render; nothing is invented for absent values.
	expect(screen.queryByText('Phone')).toBeNull();
	expect(screen.queryByText('Address')).toBeNull();
	expect(api.getContact).toHaveBeenCalledWith('t1', 'c1');
});

it('recovers from a failed client fetch without leaving the matter page', async () => {
	api.getContact.mockRejectedValueOnce(new Error('offline'))
		.mockResolvedValueOnce({ id: 'c1', name: 'Example Co.', phone: '555-0100', contact_type: 'CUSTOMER', country_code: 'CA' });
	const data = await setup({ id: 'm1', name: 'Lease', contact_id: 'c1', client_name: 'Example Co.' });
	render(MatterPage, { data });

	fireEvent.click(screen.getByRole('tab', { name: 'Client details' }));
	const clientAlert = await screen.findByText('Client details could not be loaded.');
	// The client alert owns its retry; WorkspaceFiles may show its own error alert beside it.
	fireEvent.click(within(clientAlert.closest('p') as HTMLElement).getByRole('button', { name: 'Try Again' }));
	expect(await screen.findByText('555-0100')).toBeInTheDocument();
	expect(screen.getByRole('heading', { name: 'Lease' })).toBeInTheDocument();
});

it('shows an empty state instead of fetching when no client is linked', async () => {
	const data = await setup({ id: 'm1', name: 'Ghost matter', contact_id: '' });
	render(MatterPage, { data });

	fireEvent.click(screen.getByRole('tab', { name: 'Client details' }));
	expect(await screen.findByText('No client linked to this matter.')).toBeInTheDocument();
	expect(api.getContact).not.toHaveBeenCalled();
});

const undated = (n: string): Record<string, unknown> => ({ id: n, title: 'Task ' + n, matter_id: 'm1', due_date: null });

it('fetches upcoming dated incomplete tasks matter-wide, beyond the general top-5', async () => {
	const data = await setup({ id: 'm1', name: 'Lease', reference: 'MAT-1', contact_id: '' });
	// Completed tasks are excluded by the incomplete filter, not by client code.
	// Filter-aware dispatch: the upcoming slice never consumes the general preview's result.
	const generalPage = { items: ['a', 'b', 'c', 'd', 'e'].map(undated), total: 9, limit: 5, offset: 0 };
	const upcomingPage = {
		items: [
			{ id: 't9', title: 'Serve affidavit', matter_id: 'm1', due_date: '2026-12-20' },
			{ id: 't10', title: 'File response', matter_id: 'm1', due_date: '2026-12-24' },
		],
		total: 3, limit: 5, offset: 0,
	};
	api.listMatterTasks.mockImplementation((_tenant, _matterId, filter: { due_after?: string }) =>
		Promise.resolve(filter.due_after ? upcomingPage : generalPage));
	render(MatterPage, { data });

	const upcoming = await screen.findByRole('region', { name: 'Upcoming task due dates' });
	const today = todayInTimezone(undefined);
	// General preview: incomplete only, no date floor. Upcoming slice: incomplete + dated from today.
	expect(api.listMatterTasks).toHaveBeenCalledWith('t1', 'm1', { incomplete: true, limit: 5 });
	expect(api.listMatterTasks).toHaveBeenCalledWith('t1', 'm1', { incomplete: true, due_after: today, limit: 5 });
	// Distinct dated tasks surface even though the general top-5 is full of undated ones.
	expect(within(upcoming).getByRole('link', { name: 'Serve affidavit' })).toHaveAttribute('href', '/boards?matter=m1&task=t9&tenant=t1');
	expect(within(upcoming).getByText('File response')).toBeInTheDocument();
	expect(within(upcoming).getByText('Dated incomplete tasks only, not legal limitation dates.')).toBeInTheDocument();
	// The upcoming slice reports its remaining count beyond the visible five too.
	expect(within(upcoming).getByRole('link', { name: 'All tasks on the board' })).toHaveAttribute('href', '/boards?matter=m1&tenant=t1');
	expect(within(upcoming).getByText('1 more on the board')).toHaveAttribute('href', '/boards?matter=m1&tenant=t1');
});

it('recovers the upcoming due-date list from failure and shows its empty state', async () => {
	const data = await setup({ id: 'm1', name: 'Lease', contact_id: '' });
	let upcomingLoads = 0;
	// Filter-aware dispatch: the retry must land on the upcoming slice, not the general preview.
	api.listMatterTasks.mockImplementation((_tenant, _matterId, filter: { due_after?: string }) => {
		if (!filter.due_after) return Promise.resolve({ items: ['a'].map(undated), total: 1, limit: 5, offset: 0 });
		upcomingLoads++;
		return upcomingLoads === 1
			? Promise.reject(new Error('offline'))
			: Promise.resolve({ items: [], total: 0, limit: 5, offset: 0 });
	});
	render(MatterPage, { data });

	const upcoming = await screen.findByRole('region', { name: 'Upcoming task due dates' });
	const alert = await within(upcoming).findByText('Upcoming tasks could not be loaded.');
	fireEvent.click(within(alert.closest('p') as HTMLElement).getByRole('button', { name: 'Try Again' }));
	expect(await within(upcoming).findByText('No incomplete tasks with upcoming due dates.')).toBeInTheDocument();
	expect(api.listMatterTasks).toHaveBeenCalledTimes(3);
});
