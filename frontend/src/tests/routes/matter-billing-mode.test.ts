import { afterEach, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { goto } from '$app/navigation';
import { load as loadMatter } from '../../routes/matters/[matterID]/+page';
import MatterPage from '../../routes/matters/[matterID]/+page.svelte';
import { load as loadContactMatter } from '../../routes/contacts/[contactID]/matters/+page';
import ContactMatterPage from '../../routes/contacts/[contactID]/matters/+page.svelte';
import { tenantMatterLabels } from '#lib/stores/role.ts';
import { getMatterLabels } from '#lib/workflows/labels.ts';

const api = vi.hoisted(() => ({
	getTenant: vi.fn(), getMatter: vi.fn(), listMatterActivity: vi.fn(),
	getContact: vi.fn(), listMatters: vi.fn(), listInvoices: vi.fn(),
	getMyTenants: vi.fn(), listMatterTasks: vi.fn(), createMatter: vi.fn(),
}));
vi.mock('#lib/api.ts', () => ({ api }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), invalidate: vi.fn() }));

// mockReset (not clearAllMocks): mockResolvedValue defaults and Once chains must not leak across tests.
afterEach(() => {
	cleanup();
	Object.values(api).forEach((fn) => fn.mockReset());
	tenantMatterLabels.set(getMatterLabels(null));
});

it('serves both matter links without any Finance billing UI', async () => {
	const matter = { id: 'm1', name: 'Practice matter', contact_id: 'c1' };
	const contact = { id: 'c1', name: 'Client' };
	api.getTenant.mockResolvedValue({});
	api.getMatter.mockResolvedValue(matter);
	api.getContact.mockResolvedValue(contact);
	api.listMatters.mockResolvedValue([matter]);
	api.listMatterActivity.mockResolvedValue([]);
	api.getMyTenants.mockResolvedValue([]);
	api.listMatterTasks.mockResolvedValue({ items: [], total: 0, limit: 5, offset: 0 });

	const pageData = await loadMatter({ params: { matterID: 'm1' }, depends: () => {}, url: new URL('https://example.test/matters/m1?tenant=t1') } as unknown as Parameters<typeof loadMatter>[0]);
	const page = render(MatterPage, { data: pageData });
	expect(screen.getByRole('heading', { name: matter.name })).toBeInTheDocument();
	expect(screen.queryByRole('link', { name: 'Billing' })).toBeNull();
	page.unmount();

	const contactData = await loadContactMatter({ params: { contactID: 'c1' }, url: new URL('https://example.test/contacts/c1/matters?tenant=t1&matter=m1') } as Parameters<typeof loadContactMatter>[0]);
	render(ContactMatterPage, { data: contactData });
	expect(screen.getByRole('heading', { name: matter.name })).toBeInTheDocument();
	// Label-aware, lowercased mid-sentence
	expect(screen.getByRole('link', { name: 'Open full matter view' })).toHaveAttribute('href', '/matters/m1?tenant=t1');
	expect(screen.queryByRole('heading', { name: 'Invoices' })).toBeNull();
});

it('shows empty state when contact has no matters', async () => {
	const contact = { id: 'c1', name: 'Client', is_active: true, contact_type: 'CUSTOMER' };
	api.getContact.mockResolvedValue(contact);
	api.listMatters.mockResolvedValue([]);
	api.getMyTenants.mockResolvedValue([]);

	const data = await loadContactMatter({ params: { contactID: 'c1' }, url: new URL('https://example.test/contacts/c1/matters?tenant=t1') } as Parameters<typeof loadContactMatter>[0]);
	render(ContactMatterPage, { data });
	expect(screen.getByText('No matters yet.')).toBeInTheDocument();
});

it('row link opens the full matter view directly and accessible name includes matter name', async () => {
	const matter = { id: 'm2', name: 'Commercial lease', contact_id: 'c1' };
	const contact = { id: 'c1', name: 'Client', is_active: true, contact_type: 'CUSTOMER' };
	api.getContact.mockResolvedValue(contact);
	api.listMatters.mockResolvedValue([matter]);
	api.getMyTenants.mockResolvedValue([]);

	const data = await loadContactMatter({ params: { contactID: 'c1' }, url: new URL('https://example.test/contacts/c1/matters?tenant=t1') } as Parameters<typeof loadContactMatter>[0]);
	render(ContactMatterPage, { data });

	const link = screen.getByRole('link', { name: /Commercial lease/ });
	expect(link).toHaveAttribute('href', '/matters/m2?tenant=t1');
});

it('after create, navigates directly to the full matter view', async () => {
	const contact = { id: 'c1', name: 'Client', is_active: true, contact_type: 'CUSTOMER' };
	api.getContact.mockResolvedValue(contact);
	api.listMatters.mockResolvedValue([]);
	api.getMyTenants.mockResolvedValue([]);
	api.createMatter.mockResolvedValue({ id: 'm2', name: 'Commercial lease', contact_id: 'c1' });

	const data = await loadContactMatter({ params: { contactID: 'c1' }, url: new URL('https://example.test/contacts/c1/matters?tenant=t1') } as Parameters<typeof loadContactMatter>[0]);
	render(ContactMatterPage, { data });

	await fireEvent.input(screen.getByRole('textbox'), { target: { value: 'Commercial lease' } });
	await fireEvent.submit(screen.getByRole('textbox').closest('form')!);
	await waitFor(() =>
		expect(goto).toHaveBeenCalledWith('/matters/m2?tenant=t1', { refreshAll: true }),
	);
	expect(api.createMatter).toHaveBeenCalledWith('t1', 'c1', 'Commercial lease');
});

it('uses the tenant matter label (lowercased mid-sentence) and renders the name cell as a row header', async () => {
	const contact = { id: 'c1', name: 'Client', is_active: true, contact_type: 'CUSTOMER' };
	api.getContact.mockResolvedValue(contact);
	api.listMatters.mockResolvedValue([{ id: 'm3', name: 'Merger', contact_id: 'c1' }]);
	tenantMatterLabels.set(getMatterLabels({ settings: { matter_label: 'Engagement' } } as Parameters<typeof getMatterLabels>[0]));

	const data = await loadContactMatter({ params: { contactID: 'c1' }, url: new URL('https://example.test/contacts/c1/matters?tenant=t1') } as Parameters<typeof loadContactMatter>[0]);
	render(ContactMatterPage, { data });
	expect(screen.getByRole('heading', { name: 'Engagements' })).toBeInTheDocument();
	expect(screen.getByRole('button', { name: 'Create engagement' })).toBeInTheDocument();
	expect(screen.getByRole('rowheader', { name: 'Merger' }).tagName).toBe('TH');
	cleanup();

	api.listMatters.mockResolvedValue([]);
	const empty = await loadContactMatter({ params: { contactID: 'c1' }, url: new URL('https://example.test/contacts/c1/matters?tenant=t1') } as Parameters<typeof loadContactMatter>[0]);
	render(ContactMatterPage, { data: empty });
	expect(screen.getByText('No engagements yet.')).toBeInTheDocument();
});

it('does not fetch memberships just for labels', async () => {
	api.getContact.mockResolvedValue({ id: 'c1', name: 'Client', is_active: true, contact_type: 'CUSTOMER' });
	api.listMatters.mockResolvedValue([]);
	await loadContactMatter({ params: { contactID: 'c1' }, url: new URL('https://example.test/contacts/c1/matters?tenant=t1') } as Parameters<typeof loadContactMatter>[0]);
	expect(api.getMyTenants).not.toHaveBeenCalled();
});

it('ignores stale task responses after navigating to another matter', async () => {
	const matterA = { id: 'm1', name: 'Matter A', contact_id: 'c1' };
	const matterB = { id: 'm2', name: 'Matter B', contact_id: 'c2' };
	const page = (matter: typeof matterA) => ({ matter, tenantId: 't1', labels: getMatterLabels(null), timezone: 'America/Toronto' });
	const empty = { items: [], total: 0, limit: 5, offset: 0 };
	api.listMatterActivity.mockResolvedValue([]);
	// Filter-aware dispatch: the general preview and upcoming slice never consume each other's result,
	// so mount, retry, and navigation requests are addressable deterministically.
	let generalLoads = 0;
	let upcomingLoads = 0;
	let resolveRetry!: (page: unknown) => void;
	let rejectUpcoming!: (reason: Error) => void;
	api.listMatterTasks.mockImplementation((_tenant, _matterId, filter: { due_after?: string }) => {
		if (filter.due_after) {
			upcomingLoads++;
			// Only matter A's upcoming slice is settled by the test; later slices stay pending.
			return upcomingLoads === 1 ? new Promise((_resolve, reject) => { rejectUpcoming = reject; }) : new Promise(() => {});
		}
		generalLoads++;
		if (generalLoads === 1) return Promise.reject(new Error('offline'));
		if (generalLoads === 2) return new Promise((resolve) => { resolveRetry = resolve; });
		return Promise.resolve(empty);
	});
	const view = render(MatterPage, { data: page(matterA) as never });
	await screen.findByRole('button', { name: 'Try Again' });
	await fireEvent.click(screen.getByRole('button', { name: 'Try Again' }));
	await view.rerender({ data: page(matterB) as never });
	const current = await screen.findByText(/No open tasks/);
	// Stale success: matter A's retried preview lands after the navigation and must not leak into B.
	resolveRetry({ items: [{ id: 'stale-task', title: 'Stale task', matter_id: 'm1', due_date: null }], total: 1, limit: 5, offset: 0 });
	await tick();
	// Stale rejection: matter A's upcoming slice fails after the navigation and must not either.
	rejectUpcoming(new Error('stale failure'));
	await tick();
	expect(screen.getByRole('heading', { name: 'Matter B' })).toBeInTheDocument();
	expect(current).toBeInTheDocument();
	expect(screen.queryByText('Stale task')).toBeNull();
	expect(screen.queryByRole('button', { name: 'Try Again' })).toBeNull();
});

it('shows the client link and open tasks on the matter page', async () => {
	const matter = { id: 'm1', name: 'Lease', reference: 'MAT-1', contact_id: 'c1', client_name: 'Example Co.', outstanding_reviews: 0 };
	api.getTenant.mockResolvedValue({ settings: { timezone: 'America/Toronto' } });
	api.getMatter.mockResolvedValue(matter);
	api.listMatterActivity.mockResolvedValue([]);
	// Filter-aware: the general preview and upcoming slice each get their own result.
	api.listMatterTasks.mockImplementation((_tenant, _matterId, filter: { due_after?: string }) =>
		Promise.resolve(filter.due_after
			? { items: [], total: 0, limit: 5, offset: 0 }
			: { items: [{ id: 't1', matter_id: 'm1', title: 'Draft lease', due_date: null, assignee_user_id: null }], total: 3, limit: 5, offset: 0 }));
	const pageData = await loadMatter({ params: { matterID: 'm1' }, depends: () => {}, url: new URL('https://example.test/matters/m1?tenant=t1') } as unknown as Parameters<typeof loadMatter>[0]);
	render(MatterPage, { data: pageData });
	expect(screen.getByRole('link', { name: 'Example Co.' })).toHaveAttribute('href', '/contacts/c1/matters?tenant=t1');
	expect(await screen.findByRole('link', { name: /Draft lease/ })).toHaveAttribute('href', '/boards?matter=m1&task=t1&tenant=t1');
	expect(api.listMatterTasks).toHaveBeenCalledWith('t1', 'm1', { incomplete: true, limit: 5 });
	expect(screen.getByRole('link', { name: '2 more on the board' })).toBeInTheDocument();
});
