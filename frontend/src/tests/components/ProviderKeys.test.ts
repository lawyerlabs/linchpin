import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import { HttpError } from '#lib/errors.ts';

const mockApi = vi.hoisted(() => ({
	listProviderKeys: vi.fn(),
	saveProviderKeys: vi.fn(),
	removeProviderKeys: vi.fn(),
	acknowledgeProvider: vi.fn(),
	withdrawProviderAcknowledgement: vi.fn(),
	testProvider: vi.fn()
}));
const mockConnect = vi.hoisted(() => ({ beginOpenRouterConnect: vi.fn() }));
vi.mock('#lib/openrouter-connect.ts', () => mockConnect);
const navigation = vi.hoisted(() => ({ before: [] as Array<() => void> }));

vi.mock('#lib/api.ts', () => ({ api: mockApi }));
vi.mock('$app/navigation', () => ({ beforeNavigate: (fn: () => void) => navigation.before.push(fn) }));
const mockConfirm = vi.hoisted(() => ({ confirmAction: vi.fn() }));
vi.mock('#lib/stores/confirm.svelte.ts', () => mockConfirm);

import ProviderKeys from '#lib/components/settings/ProviderKeys.svelte';

const fields = (configured: boolean) => [
	{ name: 'base_url', label: 'Base URL', secret: false, configured, value: configured ? 'https://llm.example' : undefined },
	{ name: 'model', label: 'Model', secret: false, configured, value: configured ? 'm1' : undefined },
	{ name: 'api_key', label: 'API key', secret: true, configured, last4: configured ? '9c1e' : undefined }
];
const ai = (configured: boolean, acknowledged: boolean) => ({
	id: 'ai',
	label: 'AI assistant',
	available: true,
	configured,
	fields: fields(configured),
	...(acknowledged ? { acknowledgement: { acknowledged_by: 'admin-1', acknowledged_at: '2026-12-01T00:00:00Z' } } : {})
});
const SECRET = 'sk-live-typed-secret-0001';

describe('Provider keys', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		vi.clearAllMocks();
		navigation.before = [];
		mockApi.saveProviderKeys.mockResolvedValue({ status: 'saved' });
		mockApi.acknowledgeProvider.mockResolvedValue({ status: 'acknowledged' });
	});
	afterEach(() => cleanup());

	it('shows stored metadata but never a secret value', async () => {
		mockApi.listProviderKeys.mockResolvedValue([ai(true, true)]);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		expect(await screen.findByText('AI assistant')).toBeVisible();
		expect(screen.getByText('Configured')).toBeVisible();
		expect(screen.getByText('https://llm.example')).toBeVisible();
		expect(screen.getByText('Set, ending 9c1e')).toBeVisible();
		expect(screen.getByText(/Data sharing acknowledged/)).toBeVisible();
	});

	it('requires agreement before first setup and sends only filled fields', async () => {
		mockApi.listProviderKeys.mockResolvedValueOnce([ai(false, false)]).mockResolvedValueOnce([ai(true, true)]);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('button', { name: 'Set up' }));

		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(screen.getByRole('alert')).toHaveTextContent('Base URL is required.');

		await fireEvent.input(screen.getByLabelText('Base URL'), { target: { value: 'https://llm.example' } });
		await fireEvent.input(screen.getByLabelText('Model'), { target: { value: 'm1' } });
		await fireEvent.input(screen.getByLabelText('API key'), { target: { value: SECRET } });
		expect(screen.getByLabelText('API key')).toHaveAttribute('type', 'password');
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(screen.getByRole('alert')).toHaveTextContent('Agree to data sharing');
		expect(mockApi.saveProviderKeys).not.toHaveBeenCalled();

		await fireEvent.click(screen.getByRole('checkbox', { name: /to AI assistant/ }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(mockApi.acknowledgeProvider).toHaveBeenCalledWith('tenant-1', 'ai'));
		expect(mockApi.saveProviderKeys).toHaveBeenCalledWith('tenant-1', 'ai', { base_url: 'https://llm.example', model: 'm1', api_key: SECRET });
		expect(await screen.findByText('Keys saved.')).toBeVisible();
		expect(document.body.innerHTML).not.toContain(SECRET);
	});

	it('opens secret inputs empty and keeps unchanged values out of the request', async () => {
		mockApi.listProviderKeys.mockResolvedValue([ai(true, true)]);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('button', { name: 'Edit' }));
		expect(screen.getByLabelText('API key')).toHaveValue('');
		expect(screen.getByLabelText('API key')).toHaveAttribute('placeholder', 'Leave empty to keep the current value');
		expect(screen.getByLabelText('Base URL')).toHaveValue('https://llm.example');
		expect(screen.queryByRole('checkbox', { name: /to AI assistant/ })).toBeNull();
		await fireEvent.input(screen.getByLabelText('Model'), { target: { value: 'm2' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(mockApi.saveProviderKeys).toHaveBeenCalledWith('tenant-1', 'ai', { model: 'm2' }));
		expect(mockApi.acknowledgeProvider).not.toHaveBeenCalled();
	});

	it('clears a typed secret on cancel, navigation and workspace switch', async () => {
		mockApi.listProviderKeys.mockResolvedValue([ai(true, true)]);
		const view = render(ProviderKeys, { tenantId: 'tenant-1' });
		const type = async () => {
			await fireEvent.click(await screen.findByRole('button', { name: 'Edit' }));
			await fireEvent.input(screen.getByLabelText('API key'), { target: { value: SECRET } });
		};
		await type();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(screen.queryByLabelText('API key')).toBeNull();

		await type();
		navigation.before.forEach((fn) => fn());
		await tick();
		expect(screen.queryByLabelText('API key')).toBeNull();

		await type();
		await view.rerender({ tenantId: 'tenant-2' });
		await tick();
		expect(screen.queryByLabelText('API key')).toBeNull();
		expect(mockApi.listProviderKeys).toHaveBeenLastCalledWith('tenant-2');
	});

	it('ignores a list that arrives after a workspace switch', async () => {
		let finish!: (value: unknown) => void;
		mockApi.listProviderKeys
			.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)))
			.mockResolvedValueOnce([{ ...ai(false, false), label: 'Second workspace AI' }]);
		const view = render(ProviderKeys, { tenantId: 'tenant-1' });
		await view.rerender({ tenantId: 'tenant-2' });
		expect(await screen.findByText('Second workspace AI')).toBeVisible();
		finish([{ ...ai(true, true), label: 'First workspace AI' }]);
		await tick();
		expect(screen.queryByText('First workspace AI')).toBeNull();
	});

	it('removes keys and withdraws agreement after confirmation', async () => {
		mockConfirm.confirmAction.mockResolvedValueOnce(false).mockResolvedValueOnce(true).mockResolvedValueOnce(true);
		mockApi.listProviderKeys.mockResolvedValue([ai(true, true)]);
		mockApi.removeProviderKeys.mockResolvedValue({ status: 'removed' });
		mockApi.withdrawProviderAcknowledgement.mockResolvedValue({ status: 'withdrawn' });
		render(ProviderKeys, { tenantId: 'tenant-1' });

		await fireEvent.click(await screen.findByRole('button', { name: 'Remove keys' }));
		expect(mockApi.removeProviderKeys).not.toHaveBeenCalled();

		await fireEvent.click(screen.getByRole('button', { name: 'Remove keys' }));
		expect(await screen.findByText('Keys removed.')).toBeVisible();
		expect(mockApi.removeProviderKeys).toHaveBeenCalledWith('tenant-1', 'ai');

		await fireEvent.click(await screen.findByRole('button', { name: 'Withdraw agreement' }));
		expect(await screen.findByText('Agreement withdrawn.')).toBeVisible();
		expect(mockApi.withdrawProviderAcknowledgement).toHaveBeenCalledWith('tenant-1', 'ai');
	});

	it('offers removal only for providers that are no longer offered', async () => {
		mockApi.listProviderKeys.mockResolvedValue([
			{ id: 'old-plugin', label: 'old-plugin', available: false, configured: false, fields: [{ name: 'token', label: 'token', secret: true, configured: true }] }
		]);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		expect(await screen.findByText(/No longer offered/)).toBeVisible();
		expect(screen.getByText('Set')).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull();
		expect(screen.getByRole('button', { name: 'Remove keys' })).toBeVisible();
	});

	it('explains a missing master key and reports other errors', async () => {
		mockApi.listProviderKeys.mockRejectedValueOnce(new HttpError('credential store not configured', 503));
		render(ProviderKeys, { tenantId: 'tenant-1' });
		expect(await screen.findByText(/CREDENTIALS_MASTER_KEY/)).toBeVisible();
		cleanup();

		mockApi.listProviderKeys.mockResolvedValue([ai(true, true)]);
		mockApi.saveProviderKeys.mockRejectedValueOnce(new HttpError('Model is too long', 400));
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('button', { name: 'Edit' }));
		await fireEvent.input(screen.getByLabelText('Model'), { target: { value: 'm2' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(await screen.findByText('Model is too long')).toBeVisible();
	});

	it('adds a named provider as ai.<slug> and acknowledges it on save', async () => {
		mockApi.listProviderKeys.mockResolvedValueOnce([]).mockResolvedValueOnce([]);
		const prompt = vi.spyOn(window, 'prompt').mockReturnValueOnce('Local Model');
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('button', { name: 'Advanced: other provider' }));
		expect(prompt).toHaveBeenCalled();
		await fireEvent.input(screen.getByLabelText('Base URL'), { target: { value: 'https://llm.example' } });
		await fireEvent.input(screen.getByLabelText('API key'), { target: { value: SECRET } });
		await fireEvent.click(screen.getByRole('checkbox', { name: /to Local Model/ }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(mockApi.acknowledgeProvider).toHaveBeenCalledWith('tenant-1', 'ai.local-model'));
		expect(mockApi.saveProviderKeys).toHaveBeenCalledWith('tenant-1', 'ai.local-model', {
			label: 'Local Model',
			base_url: 'https://llm.example',
			api_key: SECRET
		});
		prompt.mockRestore();
	});

	it('connects DigitalOcean with its address filled in and discloses the affiliate link', async () => {
		mockApi.listProviderKeys.mockResolvedValueOnce([]).mockResolvedValueOnce([]);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		const link = await screen.findByRole('link', { name: 'No account? Sign up with DigitalOcean' });
		expect(link).toHaveAttribute('href', 'https://do.example/ref');
		expect(link).toHaveAttribute('rel', expect.stringContaining('sponsored'));
		expect(screen.getByText(/earn a commission/)).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Connect DigitalOcean' }));
		expect(screen.getByLabelText('Base URL')).toHaveValue('https://inference.do-ai.run');
		await fireEvent.input(screen.getByLabelText('API key'), { target: { value: SECRET } });
		await fireEvent.click(screen.getByRole('checkbox', { name: /to DigitalOcean/ }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(mockApi.acknowledgeProvider).toHaveBeenCalledWith('tenant-1', 'ai.digitalocean'));
		expect(mockApi.saveProviderKeys).toHaveBeenCalledWith('tenant-1', 'ai.digitalocean', {
			label: 'DigitalOcean',
			base_url: 'https://inference.do-ai.run',
			api_key: SECRET
		});
	});

	it('hides the DigitalOcean card once it is set up', async () => {
		mockApi.listProviderKeys.mockResolvedValue([{ ...ai(true, true), id: 'ai.digitalocean', label: 'DigitalOcean' }]);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		expect(await screen.findByText('DigitalOcean')).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Connect DigitalOcean' })).toBeNull();
	});

	it('asks for the data-sharing agreement before the OpenRouter sign-in', async () => {
		mockApi.listProviderKeys.mockResolvedValue([]);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		const connect = await screen.findByRole('button', { name: 'Connect OpenRouter' });
		expect(screen.getByText(/Linchpin is not an intermediary/)).toBeVisible();
		expect(screen.getByText(/Why we ask/)).toBeVisible();
		expect(connect).toBeDisabled();
		await fireEvent.click(connect);
		expect(mockConnect.beginOpenRouterConnect).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('checkbox', { name: /to OpenRouter/ }));
		expect(connect).toBeEnabled();
	});

	it('starts the OpenRouter sign-in from the Connect OpenRouter button', async () => {
		mockApi.listProviderKeys.mockResolvedValue([]);
		mockConnect.beginOpenRouterConnect.mockReturnValueOnce(new Promise(() => {}));
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('checkbox', { name: /to OpenRouter/ }));
		await fireEvent.click(screen.getByRole('button', { name: 'Connect OpenRouter' }));
		expect(mockConnect.beginOpenRouterConnect).toHaveBeenCalledWith('tenant-1');
		expect(screen.getByRole('button', { name: 'Connect OpenRouter' })).toBeDisabled();
	});

	it('reports a sign-in that cannot start', async () => {
		mockApi.listProviderKeys.mockResolvedValue([]);
		mockConnect.beginOpenRouterConnect.mockRejectedValueOnce(new HttpError('Open Linchpin from its usual address', 400));
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('checkbox', { name: /to OpenRouter/ }));
		await fireEvent.click(screen.getByRole('button', { name: 'Connect OpenRouter' }));
		expect(await screen.findByText('Open Linchpin from its usual address')).toBeVisible();
		expect(screen.getByRole('button', { name: 'Connect OpenRouter' })).toBeEnabled();
	});

	it('fills the OpenRouter address for an admin who pastes a key', async () => {
		mockApi.listProviderKeys.mockResolvedValueOnce([]).mockResolvedValueOnce([]);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('button', { name: 'Paste a key instead' }));
		expect(screen.getByLabelText('Base URL')).toHaveValue('https://openrouter.ai/api');
		await fireEvent.input(screen.getByLabelText('API key'), { target: { value: SECRET } });
		await fireEvent.click(screen.getByRole('checkbox'));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(mockApi.acknowledgeProvider).toHaveBeenCalledWith('tenant-1', 'ai.openrouter'));
		expect(mockApi.saveProviderKeys).toHaveBeenCalledWith('tenant-1', 'ai.openrouter', {
			label: 'OpenRouter',
			base_url: 'https://openrouter.ai/api',
			api_key: SECRET
		});
		expect(mockConnect.beginOpenRouterConnect).not.toHaveBeenCalled();
	});

	it('re-enables the new entry\'s actions after saving, without a reload', async () => {
		const saved = { ...ai(true, true), id: 'ai.openrouter', label: 'OpenRouter' };
		mockApi.listProviderKeys.mockResolvedValueOnce([]).mockResolvedValue([saved]);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('button', { name: 'Paste a key instead' }));
		await fireEvent.input(screen.getByLabelText('API key'), { target: { value: SECRET } });
		await fireEvent.click(screen.getByRole('checkbox'));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(await screen.findByText('Keys saved.')).toBeVisible();
		await waitFor(() => expect(screen.getByRole('button', { name: 'Test connection' })).toBeEnabled());
		expect(screen.getByRole('button', { name: 'Remove keys' })).toBeEnabled();
		expect(screen.getByRole('button', { name: 'Edit' })).toBeEnabled();
	});

	it('re-enables a provider\'s actions after withdrawing agreement', async () => {
		mockApi.listProviderKeys.mockResolvedValueOnce([ai(true, true)]).mockResolvedValue([ai(true, false)]);
		mockApi.withdrawProviderAcknowledgement.mockResolvedValue({ status: 'withdrawn' });
		mockConfirm.confirmAction.mockResolvedValue(true);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('button', { name: 'Withdraw agreement' }));
		await waitFor(() => expect(mockApi.listProviderKeys).toHaveBeenCalledTimes(2));
		await waitFor(() => expect(screen.getByRole('button', { name: 'Remove keys' })).toBeEnabled());
		mockConfirm.confirmAction.mockReset();
	});

	it('hides the OpenRouter card once it is set up', async () => {
		mockApi.listProviderKeys.mockResolvedValue([{ ...ai(true, false), id: 'ai.openrouter', label: 'OpenRouter' }]);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		expect(await screen.findByText('OpenRouter')).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Connect OpenRouter' })).toBeNull();
	});

	it('rejects an invalid or taken provider name before opening the form', async () => {
		mockApi.listProviderKeys.mockResolvedValue([{ ...ai(true, true), id: 'ai.local' }]);
		const prompt = vi.spyOn(window, 'prompt').mockReturnValueOnce('!!!').mockReturnValueOnce('local');
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('button', { name: 'Advanced: other provider' }));
		expect(await screen.findByText('Use 1 to 32 letters, numbers, or hyphens, starting with a letter or number.')).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Advanced: other provider' }));
		expect(await screen.findByText('A provider with this name already exists.')).toBeVisible();
		expect(mockApi.saveProviderKeys).not.toHaveBeenCalled();
		prompt.mockRestore();
	});

	it('tests a configured, acknowledged AI provider and reports the model count', async () => {
		mockApi.listProviderKeys.mockResolvedValue([ai(true, true)]);
		mockApi.testProvider.mockResolvedValue({ ok: true, models: ['m1', 'm2'] });
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('button', { name: 'Test connection' }));
		expect(mockApi.testProvider).toHaveBeenCalledWith('tenant-1', 'ai');
		expect(await screen.findByText('Connected. 2 models available.')).toBeVisible();
	});

	it('shows the server message when a provider assigned to an agent cannot be removed', async () => {
		mockApi.listProviderKeys.mockResolvedValue([ai(true, true)]);
		mockApi.removeProviderKeys.mockRejectedValueOnce(new HttpError('Provider is assigned to chat agents', 409));
		mockConfirm.confirmAction.mockResolvedValue(true);
		render(ProviderKeys, { tenantId: 'tenant-1' });
		await fireEvent.click(await screen.findByRole('button', { name: 'Remove keys' }));
		expect(await screen.findByText('Provider is assigned to chat agents')).toBeVisible();
		mockConfirm.confirmAction.mockReset();
	});

	it('reports a failed list', async () => {
		mockApi.listProviderKeys.mockRejectedValueOnce(new HttpError('Only owners', 403));
		render(ProviderKeys, { tenantId: 'tenant-1' });
		expect(await screen.findByRole('alert')).toBeVisible();
		expect(screen.queryByText('AI assistant')).toBeNull();
	});
});
