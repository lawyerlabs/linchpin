import { beforeEach, describe, expect, it, vi } from 'vitest';
import { get } from 'svelte/store';

const mockApi = vi.hoisted(() => ({ getCurrentUser: vi.fn() }));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));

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
});
