import { describe, it, expect } from 'vitest';
import { can, type Permission } from '#lib/utils/permissions.ts';

const everything: Permission[] = ['contacts', 'tasks', 'task_boards', 'settings'];

describe('can', () => {
	it('lets owners and admins change everything', () => {
		for (const role of ['owner', 'admin']) {
			for (const permission of everything) expect(can(role, permission)).toBe(true);
		}
	});

	it('lets accountants work matters and contacts but not manage boards or settings', () => {
		for (const permission of everything.filter((p) => p !== 'settings' && p !== 'task_boards')) {
			expect(can('accountant', permission)).toBe(true);
		}
		expect(can('accountant', 'settings')).toBe(false);
		expect(can('accountant', 'task_boards')).toBe(false);
	});

	it('lets viewers change nothing', () => {
		for (const permission of everything) expect(can('viewer', permission)).toBe(false);
	});

	it('offers nothing to a role it does not know', () => {
		expect(can('intern', 'contacts')).toBe(false);
	});

	it('offers everything while the role is not known yet, since the API enforces the rules', () => {
		expect(can(null, 'contacts')).toBe(true);
		expect(can(undefined, 'settings')).toBe(true);
	});
});
