import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';

const mockApi = vi.hoisted(() => ({
	listAPITokens: vi.fn(),
	createAPIToken: vi.fn(),
	revokeAPIToken: vi.fn()
}));
const navigation = vi.hoisted(() => ({ before: [] as Array<() => void> }));

vi.mock('#lib/api.ts', () => ({ api: mockApi }));
const mockConfirm = vi.hoisted(() => ({ confirmAction: vi.fn() }));
vi.mock('#lib/stores/confirm.svelte.ts', () => mockConfirm);
vi.mock('$app/navigation', () => ({
	beforeNavigate: (fn: () => void) => navigation.before.push(fn)
}));

import PersonalAPITokens from '#lib/components/settings/PersonalAPITokens.svelte';

const token = (id: string, name: string, extra: Record<string, unknown> = {}) => ({
	id,
	tenant_id: 'tenant-1',
	user_id: 'user-1',
	name,
	token_prefix: `oa_${id}`,
	created_at: '2026-12-01T10:00:00Z',
	...extra
});
const SECRET = 'oa_secret_value_1234567890';

async function openForm() {
	await fireEvent.click(await screen.findByRole('button', { name: 'New token' }));
}

describe('Personal API tokens', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		vi.clearAllMocks();
		navigation.before = [];
		mockApi.listAPITokens.mockResolvedValue([]);
	});
	afterEach(() => cleanup());

	it('lists the caller’s tokens with metadata only', async () => {
		mockApi.listAPITokens.mockResolvedValue([
			token('t1', 'Zapier sync', { last_used_at: '2026-12-02T10:00:00Z' }),
			token('t2', 'Month-end CLI', { expires_at: '2026-12-31T23:59:59Z' })
		]);
		render(PersonalAPITokens, { tenantId: 'tenant-1' });
		expect(await screen.findByText('Zapier sync')).toBeVisible();
		expect(screen.getByText('oa_t1…')).toBeVisible();
		expect(screen.getByText('Never')).toBeVisible();
		expect(screen.getByText('Not used')).toBeVisible();
		expect(mockApi.listAPITokens).toHaveBeenCalledWith('tenant-1');
	});

	it('requires a name and sends the chosen expiry as the end of that local day', async () => {
		mockApi.createAPIToken.mockResolvedValue({ token: SECRET, api_token: token('t9', 'CLI') });
		render(PersonalAPITokens, { tenantId: 'tenant-1' });
		await openForm();
		await fireEvent.click(screen.getByRole('button', { name: 'Create token' }));
		expect(screen.getByText('Enter a name for the token.')).toBeVisible();
		expect(mockApi.createAPIToken).not.toHaveBeenCalled();

		await fireEvent.input(screen.getByLabelText('Token name'), { target: { value: '  CLI  ' } });
		await fireEvent.input(screen.getByLabelText('Expires (optional)'), { target: { value: '2027-01-15' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create token' }));
		await waitFor(() =>
			expect(mockApi.createAPIToken).toHaveBeenCalledWith('tenant-1', {
				name: 'CLI',
				expires_at: new Date('2027-01-15T23:59:59').toISOString()
			})
		);
	});

	it('shows the secret once, copies it, and clears it on Done', async () => {
		const writeText = vi.fn().mockResolvedValue(undefined);
		Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
		mockApi.createAPIToken.mockResolvedValue({ token: SECRET, api_token: token('t9', 'CLI') });
		render(PersonalAPITokens, { tenantId: 'tenant-1' });
		await openForm();
		await fireEvent.input(screen.getByLabelText('Token name'), { target: { value: 'CLI' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create token' }));

		const field = await screen.findByLabelText('New API token');
		expect(field).toHaveValue(SECRET);
		expect(screen.getByText('CLI')).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
		expect(writeText).toHaveBeenCalledWith(SECRET);
		expect(await screen.findByText('Copied')).toBeVisible();

		await fireEvent.click(screen.getByRole('button', { name: 'Done' }));
		expect(screen.queryByLabelText('New API token')).toBeNull();
		expect(document.body.innerHTML).not.toContain(SECRET);
	});

	it('reports a failed copy', async () => {
		Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn().mockRejectedValue(new Error('denied')) }, configurable: true });
		mockApi.createAPIToken.mockResolvedValue({ token: SECRET, api_token: token('t9', 'CLI') });
		render(PersonalAPITokens, { tenantId: 'tenant-1' });
		await openForm();
		await fireEvent.input(screen.getByLabelText('Token name'), { target: { value: 'CLI' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create token' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Copy' }));
		expect(await screen.findByText(/Copy failed/)).toBeVisible();
	});

	it('clears the secret on navigation and on workspace switch', async () => {
		mockApi.createAPIToken
			.mockResolvedValueOnce({ token: SECRET, api_token: token('t9', 'CLI') })
			.mockResolvedValueOnce({ token: SECRET, api_token: token('t10', 'CLI again') });
		const view = render(PersonalAPITokens, { tenantId: 'tenant-1' });
		await openForm();
		await fireEvent.input(screen.getByLabelText('Token name'), { target: { value: 'CLI' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create token' }));
		await screen.findByLabelText('New API token');

		navigation.before.forEach((fn) => fn());
		await tick();
		expect(document.body.innerHTML).not.toContain(SECRET);

		await openForm();
		await fireEvent.input(screen.getByLabelText('Token name'), { target: { value: 'CLI' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create token' }));
		await screen.findByLabelText('New API token');
		await view.rerender({ tenantId: 'tenant-2' });
		await tick();
		expect(document.body.innerHTML).not.toContain(SECRET);
		expect(mockApi.listAPITokens).toHaveBeenLastCalledWith('tenant-2');
	});

	it('discards a create response that arrives after a workspace switch', async () => {
		let finish!: (value: unknown) => void;
		mockApi.createAPIToken.mockReturnValue(new Promise((resolve) => (finish = resolve)));
		const view = render(PersonalAPITokens, { tenantId: 'tenant-1' });
		await openForm();
		await fireEvent.input(screen.getByLabelText('Token name'), { target: { value: 'CLI' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create token' }));
		await view.rerender({ tenantId: 'tenant-2' });
		finish({ token: SECRET, api_token: token('t9', 'CLI') });
		await tick();
		await tick();
		expect(document.body.innerHTML).not.toContain(SECRET);
		expect(screen.queryByText('CLI')).toBeNull();
	});

	it('ignores a token list that arrives after a workspace switch', async () => {
		let finish!: (value: unknown) => void;
		mockApi.listAPITokens
			.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)))
			.mockResolvedValueOnce([token('t2', 'Second workspace')]);
		const view = render(PersonalAPITokens, { tenantId: 'tenant-1' });
		await view.rerender({ tenantId: 'tenant-2' });
		expect(await screen.findByText('Second workspace')).toBeVisible();
		finish([token('t1', 'First workspace')]);
		await tick();
		expect(screen.queryByText('First workspace')).toBeNull();
	});

	it('revokes a token after confirmation and shows API errors', async () => {
		mockApi.listAPITokens.mockResolvedValue([token('t1', 'Zapier sync')]);
		mockApi.revokeAPIToken.mockResolvedValue({ status: 'revoked' });
		render(PersonalAPITokens, { tenantId: 'tenant-1' });
		const revoke = await screen.findByRole('button', { name: 'Revoke Zapier sync' });

		mockConfirm.confirmAction.mockResolvedValueOnce(false);
		await fireEvent.click(revoke);
		expect(mockApi.revokeAPIToken).not.toHaveBeenCalled();

		mockConfirm.confirmAction.mockResolvedValueOnce(true);
		await fireEvent.click(revoke);
		await waitFor(() => expect(screen.queryByText('Zapier sync')).toBeNull());
		expect(mockApi.revokeAPIToken).toHaveBeenCalledWith('tenant-1', 't1');
		expect(screen.getByText('Token revoked.')).toBeVisible();
	});

	it('rejects a past expiry client-side and never writes the secret to web storage', async () => {
		const setItem = vi.spyOn(Storage.prototype, 'setItem');
		mockApi.createAPIToken.mockResolvedValue({ token: SECRET, api_token: token('t9', 'CLI') });
		render(PersonalAPITokens, { tenantId: 'tenant-1' });
		await openForm();
		await fireEvent.input(screen.getByLabelText('Token name'), { target: { value: 'CLI' } });
		await fireEvent.input(screen.getByLabelText('Expires (optional)'), { target: { value: '2020-01-01' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create token' }));
		expect(await screen.findByText('Choose a date in the future.')).toBeVisible();
		expect(mockApi.createAPIToken).not.toHaveBeenCalled();

		expect(setItem).not.toHaveBeenCalled();
		setItem.mockRestore();
	});

	it('discards a create response when the workspace switches away and back', async () => {
		let finish!: (value: unknown) => void;
		mockApi.createAPIToken.mockReturnValue(new Promise((resolve) => (finish = resolve)));
		const view = render(PersonalAPITokens, { tenantId: 'tenant-1' });
		await openForm();
		await fireEvent.input(screen.getByLabelText('Token name'), { target: { value: 'CLI' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create token' }));
		await view.rerender({ tenantId: 'tenant-2' });
		await view.rerender({ tenantId: 'tenant-1' });
		finish({ token: SECRET, api_token: token('t9', 'CLI') });
		await tick();
		await tick();
		expect(document.body.innerHTML).not.toContain(SECRET);
	});

	it('moves focus to the secret panel heading when the secret is shown', async () => {
		mockApi.createAPIToken.mockResolvedValue({ token: SECRET, api_token: token('t9', 'CLI') });
		render(PersonalAPITokens, { tenantId: 'tenant-1' });
		await openForm();
		await fireEvent.input(screen.getByLabelText('Token name'), { target: { value: 'CLI' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create token' }));
		await screen.findByLabelText('New API token');
		await waitFor(() => expect(screen.getByRole('heading', { name: 'Copy your new token now' })).toHaveFocus());
	});

	it('shows load and create errors', async () => {
		mockApi.listAPITokens.mockRejectedValueOnce(new Error('list failed'));
		mockApi.createAPIToken.mockRejectedValueOnce(new Error('create failed'));
		render(PersonalAPITokens, { tenantId: 'tenant-1' });
		expect(await screen.findByText('list failed')).toBeVisible();
		await openForm();
		await fireEvent.input(screen.getByLabelText('Token name'), { target: { value: 'CLI' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create token' }));
		expect(await screen.findByText('create failed')).toBeVisible();
	});
});
