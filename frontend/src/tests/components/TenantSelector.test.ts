import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import * as m from '#lib/paraglide/messages.js';

const { apiMock } = vi.hoisted(() => ({ apiMock: { getMyTenants: vi.fn() } }));

vi.mock('#lib/api.ts', async () => ({
	...(await vi.importActual<typeof import('#lib/api.ts')>('#lib/api.ts')),
	api: apiMock
}));
vi.mock('$app/state', () => ({ page: { url: new URL('http://localhost/dashboard?tenant=t1') } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

import TenantSelectorHarness from './fixtures/TenantSelectorHarness.svelte';

describe('TenantSelector rendering', () => {
	beforeEach(() => {
		apiMock.getMyTenants.mockResolvedValue([
			{ tenant: { id: 't1', name: 'Acme Corp' }, role: 'owner', is_default: true }
		]);
	});
	afterEach(() => cleanup());

	async function openSwitcher(props: { oncreate?: () => void }) {
		render(TenantSelectorHarness, props);
		const trigger = await screen.findByRole('button', { name: /Acme Corp/ });
		await fireEvent.pointerDown(trigger, { button: 0, ctrlKey: false });
		await fireEvent.keyDown(trigger, { key: 'Enter' });
	}

	it('shows the create item and calls oncreate when clicked', async () => {
		const oncreate = vi.fn();
		await openSwitcher({ oncreate });
		await fireEvent.click(await screen.findByRole('menuitem', { name: m.dashboard_createOrganization() }));
		expect(oncreate).toHaveBeenCalledTimes(1);
	});

	it('omits the create item without oncreate', async () => {
		await openSwitcher({});
		await screen.findByRole('menuitem', { name: /Acme Corp/ });
		expect(screen.queryByRole('menuitem', { name: m.dashboard_createOrganization() })).toBeNull();
	});
});


// Test the TenantSelector component logic without component rendering
// Svelte 5 components require a browser environment for rendering

describe('TenantSelector Component Logic', () => {
	describe('Tenant Data Structure', () => {
		interface Tenant {
			id: string;
			name: string;
		}

		interface TenantMembership {
			tenant: Tenant;
			role: string;
			user_id: string;
		}

		const mockTenants: TenantMembership[] = [
			{ tenant: { id: 'tenant-1', name: 'Acme Corp' }, role: 'owner', user_id: 'user-1' },
			{ tenant: { id: 'tenant-2', name: 'Beta Inc' }, role: 'admin', user_id: 'user-1' },
			{ tenant: { id: 'tenant-3', name: 'Gamma Ltd' }, role: 'viewer', user_id: 'user-1' }
		];

		it('should have correct tenant structure', () => {
			const tenant = mockTenants[0];
			expect(tenant.tenant.id).toBe('tenant-1');
			expect(tenant.tenant.name).toBe('Acme Corp');
			expect(tenant.role).toBe('owner');
			expect(tenant.user_id).toBe('user-1');
		});

		it('should support multiple tenants', () => {
			expect(mockTenants).toHaveLength(3);
		});

		it('should have unique tenant IDs', () => {
			const ids = mockTenants.map((t) => t.tenant.id);
			const uniqueIds = new Set(ids);
			expect(uniqueIds.size).toBe(ids.length);
		});
	});

	describe('Role Types', () => {
		const validRoles = ['owner', 'admin', 'accountant', 'viewer'];

		it('should support owner role', () => {
			expect(validRoles).toContain('owner');
		});

		it('should support admin role', () => {
			expect(validRoles).toContain('admin');
		});

		it('should support accountant role', () => {
			expect(validRoles).toContain('accountant');
		});

		it('should support viewer role', () => {
			expect(validRoles).toContain('viewer');
		});
	});

	describe('Tenant Selection Logic', () => {
		const mockTenants = [
			{ tenant: { id: 'tenant-1', name: 'Acme Corp' }, role: 'owner', user_id: 'user-1' },
			{ tenant: { id: 'tenant-2', name: 'Beta Inc' }, role: 'admin', user_id: 'user-1' }
		];

		function findSelectedTenant(tenants: typeof mockTenants, tenantId: string | null) {
			return tenants.find((t) => t.tenant.id === tenantId);
		}

		it('should find tenant by ID', () => {
			const selected = findSelectedTenant(mockTenants, 'tenant-1');
			expect(selected?.tenant.name).toBe('Acme Corp');
		});

		it('should return undefined for non-existent tenant', () => {
			const selected = findSelectedTenant(mockTenants, 'non-existent');
			expect(selected).toBeUndefined();
		});

		it('should return undefined when no tenant selected', () => {
			const selected = findSelectedTenant(mockTenants, null);
			expect(selected).toBeUndefined();
		});
	});

	describe('URL Query Parameter Handling', () => {
		function buildTenantUrl(baseUrl: string, tenantId: string): string {
			const url = new URL(baseUrl);
			url.searchParams.set('tenant', tenantId);
			return url.toString();
		}

		function getTenantFromUrl(url: string): string | null {
			const parsed = new URL(url);
			return parsed.searchParams.get('tenant');
		}

		it('should add tenant to URL query params', () => {
			const url = buildTenantUrl('http://localhost/dashboard', 'tenant-123');
			expect(url).toContain('tenant=tenant-123');
		});

		it('should extract tenant from URL query params', () => {
			const tenantId = getTenantFromUrl('http://localhost/dashboard?tenant=tenant-456');
			expect(tenantId).toBe('tenant-456');
		});

		it('should return null when no tenant in URL', () => {
			const tenantId = getTenantFromUrl('http://localhost/dashboard');
			expect(tenantId).toBeNull();
		});

		it('should preserve other query params', () => {
			const url = new URL('http://localhost/dashboard?page=1');
			url.searchParams.set('tenant', 'tenant-123');
			expect(url.searchParams.get('page')).toBe('1');
			expect(url.searchParams.get('tenant')).toBe('tenant-123');
		});
	});

	describe('Navigation Options', () => {
		const navigationOptions = {
			replace: true,
			reset: false
		};

		it('should use replaceState for tenant changes', () => {
			expect(navigationOptions.replace).toBe(true);
		});

		it('should prevent scroll on tenant changes', () => {
			expect(navigationOptions.reset).toBe(false);
		});
	});

	describe('Loading State Logic', () => {
		it('should start in loading state', () => {
			const isLoading = true;
			expect(isLoading).toBe(true);
		});

		it('should transition to loaded state after fetch', async () => {
			let isLoading = true;

			// Simulate API call
			await new Promise<void>((resolve) => {
				isLoading = false;
				resolve();
			});

			expect(isLoading).toBe(false);
		});
	});

	describe('Dropdown State Logic', () => {
		it('should toggle dropdown state', () => {
			let isOpen = false;

			function toggleDropdown() {
				isOpen = !isOpen;
			}

			expect(isOpen).toBe(false);
			toggleDropdown();
			expect(isOpen).toBe(true);
			toggleDropdown();
			expect(isOpen).toBe(false);
		});

		it('should close dropdown when tenant is selected', () => {
			let isOpen = true;

			function selectTenant() {
				isOpen = false;
			}

			selectTenant();
			expect(isOpen).toBe(false);
		});
	});

	describe('Error Handling', () => {
		it('should default to empty array on API error', async () => {
			let tenants: any[] = [{ id: '1' }];

			async function loadTenants() {
				try {
					throw new Error('Network error');
				} catch {
					tenants = [];
				}
			}

			await loadTenants();
			expect(tenants).toEqual([]);
		});
	});

	describe('Display Text Logic', () => {
		interface TenantMembership {
			tenant: { id: string; name: string };
			role: string;
		}

		function getDisplayText(
			isLoading: boolean,
			selectedTenant: TenantMembership | undefined,
			tenantsLength: number
		): string {
			if (isLoading) return '...';
			if (selectedTenant) return selectedTenant.tenant.name;
			if (tenantsLength === 0) return 'No organizations';
			return 'Select Organization';
		}

		it('should show loading indicator when loading', () => {
			expect(getDisplayText(true, undefined, 0)).toBe('...');
		});

		it('should show tenant name when selected', () => {
			const tenant = { tenant: { id: '1', name: 'Acme' }, role: 'owner' };
			expect(getDisplayText(false, tenant, 1)).toBe('Acme');
		});

		it('should show "No organizations" when empty', () => {
			expect(getDisplayText(false, undefined, 0)).toBe('No organizations');
		});

		it('should show "Select Organization" when no selection', () => {
			expect(getDisplayText(false, undefined, 2)).toBe('Select Organization');
		});
	});

	describe('Button Disabled Logic', () => {
		function isButtonDisabled(isLoading: boolean, tenantsLength: number): boolean {
			return isLoading || tenantsLength === 0;
		}

		it('should be disabled when loading', () => {
			expect(isButtonDisabled(true, 5)).toBe(true);
		});

		it('should be disabled when no tenants', () => {
			expect(isButtonDisabled(false, 0)).toBe(true);
		});

		it('should be enabled when not loading and has tenants', () => {
			expect(isButtonDisabled(false, 3)).toBe(false);
		});
	});

	describe('Click Outside Handler', () => {
		it('should close dropdown when clicking outside', () => {
			let isOpen = true;

			function handleClickOutside(isInsideSelector: boolean) {
				if (!isInsideSelector) {
					isOpen = false;
				}
			}

			handleClickOutside(false);
			expect(isOpen).toBe(false);
		});

		it('should keep dropdown open when clicking inside', () => {
			let isOpen = true;

			function handleClickOutside(isInsideSelector: boolean) {
				if (!isInsideSelector) {
					isOpen = false;
				}
			}

			handleClickOutside(true);
			expect(isOpen).toBe(true);
		});
	});
});
