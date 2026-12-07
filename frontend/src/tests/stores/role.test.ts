import { beforeEach, describe, expect, it, vi } from 'vitest';
import { get } from 'svelte/store';

const mockApi = vi.hoisted(() => ({ getMyTenants: vi.fn() }));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));

import { canWrite, getMemberships, loadTenantRole, resetTenantRole, tenantRole } from '#lib/stores/role.ts';

const membership = (id: string, role: string) => ({ tenant: { id }, role, is_default: false });

describe('tenant role store', () => {
	beforeEach(() => {
		vi.clearAllMocks();
		resetTenantRole();
	});

	it('finds the role in the tenant on screen and updates what may be changed', async () => {
		mockApi.getMyTenants.mockResolvedValue([membership('t1', 'viewer'), membership('t2', 'accountant')]);

		await loadTenantRole('t1');
		expect(get(tenantRole)).toBe('viewer');
		expect(get(canWrite)('contacts')).toBe(false);

		await loadTenantRole('t2');
		expect(get(tenantRole)).toBe('accountant');
		expect(get(canWrite)('contacts')).toBe(true);
	});

	it('asks for the memberships once while the tenant changes', async () => {
		mockApi.getMyTenants.mockResolvedValue([membership('t1', 'owner'), membership('t2', 'viewer')]);

		await loadTenantRole('t1');
		await loadTenantRole('t2');

		expect(mockApi.getMyTenants).toHaveBeenCalledTimes(1);
	});

	it('leaves the role unknown, which offers everything, when there is no tenant or it is not a member', async () => {
		mockApi.getMyTenants.mockResolvedValue([membership('t1', 'viewer')]);

		await loadTenantRole(null);
		expect(get(tenantRole)).toBeNull();
		await loadTenantRole('other');
		expect(get(tenantRole)).toBeNull();
		expect(get(canWrite)('contacts')).toBe(true);
	});

	it('retries the lookup after a failure instead of remembering it', async () => {
		mockApi.getMyTenants.mockRejectedValueOnce(new Error('network')).mockResolvedValueOnce([membership('t1', 'viewer')]);

		await loadTenantRole('t1');
		expect(get(tenantRole)).toBeNull();
		await loadTenantRole('t1');
		expect(get(tenantRole)).toBe('viewer');
	});
});

describe('cached memberships', () => {
	beforeEach(() => {
		vi.clearAllMocks();
		resetTenantRole();
	});

	it('serves the cache until a refresh is requested', async () => {
		mockApi.getMyTenants
			.mockResolvedValueOnce([membership('t1', 'owner')])
			.mockResolvedValueOnce([membership('t2', 'viewer')]);

		await getMemberships();
		await getMemberships();
		expect(mockApi.getMyTenants).toHaveBeenCalledTimes(1);

		const refreshed = await getMemberships(true);
		expect(refreshed[0].tenant.id).toBe('t2');
		expect(mockApi.getMyTenants).toHaveBeenCalledTimes(2);
	});

	it('forgets a failed request so the next call asks again', async () => {
		mockApi.getMyTenants
			.mockRejectedValueOnce(new Error('network'))
			.mockResolvedValueOnce([membership('t1', 'viewer')]);

		await expect(getMemberships()).rejects.toThrow('network');
		await expect(getMemberships()).resolves.toEqual([membership('t1', 'viewer')]);
		expect(mockApi.getMyTenants).toHaveBeenCalledTimes(2);
	});
});
