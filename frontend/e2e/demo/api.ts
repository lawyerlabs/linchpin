import { DEMO_API_URL } from './utils';

const DEMO_SECRET = process.env.DEMO_RESET_SECRET || '';

export interface EntityStatus {
	count: number;
	keys: string[];
}

export interface DemoStatus {
	user: number;
	contacts: EntityStatus;
}

/**
 * Expected demo data counts and key identifiers.
 * Update these when seed data changes.
 */
export const EXPECTED_DEMO_DATA = {
	contacts: {
		count: 7,
		keys: ['Lakeshore Legal LLP', 'Rideau Consulting Inc.', 'Harbourfront Advisory']
	}
};

/**
 * Trigger demo reset for a specific user
 */
export async function triggerDemoReset(userNum: number): Promise<void> {
	const response = await fetch(`${DEMO_API_URL}/api/demo/reset?user=${userNum}`, {
		method: 'POST',
		headers: {
			'X-Demo-Secret': DEMO_SECRET
		}
	});

	if (!response.ok) {
		throw new Error(`Demo reset failed: ${response.status} ${await response.text()}`);
	}
}

/**
 * Get demo status (counts and key identifiers) for a specific user
 */
export async function getDemoStatus(userNum: number): Promise<DemoStatus> {
	const response = await fetch(`${DEMO_API_URL}/api/demo/status?user=${userNum}`, {
		headers: {
			'X-Demo-Secret': DEMO_SECRET
		}
	});

	if (!response.ok) {
		throw new Error(`Demo status failed: ${response.status} ${await response.text()}`);
	}

	return response.json();
}
