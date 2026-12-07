import { afterEach, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/svelte';
import { load as loadMatter } from '../../routes/matters/[matterID]/+page';
import MatterPage from '../../routes/matters/[matterID]/+page.svelte';
import { load as loadContactMatter } from '../../routes/contacts/[contactID]/matters/+page';
import ContactMatterPage from '../../routes/contacts/[contactID]/matters/+page.svelte';

const api = vi.hoisted(() => ({
	getTenant: vi.fn(), getMatter: vi.fn(), listMatterActivity: vi.fn(),
	getContact: vi.fn(), listMatters: vi.fn(), listInvoices: vi.fn(),
	getMyTenants: vi.fn(),
}));
vi.mock('#lib/api.ts', () => ({ api }));

afterEach(() => { cleanup(); vi.clearAllMocks(); });

it('serves both matter links without any Finance billing UI', async () => {
	const matter = { id: 'm1', name: 'Practice matter', contact_id: 'c1' };
	const contact = { id: 'c1', name: 'Client' };
	api.getTenant.mockResolvedValue({});
	api.getMatter.mockResolvedValue(matter);
	api.getContact.mockResolvedValue(contact);
	api.listMatters.mockResolvedValue([matter]);
	api.listMatterActivity.mockResolvedValue([]);
	api.getMyTenants.mockResolvedValue([]);

	const pageData = await loadMatter({ params: { matterID: 'm1' }, url: new URL('https://example.test/matters/m1?tenant=t1') } as Parameters<typeof loadMatter>[0]);
	const page = render(MatterPage, { data: pageData });
	expect(screen.getByRole('heading', { name: matter.name })).toBeInTheDocument();
	expect(screen.queryByRole('link', { name: 'Billing' })).toBeNull();
	page.unmount();

	const contactData = await loadContactMatter({ params: { contactID: 'c1' }, url: new URL('https://example.test/contacts/c1/matters?tenant=t1&matter=m1') } as Parameters<typeof loadContactMatter>[0]);
	render(ContactMatterPage, { data: contactData });
	expect(screen.getByRole('heading', { name: matter.name })).toBeInTheDocument();
	// Matter-view link now uses contacts_mattersViewLink (label-aware)
	expect(screen.getByRole('link', { name: 'Open full Matter view' })).toHaveAttribute('href', '/matters/m1?tenant=t1');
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
