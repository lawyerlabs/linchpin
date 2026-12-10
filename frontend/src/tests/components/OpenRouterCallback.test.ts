import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import { HttpError } from '#lib/errors.ts';
import { page } from '../mocks/app/state.svelte';

const mockApi = vi.hoisted(() => ({ completeOpenRouterConnect: vi.fn(), startOpenRouterConnect: vi.fn() }));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));
const navigation = vi.hoisted(() => ({ replaceState: vi.fn() }));
vi.mock('$app/navigation', () => navigation);

import Callback from '../../routes/settings/api-access/openrouter/callback/+page.svelte';
import { beginOpenRouterConnect, takeOpenRouterTenant } from '#lib/openrouter-connect.ts';

const visit = (query: string) => {
	page.url = new URL('http://localhost/settings/api-access/openrouter/callback' + query);
};

describe('OpenRouter callback', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		vi.clearAllMocks();
		sessionStorage.clear();
	});
	afterEach(() => cleanup());

	it('starts the sign-in, remembers the workspace and sends the browser to OpenRouter', async () => {
		mockApi.startOpenRouterConnect.mockResolvedValue({ authorization_url: 'https://openrouter.ai/auth?code_challenge=x' });
		const go = vi.fn();
		await beginOpenRouterConnect('firm', go);
		expect(mockApi.startOpenRouterConnect).toHaveBeenCalledWith('firm');
		expect(go).toHaveBeenCalledWith('https://openrouter.ai/auth?code_challenge=x');
		expect(takeOpenRouterTenant()).toBe('firm');
		expect(takeOpenRouterTenant(), 'the workspace is read once').toBe('');
	});

	it('completes the connection for the workspace that started it and hides the code', async () => {
		sessionStorage.setItem('linchpin.openrouterConnect.tenant', 'firm');
		visit('?code=one-time-code&tenant=other');
		mockApi.completeOpenRouterConnect.mockResolvedValue({ id: 'ai.openrouter', configured: true });
		render(Callback);
		expect(await screen.findByText(/OpenRouter is connected/)).toBeVisible();
		expect(mockApi.completeOpenRouterConnect).toHaveBeenCalledWith('firm', 'one-time-code');
		const cleaned = navigation.replaceState.mock.calls[0][0] as URL;
		expect(cleaned.searchParams.has('code')).toBe(false);
		expect(screen.getByRole('link', { name: 'Back to Provider keys' })).toHaveAttribute(
			'href',
			'/settings/api-access?tenant=firm#providers'
		);
	});

	it('falls back to the workspace in the address when this tab did not start the sign-in', async () => {
		visit('?code=c&tenant=firm');
		mockApi.completeOpenRouterConnect.mockRejectedValue(new HttpError('The OpenRouter sign-in expired or was started from another session. Start again.', 400));
		render(Callback);
		expect(await screen.findByText(/Start again/)).toBeVisible();
		expect(mockApi.completeOpenRouterConnect).toHaveBeenCalledWith('firm', 'c');
	});

	it('explains a sign-in cancelled at OpenRouter without calling the API', async () => {
		sessionStorage.setItem('linchpin.openrouterConnect.tenant', 'firm');
		visit('');
		render(Callback);
		expect(await screen.findByText(/connection was cancelled/)).toBeVisible();
		expect(mockApi.completeOpenRouterConnect).not.toHaveBeenCalled();
	});

	it('asks to start again when no workspace is known', async () => {
		visit('?code=c');
		render(Callback);
		expect(await screen.findByText(/Start again from Provider keys/)).toBeVisible();
		expect(mockApi.completeOpenRouterConnect).not.toHaveBeenCalled();
	});

	it('says when OpenRouter is unavailable', async () => {
		sessionStorage.setItem('linchpin.openrouterConnect.tenant', 'firm');
		visit('?code=c');
		mockApi.completeOpenRouterConnect.mockRejectedValue(new HttpError('OpenRouter is unavailable.', 502));
		render(Callback);
		expect(await screen.findByText(/OpenRouter is unavailable right now/)).toBeVisible();
	});
});
