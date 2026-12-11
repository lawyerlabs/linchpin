import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { page } from '../mocks/app/state.svelte';
import AdminPlugins from '../../routes/admin/plugins/+page.svelte';
import SettingsPlugins from '../../routes/settings/plugins/+page.svelte';

const mockApi = vi.hoisted(() => ({
	listPlugins: vi.fn(),
	listPluginRegistries: vi.fn(),
	getPluginPermissions: vi.fn(),
	getCurrentUser: vi.fn(),
	uninstallPlugin: vi.fn(),
	removePluginRegistry: vi.fn(),
	listTenantPlugins: vi.fn(),
	disableTenantPlugin: vi.fn(),
	enableTenantPlugin: vi.fn()
}));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));

const plugin = {
	id: 'p1',
	display_name: 'Ledger Tools',
	state: 'enabled',
	version: '1.0.0',
	installed_at: '2026-01-01T00:00:00Z',
	granted_permissions: [],
	manifest: { permissions: [] },
	repository_url: 'https://example.com/p1'
};

afterEach(() => {
	cleanup();
	vi.resetAllMocks();
	page.url = new URL('http://localhost');
});

beforeEach(() => {
	mockApi.getCurrentUser.mockResolvedValue({ is_instance_operator: true });
});

it('admin uninstall asks via AlertDialog and only calls the API after confirm', async () => {
	mockApi.listPlugins.mockResolvedValue([plugin]);
	mockApi.listPluginRegistries.mockResolvedValue([]);
	mockApi.getPluginPermissions.mockResolvedValue({});
	mockApi.uninstallPlugin.mockResolvedValue({});
	render(AdminPlugins);

	await fireEvent.click(await screen.findByRole('button', { name: 'Uninstall' }));
	expect(await screen.findByText(/Are you sure you want to uninstall "Ledger Tools"/)).toBeVisible();
	expect(mockApi.uninstallPlugin).not.toHaveBeenCalled();

	await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
	await waitFor(() => expect(screen.queryByText(/Are you sure you want to uninstall/)).toBeNull());
	expect(mockApi.uninstallPlugin).not.toHaveBeenCalled();

	await fireEvent.click(screen.getByRole('button', { name: 'Uninstall' }));
	const dialog = await screen.findByRole('alertdialog');
	await fireEvent.click(within(dialog).getByRole('button', { name: 'Uninstall' }));
	await waitFor(() => expect(mockApi.uninstallPlugin).toHaveBeenCalledWith('p1'));
});

it('admin plugins denies non-operators without loading plugin data', async () => {
	mockApi.getCurrentUser.mockResolvedValue({ is_instance_operator: false });
	render(AdminPlugins);

	expect(await screen.findByText('Only instance operators can manage plugins')).toBeVisible();
	expect(mockApi.listPlugins).not.toHaveBeenCalled();
});

it('admin plugins shows a retriable load error when the current-user request fails', async () => {
	mockApi.getCurrentUser.mockRejectedValue(new Error('Profile unavailable'));
	render(AdminPlugins);

	expect(await screen.findByText('Failed to load data')).toBeVisible();
	expect(screen.getByRole('button', { name: 'Try Again' })).toBeVisible();
	expect(screen.queryByText('Only instance operators can manage plugins')).toBeNull();
});

it('settings disable asks via AlertDialog and keeps the tenant guard before the dialog', async () => {
	page.url = new URL('http://localhost/settings/plugins?tenant=t1');
	mockApi.listTenantPlugins.mockResolvedValue([{ plugin_id: 'p1', is_enabled: true, plugin }]);
	mockApi.getPluginPermissions.mockResolvedValue({});
	mockApi.disableTenantPlugin.mockResolvedValue({});
	render(SettingsPlugins);

	await fireEvent.click(await screen.findByRole('button', { name: 'Disable' }));
	expect(await screen.findByText('Are you sure you want to disable this plugin?')).toBeVisible();
	expect(mockApi.disableTenantPlugin).not.toHaveBeenCalled();

	await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
	await waitFor(() => expect(screen.queryByText('Are you sure you want to disable this plugin?')).toBeNull());
	expect(mockApi.disableTenantPlugin).not.toHaveBeenCalled();
});

it('settings success flash is dismissed by its close button', async () => {
	page.url = new URL('http://localhost/settings/plugins?tenant=t1');
	mockApi.listTenantPlugins.mockResolvedValue([{ plugin_id: 'p1', is_enabled: false, plugin }]);
	mockApi.getPluginPermissions.mockResolvedValue({});
	mockApi.enableTenantPlugin.mockResolvedValue({ plugin_id: 'p1', is_enabled: true, plugin });
	render(SettingsPlugins);

	await fireEvent.click(await screen.findByRole('button', { name: 'Enable' }));
	expect(await screen.findByText('Plugin enabled successfully')).toBeVisible();

	await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
	await waitFor(() => expect(screen.queryByText('Plugin enabled successfully')).toBeNull());
});

it('settings success flash keeps a newer message when an older timer would have fired', async () => {
	vi.useFakeTimers({ shouldAdvanceTime: true });
	try {
		page.url = new URL('http://localhost/settings/plugins?tenant=t1');
		mockApi.listTenantPlugins.mockResolvedValue([{ plugin_id: 'p1', is_enabled: false, plugin }]);
		mockApi.getPluginPermissions.mockResolvedValue({});
		mockApi.enableTenantPlugin.mockResolvedValue({ plugin_id: 'p1', is_enabled: true, plugin });
		mockApi.disableTenantPlugin.mockResolvedValue({});
		render(SettingsPlugins);

		await fireEvent.click(await screen.findByRole('button', { name: 'Enable' }));
		expect(await screen.findByText('Plugin enabled successfully')).toBeVisible();
		await vi.advanceTimersByTimeAsync(2000);

		mockApi.listTenantPlugins.mockResolvedValue([{ plugin_id: 'p1', is_enabled: true, plugin }]);
		await fireEvent.click(await screen.findByRole('button', { name: 'Disable' }));
		const dialog = await screen.findByRole('alertdialog');
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Disable' }));
		expect(await screen.findByText('Plugin disabled')).toBeVisible();

		// The enable timer's deadline (3000ms) passes here; the disable message must survive it.
		await vi.advanceTimersByTimeAsync(1500);
		expect(screen.getByText('Plugin disabled')).toBeVisible();
		expect(screen.queryByText('Plugin enabled successfully')).toBeNull();
	} finally {
		vi.useRealTimers();
	}
});
