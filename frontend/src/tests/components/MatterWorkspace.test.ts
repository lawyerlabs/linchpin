import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { invalidate } from '$app/navigation';
import { HttpError } from '#lib/errors.ts';
import { api, type MatterWorkspaceRow } from '#lib/api.ts';
import { tenantRole } from '#lib/stores/role.ts';
import MatterWorkspace from '../../routes/matters/+page.svelte';

vi.mock('$app/state', async () => ({
	page: { url: new URL('https://example.com/matters?tenant=firm') },
}));
vi.mock('$app/navigation', () => ({ invalidate: vi.fn() }));

const matter: MatterWorkspaceRow = {
	id: 'm1',
	tenant_id: 'firm',
	contact_id: 'c1',
	name: 'Lease',
	reference: 'MAT-00001',
	stage: 'Intake',
	next_key_date: null,
	responsible_lawyer_id: null,
	practice_area: null,
	responsible_lawyer_name: null,
	client_name: 'Example Co.',
	outstanding_reviews: 2,
};
const data = {
	tenantId: 'firm',
	labels: { singular: 'Case', plural: 'Cases' },
	canManage: false,
	matters: [matter, { ...matter, id: 'm2', name: 'Closing', reference: 'MAT-00002', stage: null, outstanding_reviews: 0 }],
};

afterEach(() => {
	cleanup();
	tenantRole.set(null);
	vi.restoreAllMocks();
});

describe('firm-wide workspace', () => {
	it('shows each matter for the client and keeps board and review links scoped', () => {
		render(MatterWorkspace, { data });
		expect(screen.getByRole('heading', { name: 'Cases' })).toBeVisible();
		expect(screen.getAllByText('Example Co.')).toHaveLength(2);
		expect(within(screen.getByRole('table')).getByText('Not set')).toBeVisible();
		expect(screen.getByRole('option', { name: 'Not set' })).toBeInTheDocument();
		expect(within(screen.getByRole('table')).getAllByText('None')).toHaveLength(2);
		expect(screen.getByRole('link', { name: 'Tasks for Closing' })).toHaveAttribute(
			'href',
			'/boards?tenant=firm&matter=m2',
		);
		expect(screen.getByRole('link', { name: '2 outstanding reviews for Lease' })).toHaveAttribute(
			'href',
			'/boards?tenant=firm&matter=m1&pending_review=true',
		);
		// Zero reviews stay plain text instead of a dead-end link to an empty filtered board.
		expect(within(screen.getByRole('table')).getByText('0 pending')).toBeInTheDocument();
		expect(screen.queryByRole('link', { name: '0 outstanding reviews for Closing' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Edit Lease' })).toBeNull();
	});

	it('links to contacts to choose a client for a new matter only when the role may create', () => {
		tenantRole.set('accountant');
		const view = render(MatterWorkspace, { data });
		expect(screen.getByRole('link', { name: 'Choose a contact to add a case' })).toHaveAttribute(
			'href',
			'/contacts?tenant=firm',
		);
		view.unmount();
		tenantRole.set('viewer');
		const viewer = render(MatterWorkspace, { data });
		expect(screen.queryByRole('link', { name: 'Choose a contact to add a case' })).toBeNull();
		viewer.unmount();
		tenantRole.set(null);
		render(MatterWorkspace, { data });
		expect(screen.queryByRole('link', { name: 'Choose a contact to add a case' })).toBeNull();
	});

	it('searches, filters and sorts the loaded list', async () => {
		render(MatterWorkspace, { data });
		const rows = () => screen.getAllByRole('row').slice(1).map((r) => r.textContent);
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search cases' }), { target: { value: 'clos' } });
		expect(rows()).toHaveLength(1);
		expect(rows()[0]).toContain('Closing');
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search cases' }), { target: { value: 'zzz' } });
		expect(screen.getByText('No cases match your search or filters.')).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
		expect(rows()).toHaveLength(2);
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search cases' }), { target: { value: '' } });
		await fireEvent.change(screen.getByLabelText('Sort by'), { target: { value: 'name' } });
		expect(rows()[0]).toContain('Closing');
	});
	it('filters by stage, including matters with no stage', async () => {
		const mixed = {
			...data,
			matters: [
				matter,
				{ ...matter, id: 'm2', name: 'Closing', reference: 'MAT-00002', stage: 'Closing' },
				{ ...matter, id: 'm3', name: 'Orphan', reference: 'MAT-00003', stage: null },
			],
		};
		render(MatterWorkspace, { data: mixed });
		const rows = () => screen.getAllByRole('row').slice(1).map((r) => r.textContent);
		const stage = screen.getByLabelText('Filter by stage');
		expect(rows()).toHaveLength(3);
		await fireEvent.change(stage, { target: { value: 'Intake' } });
		expect(rows()).toHaveLength(1);
		expect(rows()[0]).toContain('Lease');
		await fireEvent.change(stage, { target: { value: '__none__' } });
		expect(rows()).toHaveLength(1);
		expect(rows()[0]).toContain('Orphan');
		await fireEvent.change(stage, { target: { value: '' } });
		expect(rows()).toHaveLength(3);
	});
	it('replaces the table with an empty-state card when the tenant has no matters', () => {
		render(MatterWorkspace, { data: { ...data, matters: [] } });
		expect(screen.getByText('No cases available.')).toBeVisible();
		expect(screen.queryByRole('table')).toBeNull();
		expect(screen.queryByRole('button', { name: 'Clear filters' })).toBeNull();
	});
	it('closes the edit sheet on cancel and after a successful save', async () => {
		vi.spyOn(api, 'getMatterAccess').mockResolvedValue({ restricted: false, user_ids: [] });
		vi.spyOn(api, 'listTenantUsers').mockResolvedValue([]);
		vi.spyOn(api, 'setMatterMetadata').mockResolvedValue(undefined);
		render(MatterWorkspace, { data: { ...data, canManage: true } });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit Lease' }));
		expect(await screen.findByRole('dialog')).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		await fireEvent.click(screen.getByRole('button', { name: 'Edit Lease' }));
		await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled());
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
	});
	it('offers eligible members and sends the edited metadata for the selected matter', async () => {
		vi.spyOn(api, 'getMatterAccess').mockResolvedValue({ restricted: true, user_ids: ['eligible', 'agent-1'] });
		const membership = {
			tenant_id: 'firm',
			role: 'accountant' as const,
			is_active: true,
			is_default: false,
			created_at: '',
		};
		vi.spyOn(api, 'listTenantUsers').mockResolvedValue([
			{ ...membership, user_id: 'eligible', name: 'Alex' },
			{ ...membership, user_id: 'hidden', name: 'Other member' },
			{ ...membership, user_id: 'agent-1', role: 'agent', name: 'Drafting agent' },
		]);
		const update = vi.spyOn(api, 'setMatterMetadata').mockResolvedValue(undefined);
		render(MatterWorkspace, { data: { ...data, canManage: true } });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit Lease' }));
		await screen.findByRole('option', { name: 'Alex' });
		expect(screen.queryByRole('option', { name: 'Other member' })).toBeNull();
		expect(screen.queryByRole('option', { name: 'Drafting agent' })).toBeNull();
		await fireEvent.change(screen.getByLabelText('Responsible lawyer'), { target: { value: 'eligible' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() =>
			expect(update).toHaveBeenCalledWith('firm', 'm1', {
				reference: 'MAT-00001',
				next_key_date: null,
				responsible_lawyer_id: 'eligible',
				practice_area: null,
				expected: { reference: 'MAT-00001', next_key_date: null, responsible_lawyer_id: null, practice_area: null },
			}),
		);
	});
	it('refreshes an outdated form after reviewer reassignment and requires a fresh save', async () => {
		vi.spyOn(api, 'getMatterAccess').mockResolvedValue({ restricted: false, user_ids: [] });
		vi.spyOn(api, 'listTenantUsers').mockResolvedValue([
			{
				tenant_id: 'firm',
				user_id: 'other',
				name: 'New reviewer',
				role: 'accountant',
				is_active: true,
				is_default: false,
				created_at: '',
			},
		]);
		const update = vi
			.spyOn(api, 'setMatterMetadata')
			.mockRejectedValueOnce(new HttpError('Matter changed', 409));
		const view = render(MatterWorkspace, { data: { ...data, canManage: true } });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit Lease' }));
		await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled());
		vi.mocked(invalidate).mockImplementationOnce(async () => {
			await view.rerender({
				data: {
					...data,
					canManage: true,
					matters: [{ ...matter, responsible_lawyer_id: 'other', responsible_lawyer_name: 'New reviewer' }],
				},
			});
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('Matter changed');
		expect(screen.getByLabelText('Responsible lawyer')).toHaveValue('other');
		expect(update).toHaveBeenCalledTimes(1);
	});
});
