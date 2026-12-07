import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { cleanup, render, screen } from '@testing-library/svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import SetupCenter from '#lib/components/SetupCenter.svelte';
import type { Tenant } from '#lib/api.ts';

function createTenant(overrides: Partial<Tenant> = {}): Tenant {
	return {
		id: 'tenant-1',
		name: 'Acme Corp',
		slug: 'acme',
		schema_name: 'tenant_acme',
		settings: {
			country_code: 'EE',
			timezone: 'America/Toronto',
			date_format: 'YYYY-MM-DD'
		},
		is_active: true,
		onboarding_completed: false,
		created_at: '2026-01-01T00:00:00Z',
		updated_at: '2026-01-01T00:00:00Z',
		...overrides
	};
}

describe('SetupCenter', () => {
	afterEach(() => {
		cleanup();
	});

	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
	});

	it('shows the company profile as the next setup task', () => {
		render(SetupCenter, { tenant: createTenant() });

		expect(screen.getByText('Setup center')).toBeInTheDocument();
		expect(screen.getByText('0/2')).toBeInTheDocument();
		expect(screen.getAllByText('Company profile')).not.toHaveLength(0);
		expect(screen.getAllByText('Next')).not.toHaveLength(0);
	});

	it('marks the company profile done once it has contact or registration details', () => {
		render(SetupCenter, {
			tenant: createTenant({
				settings: {
					country_code: 'EE',
					timezone: 'America/Toronto',
					date_format: 'YYYY-MM-DD',
					reg_code: '12345678'
				}
			})
		});

		expect(screen.getByText('1/2')).toBeInTheDocument();
		expect(screen.getAllByText('Done')).toHaveLength(1);
		expect(screen.queryByRole('button', { name: 'Continue guided setup' })).not.toBeInTheDocument();
	});
});
