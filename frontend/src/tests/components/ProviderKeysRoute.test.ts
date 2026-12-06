import { afterEach, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '../mocks/app/state.svelte';
import APIAccess from '../../routes/settings/api-access/+page.svelte';

const mockApi = vi.hoisted(() => ({
	getMyTenants: vi.fn(), listProviderKeys: vi.fn(), listAPITokens: vi.fn()
}));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));

afterEach(() => {
	cleanup();
	vi.resetAllMocks();
});

it.each(['owner', 'admin'])('exposes workspace provider keys to the %s and drops them on switching to a viewer workspace', async (role) => {
	const visit = (id: string) => {
		page.url = new URL('http://localhost/settings/api-access?tenant=' + id);
	};
	visit('firm');
	mockApi.getMyTenants.mockResolvedValue([
		{ tenant: { id: 'firm', name: 'Firm' }, role },
		{ tenant: { id: 'other', name: 'Other' }, role: 'viewer' }
	]);
	mockApi.listAPITokens.mockResolvedValue([]);
	mockApi.listProviderKeys.mockResolvedValue([{
		id: 'ai', label: 'AI provider', available: true, configured: false, fields: []
	}]);
	render(APIAccess);
	expect(await screen.findByText('AI provider')).toBeVisible();
	expect(mockApi.listProviderKeys).toHaveBeenCalledWith('firm');
	visit('other');
	expect(await screen.findByText(/Only workspace owners and admins can manage provider keys/)).toBeVisible();
	expect(screen.queryByText('AI provider')).toBeNull();
	await waitFor(() => expect(mockApi.listAPITokens).toHaveBeenCalledWith('other'));
	expect(mockApi.listProviderKeys).toHaveBeenCalledTimes(1);
});
