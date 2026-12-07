import { describe, expect, it } from 'vitest';
import type { TenantUser } from '#lib/api.ts';
import { userLabel, userLabelById } from '#lib/utils/userLabel.ts';

const user = (overrides: Partial<TenantUser> & Pick<TenantUser, 'user_id'>): TenantUser =>
	({ role: 'member', is_active: true, ...overrides }) as TenantUser;

describe('userLabel', () => {
	it('returns name when present', () => {
		expect(userLabel(user({ user_id: 'abc', name: 'Alice' }))).toBe('Alice');
	});
	it('returns email when no name', () => {
		expect(userLabel(user({ user_id: 'abc', email: 'alice@example.com' }))).toBe('alice@example.com');
	});
	it('returns shortened id when neither name nor email', () => {
		expect(userLabel(user({ user_id: '12345678abcdef' }))).toBe('12345678…');
	});
	it('returns "-" for null', () => {
		expect(userLabel(null)).toBe('-');
	});
});

describe('userLabelById', () => {
	const list = [
		user({ user_id: 'u1', name: 'Bob' }),
		user({ user_id: 'u2', email: 'carol@example.com' }),
	];
	const map = new Map(list.map((u) => [u.user_id, u]));

	it('resolves name from array', () => {
		expect(userLabelById('u1', list)).toBe('Bob');
	});
	it('resolves email from map', () => {
		expect(userLabelById('u2', map)).toBe('carol@example.com');
	});
	it('returns shortened id for unknown id (array)', () => {
		expect(userLabelById('deadbeef1234', list)).toBe('deadbeef…');
	});
	it('returns shortened id for unknown id (map)', () => {
		expect(userLabelById('deadbeef1234', map)).toBe('deadbeef…');
	});
	it('returns "-" for empty id', () => {
		expect(userLabelById('', list)).toBe('-');
	});
	it('returns "-" for null', () => {
		expect(userLabelById(null, list)).toBe('-');
	});
});
