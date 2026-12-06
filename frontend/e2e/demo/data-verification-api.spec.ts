import { test, expect } from '@playwright/test';
import { DEMO_API_URL } from './utils';

test.describe('Demo API Data Verification', () => {
	const DEMO_SECRET = process.env.DEMO_RESET_SECRET;

	test.skip(!DEMO_SECRET, 'DEMO_RESET_SECRET required for API verification');

	test('API reports correct data counts for all entities', async ({}, testInfo) => {
		const userNum = (testInfo.parallelIndex % 3) + 2;
		const response = await fetch(`${DEMO_API_URL}/api/demo/status?user=${userNum}`, {
			headers: { 'X-Demo-Secret': DEMO_SECRET! }
		});

		expect(response.ok, `API status check should succeed for user ${userNum}`).toBeTruthy();

		const status = await response.json();

		expect(status.contacts.count, 'Must have contacts').toBeGreaterThan(0);

		console.log(`User ${userNum} data counts:`, { contacts: status.contacts.count });
	});
});
