import { afterEach, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/svelte';
import { load as loadMatter } from '../../routes/matters/[matterID]/+page';
import MatterPage from '../../routes/matters/[matterID]/+page.svelte';
import { load as loadContactMatter } from '../../routes/contacts/[contactID]/matters/+page';
import ContactMatterPage from '../../routes/contacts/[contactID]/matters/+page.svelte';
import { tenantMatterLabels } from '#lib/stores/role.ts';
import { getMatterLabels } from '#lib/workflows/labels.ts';

const api = vi.hoisted(() => ({
	getTenant: vi.fn(), getMatter: vi.fn(), listMatterActivity: vi.fn(),
	getContact: vi.fn(), listMatters: vi.fn(), listInvoices: vi.fn(),
	getMyTenants: vi.fn(), listMatterTasks: vi.fn(),
}));
vi.mock('#lib/api.ts', () => ({ api }));

afterEach(() => { cleanup(); vi.clearAllMocks(); tenantMatterLabels.set(getMatterLabels(null)); });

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

it('row link href includes &matter= and accessible name includes matter name', async () => {
	const matter = { id: 'm2', name: 'Commercial lease', contact_id: 'c1' };
	const contact = { id: 'c1', name: 'Client', is_active: true, contact_type: 'CUSTOMER' };
	api.getContact.mockResolvedValue(contact);
	api.listMatters.mockResolvedValue([matter]);
	api.getMyTenants.mockResolvedValue([]);

	const data = await loadContactMatter({ params: { contactID: 'c1' }, url: new URL('https://example.test/contacts/c1/matters?tenant=t1') } as Parameters<typeof loadContactMatter>[0]);
	render(ContactMatterPage, { data });

	const link = screen.getByRole('link', { name: /Commercial lease/ });
	expect(link).toHaveAttribute('href', expect.stringContaining('&matter=m2'));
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

it('shows the client link and open tasks on the matter page', async () => {
	const matter = { id: 'm1', name: 'Lease', reference: 'MAT-1', contact_id: 'c1', client_name: 'Example Co.', outstanding_reviews: 0 };
	api.getTenant.mockResolvedValue({ settings: { timezone: 'America/Toronto' } });
	api.getMatter.mockResolvedValue(matter);
	api.listMatterActivity.mockResolvedValue([]);
	api.listMatterTasks.mockResolvedValue({
		items: [{ id: 't1', matter_id: 'm1', title: 'Draft lease', due_date: null, assignee_user_id: null }],
		total: 3, limit: 5, offset: 0,
	});
	const pageData = await loadMatter({ params: { matterID: 'm1' }, depends: () => {}, url: new URL('https://example.test/matters/m1?tenant=t1') } as unknown as Parameters<typeof loadMatter>[0]);
	render(MatterPage, { data: pageData });
	expect(screen.getByRole('link', { name: 'Example Co.' })).toHaveAttribute('href', '/contacts/c1/matters?tenant=t1');
	expect(await screen.findByRole('link', { name: /Draft lease/ })).toHaveAttribute('href', '/boards?matter=m1&task=t1&tenant=t1');
	expect(api.listMatterTasks).toHaveBeenCalledWith('t1', 'm1', { incomplete: true, limit: 5 });
	expect(screen.getByRole('link', { name: '2 more on the board' })).toBeInTheDocument();
});
