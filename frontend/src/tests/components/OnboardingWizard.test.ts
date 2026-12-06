import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import * as m from '#lib/paraglide/messages.js';
import type { Tenant } from '#lib/api.ts';

const { apiMock } = vi.hoisted(() => ({
	apiMock: {
		updateTenant: vi.fn(),
		createSampleMatter: vi.fn(),
		completeOnboarding: vi.fn(),
		getTenant: vi.fn(),
		getCurrentUser: vi.fn(),
		updateCurrentUser: vi.fn(),
		listStarterTemplates: vi.fn(),
		installStarterTemplate: vi.fn(),
		applyTaskTemplate: vi.fn()
	}
}));

vi.mock('#lib/api.ts', async () => {
	const actual = await vi.importActual<typeof import('#lib/api.ts')>('#lib/api.ts');
	return { ...actual, api: apiMock };
});

import OnboardingWizard from '#lib/components/OnboardingWizard.svelte';

function tenant(overrides: Partial<Tenant> = {}): Tenant {
	return {
		id: 'tenant-1',
		name: 'Synthetic Firm',
		slug: 'synthetic-firm',
		schema_name: 'tenant_synthetic',
		settings: { country_code: 'CA', timezone: 'America/Toronto', date_format: 'YYYY-MM-DD' },
		is_active: true,
		onboarding_completed: false,
		created_at: '2026-01-01T00:00:00Z',
		updated_at: '2026-01-01T00:00:00Z',
		...overrides
	};
}

async function next() {
	await fireEvent.click(screen.getByRole('button', { name: m.onboarding_continue() }));
}

// Advances from About you to the final sample step (about → firm → practice → sample).
async function goToLastStep() {
	await screen.findByDisplayValue('Synthetic User');
	for (let i = 0; i < 3; i++) await next();
}

describe('OnboardingWizard', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		vi.clearAllMocks();
		apiMock.updateTenant.mockResolvedValue(tenant());
		apiMock.createSampleMatter.mockResolvedValue({ matter: { id: 'sample-1' }, tasks: [] });
		apiMock.applyTaskTemplate.mockResolvedValue([]);
		apiMock.completeOnboarding.mockResolvedValue({ success: true });
		apiMock.getTenant.mockResolvedValue(tenant({ onboarding_completed: true }));
		apiMock.getCurrentUser.mockResolvedValue({ id: 'u1', email: 'user@example.test', name: 'Synthetic User', license_type: '', created_at: '' });
		apiMock.updateCurrentUser.mockResolvedValue({});
		apiMock.listStarterTemplates.mockResolvedValue([
			{ key: 'contract-review', name: 'Contract review', description: 'd', version: 1, reviewed: false, practice_areas: ['10'], stages: [], tasks: [] },
			{ key: 'wills', name: 'Wills', description: 'd', version: 1, reviewed: false, practice_areas: ['50'], stages: [], tasks: [] }
		]);
		apiMock.installStarterTemplate.mockResolvedValue({ board: { id: 'b', name: 'x' }, columns: [], template: { id: 't', name: 'x' } });
	});

	afterEach(() => {
		cleanup();
	});

	it('shows the four practice steps in order, starting with About you', () => {
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn() } });

		expect(screen.getByRole('heading', { name: m.practiceOnboarding_title() })).toBeInTheDocument();
		const steps = screen.getAllByRole('listitem').map((li) => li.textContent?.trim());
		expect(steps).toEqual([
			`1. ${m.practiceOnboarding_about()}`,
			`2. ${m.practiceOnboarding_firm()}`,
			`3. ${m.practiceOnboarding_practice()}`,
			`4. ${m.practiceOnboarding_sample()}`
		]);
		expect(screen.getByText(`1. ${m.practiceOnboarding_about()}`)).toHaveAttribute('aria-current', 'step');
		expect(screen.queryByText('Company')).not.toBeInTheDocument();
	});

	it('shows the licence number only for licensed users and saves the profile first', async () => {
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });
		await screen.findByDisplayValue('Synthetic User');

		expect(screen.queryByLabelText(m.practiceOnboarding_licenseNumber())).not.toBeInTheDocument();
		await fireEvent.change(screen.getByLabelText(m.practiceOnboarding_licenseType()), { target: { value: 'paralegal' } });
		await fireEvent.input(screen.getByLabelText(m.practiceOnboarding_licenseNumber()), { target: { value: 'p-123' } });
		for (let i = 0; i < 3; i++) await next();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.updateCurrentUser).toHaveBeenCalledWith(
			expect.objectContaining({ name: 'Synthetic User', license_type: 'paralegal', license_number: 'P-123', jurisdiction: 'ON' })
		);
		expect(apiMock.updateCurrentUser.mock.invocationCallOrder[0]).toBeLessThan(
			apiMock.updateTenant.mock.invocationCallOrder[0]
		);
	});

	it('saves exact practice values, completes, then refreshes the tenant', async () => {
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.objectContaining({ onboarding_completed: true }), undefined));
		const [id, body] = apiMock.updateTenant.mock.calls[0];
		expect(id).toBe('tenant-1');
		expect(body.settings.practice_areas[0]).toEqual({ code: '00', name: 'Firm / Internal' });
		expect(body.settings.practice_areas.map((a: { code: string }) => a.code)).toEqual(['00', '10', '15', '20', '30', '40', '50', '60', '70']);
		expect(body.settings.primary_practice_area).toBe('10');
		expect(body.settings).toMatchObject({ firm_type: 'law', province: 'ON', firm_size: 'solo' });
		// No legacy accounting fields.
		expect(body.settings).not.toHaveProperty('reg_code');
		expect(body.settings).not.toHaveProperty('address');
		expect(apiMock.completeOnboarding).toHaveBeenCalledWith('tenant-1');
		expect(apiMock.createSampleMatter).not.toHaveBeenCalled();
		// Profile save must finish before completion is requested.
		expect(apiMock.updateTenant.mock.invocationCallOrder[0]).toBeLessThan(
			apiMock.completeOnboarding.mock.invocationCallOrder[0]
		);
	});

	it('creates the sample matter when asked and still completes if it fails', async () => {
		apiMock.createSampleMatter.mockRejectedValue(new Error('boom'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_createSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.completeOnboarding).toHaveBeenCalled();
		expect(screen.queryByRole('alert')).not.toBeInTheDocument();
	});

	it('installs the starter matching the primary area, then builds the sample from it', async () => {
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_createSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.installStarterTemplate).toHaveBeenCalledWith('tenant-1', 'contract-review');
		expect(apiMock.createSampleMatter).toHaveBeenCalledWith('tenant-1', 't');
		const order = [apiMock.updateTenant, apiMock.installStarterTemplate, apiMock.createSampleMatter, apiMock.completeOnboarding, apiMock.getTenant]
			.map((fn) => fn.mock.invocationCallOrder[0]);
		expect(order).toEqual([...order].sort((a, b) => a - b));
	});

	it('installs nothing when Start blank is chosen', async () => {
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await screen.findByDisplayValue('Synthetic User');
		await next();
		await next();
		await fireEvent.click(await screen.findByLabelText(m.practiceOnboarding_startBlank()));
		await next();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.installStarterTemplate).not.toHaveBeenCalled();
	});

	it('starter install failure is non-blocking: completes and shows a notice', async () => {
		apiMock.installStarterTemplate.mockRejectedValue(new Error('409'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.completeOnboarding).toHaveBeenCalled();
		expect(screen.getByRole('status')).toHaveTextContent(m.practiceOnboarding_starterFailed());
	});

	it('skip completes without saving draft values', async () => {
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_skip() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.updateTenant).not.toHaveBeenCalled();
		expect(apiMock.updateCurrentUser).not.toHaveBeenCalled();
		expect(apiMock.completeOnboarding).toHaveBeenCalledWith('tenant-1');
	});

	it('keeps the draft and does not complete when the profile save fails', async () => {
		apiMock.updateTenant.mockRejectedValue(new Error('Settings are invalid'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		expect(await screen.findByRole('alert')).toBeInTheDocument();
		expect(apiMock.completeOnboarding).not.toHaveBeenCalled();
		expect(oncomplete).not.toHaveBeenCalled();
		// Still on the last step; going back shows the edited draft intact.
		expect(screen.getByRole('button', { name: m.practiceOnboarding_createSample() })).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: m.onboarding_back() }));
		expect(screen.getByLabelText(m.practiceOnboarding_areaName({ code: '00' }))).toHaveValue('Firm / Internal');
	});

	it('does not repeat a successful starter install when retrying after a failed completion', async () => {
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_createSample() }));
		await screen.findByRole('alert');
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_createSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.installStarterTemplate).toHaveBeenCalledTimes(1);
		expect(apiMock.createSampleMatter).toHaveBeenCalledTimes(1);
	});

	it('shows an error and does not complete when completion fails', async () => {
		apiMock.completeOnboarding.mockRejectedValue(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		expect(await screen.findByRole('alert')).toBeInTheDocument();
		expect(oncomplete).not.toHaveBeenCalled();
	});

	it('blocks Continue when a practice area name is blank', async () => {
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn() } });

		await screen.findByDisplayValue('Synthetic User');
		await next();
		await next();
		const name = screen.getByLabelText(m.practiceOnboarding_areaName({ code: '00' }));
		await fireEvent.input(name, { target: { value: '   ' } });
		await next();

		expect(await screen.findByRole('alert')).toHaveTextContent(m.practiceOnboarding_invalidAreas());
		expect(screen.getByText(`3. ${m.practiceOnboarding_practice()}`)).toHaveAttribute('aria-current', 'step');
	});

	it('blocks Continue when the name is blank on About you', async () => {
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn() } });

		const name = await screen.findByDisplayValue('Synthetic User');
		await fireEvent.input(name, { target: { value: ' ' } });
		await next();

		expect(await screen.findByRole('alert')).toHaveTextContent(m.practiceOnboarding_invalidAbout());
	});

	it('keeps About you unavailable until the profile loads, so a late response never overwrites typing', async () => {
		let resolveUser!: (u: unknown) => void;
		apiMock.getCurrentUser.mockReturnValue(new Promise((r) => (resolveUser = r)));
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn() } });

		expect(screen.getByRole('status')).toHaveTextContent(m.practiceOnboarding_profileLoading());
		expect(screen.queryByLabelText(m.practiceOnboarding_fullName())).not.toBeInTheDocument();
		expect(screen.getByRole('button', { name: m.onboarding_continue() })).toBeDisabled();

		resolveUser({ id: 'u1', email: 'user@example.test', name: 'Loaded Name', created_at: '' });
		expect(await screen.findByLabelText(m.practiceOnboarding_fullName())).toHaveValue('Loaded Name');
		expect(screen.getByRole('button', { name: m.onboarding_continue() })).toBeEnabled();
	});

	it('on profile load failure offers retry, or an explicit skip that never saves the profile', async () => {
		apiMock.getCurrentUser.mockRejectedValueOnce(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		expect(await screen.findByRole('alert')).toHaveTextContent(m.practiceOnboarding_profileFailed());
		expect(screen.getByRole('button', { name: m.onboarding_continue() })).toBeDisabled();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_profileRetry() }));
		await screen.findByDisplayValue('Synthetic User');

		cleanup();
		apiMock.getCurrentUser.mockRejectedValueOnce(new Error('down'));
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });
		await fireEvent.click(await screen.findByRole('button', { name: m.practiceOnboarding_profileSkip() }));
		expect(screen.getByText(`2. ${m.practiceOnboarding_firm()}`)).toHaveAttribute('aria-current', 'step');
		await next();
		await next();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.updateCurrentUser).not.toHaveBeenCalled();
		expect(apiMock.updateTenant).toHaveBeenCalled();
	});

	it('a slow starter list does not override an explicit Start blank choice', async () => {
		let resolveStarters!: (v: unknown) => void;
		apiMock.listStarterTemplates.mockReturnValue(new Promise((r) => (resolveStarters = r)));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await screen.findByDisplayValue('Synthetic User');
		await next();
		await next();
		await fireEvent.click(screen.getByLabelText(m.practiceOnboarding_startBlank()));
		resolveStarters([
			{ key: 'contract-review', name: 'Contract review', description: 'd', version: 1, reviewed: false, practice_areas: ['10'], stages: [], tasks: [] }
		]);
		await screen.findByText('Contract review');
		expect(screen.getByLabelText(m.practiceOnboarding_startBlank())).toBeChecked();
		await next();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.installStarterTemplate).not.toHaveBeenCalled();
	});

	it('omits empty clients and description, which the server would treat as unchanged, and says so', async () => {
		const oncomplete = vi.fn();
		const saved = tenant({
			settings: { country_code: 'CA', timezone: 'America/Toronto', date_format: 'YYYY-MM-DD', clients_served: ['businesses'], practice_description: 'Saved text' }
		});
		render(OnboardingWizard, { props: { tenant: saved, oncomplete } });

		await screen.findByDisplayValue('Synthetic User');
		await next();
		await next();
		expect(screen.getAllByText(m.practiceOnboarding_emptyKeepsSaved())).toHaveLength(2);
		await fireEvent.click(screen.getByLabelText(m.practiceOnboarding_client_businesses()));
		await fireEvent.input(screen.getByLabelText(m.practiceOnboarding_description()), { target: { value: '  ' } });
		await next();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		const settings = apiMock.updateTenant.mock.calls[0][1].settings;
		expect(settings).not.toHaveProperty('clients_served');
		expect(settings).not.toHaveProperty('practice_description');
	});

	it('hands a starter failure notice to the caller so it survives the wizard closing', async () => {
		apiMock.installStarterTemplate.mockRejectedValue(new Error('409'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		await waitFor(() =>
			expect(oncomplete).toHaveBeenCalledWith(expect.objectContaining({ onboarding_completed: true }), m.practiceOnboarding_starterFailed())
		);
	});

	it('cannot leave the practice step while starters are still loading', async () => {
		let resolveStarters!: (v: unknown) => void;
		apiMock.listStarterTemplates.mockReturnValue(new Promise((r) => (resolveStarters = r)));
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn() } });

		await screen.findByDisplayValue('Synthetic User');
		await next();
		await next();
		expect(screen.getByRole('button', { name: m.onboarding_continue() })).toBeDisabled();
		await next();
		expect(screen.getByText(`3. ${m.practiceOnboarding_practice()}`)).toHaveAttribute('aria-current', 'step');

		resolveStarters([
			{ key: 'contract-review', name: 'Contract review', description: 'd', version: 1, reviewed: false, practice_areas: ['10'], stages: [], tasks: [] }
		]);
		// The pre-selected starter is visible before the user can move on.
		expect(await screen.findByLabelText(/Contract review/)).toBeChecked();
		expect(screen.getByRole('button', { name: m.onboarding_continue() })).toBeEnabled();
	});

	it('retries a failed starter install and keeps its notice until it succeeds', async () => {
		apiMock.installStarterTemplate.mockRejectedValueOnce(new Error('down'));
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));
		await screen.findByRole('alert');
		expect(screen.getByText(m.practiceOnboarding_starterFailed())).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));
		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.anything(), undefined));
		expect(apiMock.installStarterTemplate).toHaveBeenCalledTimes(2);
	});

	it('passes an unresolved starter failure on when a retry completes', async () => {
		apiMock.installStarterTemplate.mockRejectedValue(new Error('down'));
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));
		await screen.findByRole('alert');
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.anything(), m.practiceOnboarding_starterFailed()));
	});

	it('never installs a second starter after one succeeded, and locks the choice', async () => {
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));
		await screen.findByRole('alert');
		await fireEvent.click(screen.getByRole('button', { name: m.onboarding_back() }));
		expect(screen.getByLabelText(m.practiceOnboarding_startBlank())).toBeDisabled();
		await next();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.anything(), undefined));
		expect(apiMock.installStarterTemplate).toHaveBeenCalledTimes(1);
	});

	it('applies a recovered starter to a sample that was created without it', async () => {
		apiMock.installStarterTemplate.mockRejectedValueOnce(new Error('down'));
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_createSample() }));
		await screen.findByRole('alert');
		// First attempt: starter failed, so the sample was made blank.
		expect(apiMock.createSampleMatter).toHaveBeenCalledWith('tenant-1', undefined);
		expect(apiMock.applyTaskTemplate).not.toHaveBeenCalled();

		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_createSample() }));
		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.anything(), undefined));
		expect(apiMock.createSampleMatter).toHaveBeenCalledTimes(1);
		expect(apiMock.applyTaskTemplate).toHaveBeenCalledExactlyOnceWith('tenant-1', 'sample-1', 't');
		expect(apiMock.applyTaskTemplate.mock.invocationCallOrder[0]).toBeLessThan(
			apiMock.completeOnboarding.mock.invocationCallOrder[1]
		);
	});

	it('keeps completing and passes a notice when the recovered starter cannot be applied to the sample', async () => {
		apiMock.installStarterTemplate.mockRejectedValueOnce(new Error('down'));
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down'));
		apiMock.applyTaskTemplate.mockRejectedValue(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_createSample() }));
		await screen.findByRole('alert');
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_createSample() }));

		await waitFor(() =>
			expect(oncomplete).toHaveBeenCalledWith(expect.anything(), m.practiceOnboarding_sampleTasksFailed())
		);
		expect(apiMock.createSampleMatter).toHaveBeenCalledTimes(1);
	});

	it('never re-applies the starter to the sample after an apply whose response was lost', async () => {
		apiMock.installStarterTemplate.mockRejectedValueOnce(new Error('down'));
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down')).mockRejectedValueOnce(new Error('down'));
		// The server may have committed the tasks; the client only sees a failure.
		apiMock.applyTaskTemplate.mockRejectedValue(new Error('network'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete } });

		await goToLastStep();
		const createSample = () => fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_createSample() }));
		await createSample(); // starter fails, blank sample created, completion fails
		await screen.findByRole('alert');
		await createSample(); // starter installs, apply sent but throws, completion fails again
		await waitFor(() => expect(apiMock.completeOnboarding).toHaveBeenCalledTimes(2));
		expect(apiMock.applyTaskTemplate).toHaveBeenCalledTimes(1);
		expect(screen.getByText(m.practiceOnboarding_sampleTasksFailed())).toBeInTheDocument();

		await createSample(); // completion succeeds
		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.anything(), m.practiceOnboarding_sampleTasksFailed()));
		expect(apiMock.applyTaskTemplate).toHaveBeenCalledTimes(1);
		expect(apiMock.createSampleMatter).toHaveBeenCalledTimes(1);
	});
});
