import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { api, type SearchResults, type WorkspaceFile } from '#lib/api.ts';
import WorkspaceFiles from '#lib/files/WorkspaceFiles.svelte';
import { tenantRole } from '#lib/stores/role.ts';

const matter = { type: 'matter' as const, id: 'm1', name: 'Renewal', can_unshare: false };
const task = { type: 'task' as const, id: 't1', name: 'Read lease', can_unshare: true };
const lease: WorkspaceFile = { id: 'f1', file_name: 'lease.pdf', content_type: 'application/pdf',
	file_size: 2000, created_at: '2026-12-01', scopes: [matter], can_share: true };
const searchResults: SearchResults = { matters: [{ id: matter.id, name: matter.name, client_name: 'Acme', contact_id: 'c1' }],
	tasks: [{ id: task.id, title: task.name, matter_name: 'Renewal', matter_id: 'm1', client_name:'Acme' }],
	contacts: [] };

beforeEach(() => {
	tenantRole.set('accountant');
	vi.spyOn(api, 'listFiles').mockResolvedValue([lease]);
	vi.spyOn(api, 'search').mockResolvedValue(searchResults);
});
afterEach(() => {
	cleanup();
	tenantRole.set(null);
	vi.restoreAllMocks();
});

describe('workspace files', () => {
	it('requires a named destination before enabling upload', async () => {
		render(WorkspaceFiles, {tenantId: 'firm'});
		await screen.findByRole('button', {name: 'Download lease.pdf'});
		expect(screen.queryByLabelText('Choose files')).toBeNull();
		await fireEvent.input(screen.getByRole('searchbox', {name: 'Destination'}), {target: {value: 'Acme'}});
		await fireEvent.click(await screen.findByRole('button', {name: 'Matter Renewal · Acme'}));
		expect(screen.getByLabelText('Choose files')).toBeEnabled();
		await fireEvent.click(screen.getByRole('button', {name: 'Change destination'}));
		await fireEvent.input(screen.getByRole('searchbox', {name:'Destination'}), {target:{value:'Acme'}});
		await screen.findByRole('button', {name:'Task Read lease · Renewal · Acme'});
	});

	it('uploads dropped files to the embedded destination and reports mixed outcomes', async () => {
		const uploaded = vi.spyOn(api, 'uploadFile').mockResolvedValueOnce(lease).mockRejectedValueOnce(new Error('Storage unavailable'));
		render(WorkspaceFiles, {tenantId:'firm',scope:matter});
		const first = new File(['document'], 'lease.pdf');
		const second = new File(['photo'], 'photo.jpg');
		await fireEvent.drop(screen.getByLabelText('Choose files'), {dataTransfer:{files:[first,second]}});
		await screen.findByText('photo.jpg · Storage unavailable');
		expect(screen.getByText('lease.pdf · Uploaded')).toBeVisible();
		expect(uploaded).toHaveBeenNthCalledWith(1,'firm',matter,first);
		expect(uploaded).toHaveBeenNthCalledWith(2,'firm',matter,second);
		expect(api.listFiles).toHaveBeenCalledWith('firm', matter);
	});

	it('keeps viewers read-only but permits a download via the file endpoint', async () => {
		tenantRole.set('viewer');
		const download = vi.spyOn(api,'downloadWorkspaceFile').mockResolvedValue();
		render(WorkspaceFiles,{tenantId:'firm',scope:task});
		await fireEvent.click(await screen.findByRole('button',{name:'Download lease.pdf'}));
		expect(download).toHaveBeenCalledWith('firm',lease);
		expect(screen.queryByLabelText('Choose files')).toBeNull();
		expect(screen.queryByRole('button',{name:'Share'})).toBeNull();
	});

	it('only removes an authorized secondary link after confirmation', async () => {
		vi.mocked(api.listFiles).mockResolvedValue([{...lease,scopes:[matter,task]}]);
		const unshare = vi.spyOn(api,'removeFileShare').mockResolvedValue();
		const confirm = vi.spyOn(window,'confirm');
		render(WorkspaceFiles,{tenantId:'firm'});
		const button = await screen.findByRole('button',{name:'Remove share'});
		await fireEvent.click(button);
		const dialog = await screen.findByRole('alertdialog');
		expect(within(dialog).getByText(/Remove access to lease.pdf through Read lease/)).toBeInTheDocument();
		await fireEvent.click(within(dialog).getByRole('button',{name:'Cancel'}));
		await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
		expect(unshare).not.toHaveBeenCalled();
		await fireEvent.click(button);
		await fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button',{name:'Remove share'}));
		expect(confirm).not.toHaveBeenCalled();
		expect(unshare).toHaveBeenCalledWith('firm','f1',task);
		await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
		await fireEvent.click(await screen.findByRole('button',{name:'Remove share'}));
		expect(await screen.findByRole('alertdialog')).toBeInTheDocument();
	});

	it('shows scoped empty-state copy (no "select a destination") when scoped and no files', async () => {
		vi.mocked(api.listFiles).mockResolvedValue([]);
		render(WorkspaceFiles, { tenantId: 'firm', scope: matter });
		expect(await screen.findByText('No files yet')).toBeInTheDocument();
		// must not say "select a destination" when scoped
		expect(screen.queryByText(/a destination above/i)).toBeNull();
	});

	it('shows "select a destination" empty-state copy in unscoped view', async () => {
		vi.mocked(api.listFiles).mockResolvedValue([]);
		render(WorkspaceFiles, { tenantId: 'firm' });
		expect(await screen.findByText('No files yet')).toBeInTheDocument();
		expect(screen.getByText(/selecting a destination above/i)).toBeInTheDocument();
	});
});
