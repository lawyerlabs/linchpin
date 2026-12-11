import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/svelte';
import { get, writable } from 'svelte/store';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import type { CurrentUser } from '#lib/api.ts';
import Layout from '../../routes/+layout.svelte';

vi.mock('$app/state', () => ({
	page: { url: new URL('https://example.com/dashboard'), params: {} }
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/env/public', () => ({ PUBLIC_DEMO_MODE: undefined, PUBLIC_API_URL: 'http://localhost:8080' }));
vi.mock('#lib/api.ts', () => ({
	api: { getCurrentUser: vi.fn().mockResolvedValue({ id: 'user-1', is_instance_operator: false }), listModules: vi.fn().mockResolvedValue([]), logout: vi.fn() }
}));
vi.mock('#lib/stores/auth.ts', () => ({
	authStore: writable({ isAuthenticated: false, accessToken: null, refreshToken: null }),
	isAuthenticated: writable(false)
}));
vi.mock('#lib/stores/role.ts', () => ({
	loadTenantRole: vi.fn(),
	resetTenantRole: vi.fn(),
	instanceOperator: writable(false),
	tenantMatterLabels: writable({ singular: 'Matter', plural: 'Matters' }),
	tenantRole: writable(null)
}));
vi.mock('#lib/stores/ai.ts', () => ({ aiEnabled: writable(false) }));
vi.mock('#lib/stores/createOrg.ts', () => ({ openCreateOrg: writable(false) }));
vi.mock('#lib/plugins/index.ts', () => ({
	pluginManager: {
		subscribe: writable([]).subscribe,
		getNavigation: vi.fn().mockReturnValue([]),
		loadPlugins: vi.fn().mockResolvedValue(undefined),
		clear: vi.fn()
	}
}));
vi.mock('#lib/components/shell/AppSidebar.svelte', () => ({ default: function () {} }));
vi.mock('#lib/components/shell/WorkspaceSearch.svelte', () => ({ default: function () {} }));
vi.mock('#lib/components/shell/MobileTopBar.svelte', () => ({ default: function () {} }));
vi.mock('#lib/components/ChatBubble.svelte', () => ({ default: function () {} }));
vi.mock('#lib/components/BackupHealthBanner.svelte', () => ({ default: function () {} }));
vi.mock('#lib/components/ConfirmHost.svelte', () => ({ default: function () {} }));
vi.mock('#lib/components/CreateOrganizationDialog.svelte', () => ({ default: function () {} }));
vi.mock('#lib/components/ui/sonner/index.ts', () => ({ Toaster: function () {} }));

describe('app shell main landmark (rendered, signed-in)', () => {
	it('ignores stale operator responses after the account changes', async () => {
		let resolveFirst: (user: CurrentUser) => void;
		let resolveSecond: (user: CurrentUser) => void;
		const api = await import('#lib/api.ts');
		const getCurrentUser = vi.mocked(api.api.getCurrentUser).mockReset()
			.mockReturnValueOnce(new Promise((resolve) => { resolveFirst = resolve; }))
			.mockReturnValueOnce(new Promise((resolve) => { resolveSecond = resolve; }));
		const auth = await import('#lib/stores/auth.ts');
		const role = await import('#lib/stores/role.ts');
		(auth.authStore as unknown as { set: (v: unknown) => void }).set({ isAuthenticated: true, accessToken: 'first', refreshToken: null });
		(auth.isAuthenticated as unknown as { set: (v: boolean) => void }).set(true);
		render(Layout, { props: { children: () => {} } } as never);
		await vi.waitFor(() => expect(getCurrentUser).toHaveBeenCalledTimes(1));
		(auth.authStore as unknown as { set: (v: unknown) => void }).set({ isAuthenticated: true, accessToken: 'second', refreshToken: null });
		await vi.waitFor(() => expect(getCurrentUser).toHaveBeenCalledTimes(2));
		resolveSecond!({ id: 'user-2', email: '', name: '', created_at: '', is_instance_operator: false });
		await vi.waitFor(() => expect(get(role.instanceOperator)).toBe(false));
		resolveFirst!({ id: 'user-1', email: '', name: '', created_at: '', is_instance_operator: true });
		await Promise.resolve();
		expect(get(role.instanceOperator)).toBe(false);
		(auth.isAuthenticated as unknown as { set: (v: boolean) => void }).set(false);
		getCurrentUser.mockResolvedValue({ id: 'user-1', email: '', name: '', created_at: '', is_instance_operator: false });
	});

	it('places the shared id on Sidebar.Inset after the skip link when signed in', async () => {
		const auth = await import('#lib/stores/auth.ts');
		(auth.isAuthenticated as unknown as { set: (v: boolean) => void }).set(true);
		try {
			const { container } = render(Layout, { props: { children: () => {} } } as never);

			const skip = screen.getByRole('link', { name: 'Skip to main content' });
			expect(skip).toHaveAttribute('href', '#main-content');
			const target = container.querySelector('#main-content');
			expect(target).not.toBeNull();
			expect(target).toHaveAttribute('tabindex', '-1');
			expect(container.querySelectorAll('#main-content')).toHaveLength(1);
		} finally {
			(auth.isAuthenticated as unknown as { set: (v: boolean) => void }).set(false);
		}
	});
});

describe('app shell main landmark (rendered)', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
	});

	afterEach(() => {
		cleanup();
	});

	it('renders the skip link first, targeting a focusable main with the shared id when signed out', () => {
		const { container } = render(Layout, { props: { children: () => {} } } as never);

		const skip = screen.getByRole('link', { name: 'Skip to main content' });
		expect(skip).toHaveAttribute('href', '#main-content');
		const focusables = container.querySelectorAll('a[href], button, input, select, textarea, [tabindex]');
		expect(focusables[0]).toBe(skip);

		const main = container.querySelector('main#main-content');
		expect(main).not.toBeNull();
		expect(main).toHaveAttribute('tabindex', '-1');
	});
});
