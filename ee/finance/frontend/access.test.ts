import { describe, expect, it } from 'vitest';
import { canApproveFinance, canWriteFinance } from './access.ts';

const on = new Set(['finance']);

describe('finance access', () => {
	it('lets accountants write but not approve', () => {
		expect(canWriteFinance('accountant', on)).toBe(true);
		expect(canApproveFinance('accountant', on)).toBe(false);
	});

	it('lets owners and admins approve', () => {
		for (const role of ['owner', 'admin']) expect(canApproveFinance(role, on)).toBe(true);
	});

	it('refuses viewers, unknown roles and a read-only module', () => {
		expect(canApproveFinance('viewer', on)).toBe(false);
		expect(canApproveFinance(null, on)).toBe(false);
		expect(canApproveFinance('owner', new Set())).toBe(false);
	});
});

describe('reporting group access', () => {
	it('lets only a Finance owner manage groups', async () => {
		const { canManageGroups } = await import('./access.ts');
		expect(canManageGroups('owner', on)).toBe(true);
		for (const role of ['admin', 'accountant', 'viewer', null]) expect(canManageGroups(role, on)).toBe(false);
		expect(canManageGroups('owner', new Set())).toBe(false);
	});
});
