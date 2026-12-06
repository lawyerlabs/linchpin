import { beforeEach, describe, expect, it, vi } from 'vitest';
import { isRedirect } from '@sveltejs/kit';

const publicEnv = vi.hoisted(() => ({
	PUBLIC_API_URL: 'http://localhost:8080' as string | undefined,
	PUBLIC_DEMO_MODE: undefined as string | undefined,
	PUBLIC_LANDING_PAGE: undefined as string | undefined
}));
const appEnv = vi.hoisted(() => ({ browser: true, building: false, dev: true, version: 'test' }));
const auth = vi.hoisted(() => ({ isAuthenticated: false }));

vi.mock('$app/env/public', () => publicEnv);
vi.mock('$app/env', () => appEnv);
vi.mock('#lib/api.ts', () => ({ api: auth }));

import { load } from '../../routes/+page.ts';

function redirectTarget(): string | undefined {
	try {
		load();
	} catch (error) {
		if (isRedirect(error)) return error.location;
		throw error;
	}
	return undefined;
}

describe('root page', () => {
	beforeEach(() => {
		publicEnv.PUBLIC_LANDING_PAGE = undefined;
		appEnv.browser = true;
		auth.isAuthenticated = false;
	});

	it('shows the public landing page by default', () => {
		expect(redirectTarget()).toBeUndefined();
		publicEnv.PUBLIC_LANDING_PAGE = 'true';
		expect(redirectTarget()).toBeUndefined();
	});

	describe('with PUBLIC_LANDING_PAGE=false, as on a self-hosted server', () => {
		beforeEach(() => {
			publicEnv.PUBLIC_LANDING_PAGE = 'false';
		});

		it('sends a first visit to sign in, where the first person creates the owner account', () => {
			appEnv.browser = false; // the server answers a typed-in address
			expect(redirectTarget()).toBe('/login');
		});

		it('sends signed-out visitors to sign in', () => {
			expect(redirectTarget()).toBe('/login');
		});

		it('sends signed-in staff to the dashboard', () => {
			auth.isAuthenticated = true;
			expect(redirectTarget()).toBe('/dashboard');
		});
	});
});
