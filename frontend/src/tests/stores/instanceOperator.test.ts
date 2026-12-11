import { beforeEach, describe, expect, it, vi } from 'vitest';
import { get } from 'svelte/store';

const mockApi = vi.hoisted(() => ({ getCurrentUser: vi.fn() }));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));
const auth = vi.hoisted(() => {
	let state = { refreshToken: null as string | null };
	const subs = new Set<(s: typeof state) => void>();
	return {
		authStore: {
			subscribe(fn: (s: typeof state) => void) { subs.add(fn); fn(state); return () => subs.delete(fn); }
		},
		signIn(refreshToken: string | null) { state = { refreshToken }; subs.forEach((fn) => fn(state)); }
	};
});
vi.mock('#lib/stores/auth.ts', () => ({ authStore: auth.authStore }));

import { instanceOperator, loadInstanceOperator, resetInstanceOperator } from '#lib/stores/instanceOperator.ts';

describe('instance operator store', () => {
	beforeEach(() => {
		vi.clearAllMocks();
		resetInstanceOperator();
	});

	it.each([true, false])('loads operator flag %s', async (is_instance_operator) => {
		mockApi.getCurrentUser.mockResolvedValue({ is_instance_operator });
		await loadInstanceOperator();
		expect(get(instanceOperator)).toBe(is_instance_operator);
	});

	it('fails closed when current user cannot load', async () => {
		mockApi.getCurrentUser.mockRejectedValue(new Error('network'));
		await loadInstanceOperator();
		expect(get(instanceOperator)).toBe(false);
	});

	it('clears a cached operator at once when another person signs in', async () => {
		mockApi.getCurrentUser
			.mockResolvedValueOnce({ is_instance_operator: true })
			.mockReturnValueOnce(new Promise(() => {}));
		auth.signIn('operator-session');
		await loadInstanceOperator();
		expect(get(instanceOperator)).toBe(true);
		auth.signIn('staff-session');
		expect(get(instanceOperator)).toBe(false);
	});

	it('drops the previous person when another signs in without signing out', async () => {
		let answerFirst!: (u: { is_instance_operator: boolean }) => void;
		mockApi.getCurrentUser
			.mockReturnValueOnce(new Promise((r) => (answerFirst = r)))
			.mockResolvedValueOnce({ is_instance_operator: false });
		auth.signIn('operator-session');
		auth.signIn('staff-session');
		answerFirst({ is_instance_operator: true });
		await loadInstanceOperator();
		await Promise.resolve();
		expect(get(instanceOperator)).toBe(false);
	});
});
