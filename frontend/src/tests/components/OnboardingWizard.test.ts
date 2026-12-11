import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { tick } from 'svelte';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import * as m from '#lib/paraglide/messages.js';
import type { Tenant } from '#lib/api.ts';
import { HttpError } from '#lib/errors.ts';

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
		applyTaskTemplate: vi.fn(),
		listModules: vi.fn(),
		startAssistantUnlock: vi.fn(),
		confirmAssistantUnlock: vi.fn()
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
	// Continue on You and your firm saves first; let the mocked save settle.
	await new Promise((resolve) => setTimeout(resolve, 0));
	await tick();
}

// Advances from You and your firm to the final sample step (you_firm → practice → sample).
async function goToLastStep() {
	await screen.findByDisplayValue('Synthetic User');
	for (let i = 0; i < 2; i++) await next();
}

describe('OnboardingWizard', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		vi.clearAllMocks();
		apiMock.updateTenant.mockResolvedValue(tenant());
		apiMock.listModules.mockReset().mockResolvedValue([]);
		apiMock.startAssistantUnlock.mockReset().mockResolvedValue({ status: 'sent' });
		apiMock.confirmAssistantUnlock.mockReset().mockResolvedValue(undefined);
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
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater: vi.fn() } });

		expect(screen.getByRole('heading', { name: m.practiceOnboarding_title() })).toBeInTheDocument();
		const steps = screen.getAllByRole('listitem').map((li) => li.textContent?.trim());
		expect(steps).toEqual([
			`1. ${m.onb_youAndFirm()}`,
			`2. ${m.practiceOnboarding_practice()}`,
			`3. ${m.practiceOnboarding_sample()}`
		]);
		expect(screen.getByText(`1. ${m.onb_youAndFirm()}`)).toHaveAttribute('aria-current', 'step');
		expect(screen.queryByText('Company')).not.toBeInTheDocument();
	});

	it('shows the licence number only for licensed users and saves the profile first', async () => {
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });
		await screen.findByDisplayValue('Synthetic User');

		expect(screen.queryByLabelText(m.practiceOnboarding_licenseNumber())).not.toBeInTheDocument();
		await fireEvent.change(screen.getByLabelText(m.practiceOnboarding_licenseType()), { target: { value: 'paralegal' } });
		await fireEvent.input(screen.getByLabelText(m.practiceOnboarding_licenseNumber()), { target: { value: 'p-123' } });
		for (let i = 0; i < 2; i++) await next();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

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
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.objectContaining({ onboarding_completed: true }), undefined, undefined));
		const [id, body] = apiMock.updateTenant.mock.calls.at(-1)!;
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
		expect(apiMock.updateTenant.mock.invocationCallOrder.at(-1)).toBeLessThan(
			apiMock.completeOnboarding.mock.invocationCallOrder[0]
		);
	});

	it('keeps a saved non-default practice area when finishing', async () => {
		const saved = [
			{ code: '10', name: 'Corporate & Commercial' },
			{ code: '99', name: 'Custom Area' }
		];
		const oncomplete = vi.fn();
		render(OnboardingWizard, {
			props: {
				tenant: tenant({ settings: { ...tenant().settings, practice_areas: saved, primary_practice_area: '10' } }),
				oncomplete,
				onlater: vi.fn()
			}
		});

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		const codes = apiMock.updateTenant.mock.calls.at(-1)![1].settings.practice_areas.map((a: { code: string }) => a.code);
		expect(codes).toEqual(['10', '99']);
	});

	it('resumed setup can pick a primary area outside the saved list', async () => {
		const saved = [
			{ code: '10', name: 'Corporate & Commercial' },
			{ code: '50', name: 'Wills, Estates & Elder Law' }
		];
		const oncomplete = vi.fn();
		render(OnboardingWizard, {
			props: { tenant: tenant({ settings: { ...tenant().settings, practice_areas: saved, primary_practice_area: '10' } }), oncomplete, onlater: vi.fn() }
		});
		await screen.findByDisplayValue('Synthetic User');
		await next();
		await fireEvent.change(screen.getByLabelText(m.onb_primaryArea()), { target: { value: '40' } });
		await next();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		const settings = apiMock.updateTenant.mock.calls.at(-1)![1].settings;
		expect(settings.primary_practice_area).toBe('40');
		expect(settings.practice_areas.map((a: { code: string }) => a.code)).toEqual(['50', '40']);
	});

	it('finish later saves typed values and leaves setup open, without completing', async () => {
		const oncomplete = vi.fn();
		const onlater = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater } });
		await screen.findByDisplayValue('Synthetic User');
		await fireEvent.change(screen.getByLabelText(m.practiceOnboarding_firmType()), { target: { value: 'consulting' } });

		await fireEvent.click(screen.getByRole('button', { name: m.onb_skipLater() }));

		await waitFor(() => expect(onlater).toHaveBeenCalled());
		expect(apiMock.updateCurrentUser).toHaveBeenCalledWith(expect.objectContaining({ name: 'Synthetic User' }));
		expect(apiMock.updateTenant).toHaveBeenCalledWith('tenant-1', {
			name: 'Synthetic Firm',
			settings: { firm_type: 'consulting', province: 'ON', firm_size: 'solo' }
		});
		expect(apiMock.completeOnboarding).not.toHaveBeenCalled();
		expect(oncomplete).not.toHaveBeenCalled();
	});

	it('finish later from the practice step also keeps the chosen practice areas', async () => {
		const onlater = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater } });
		await screen.findByDisplayValue('Synthetic User');
		await next();
		await fireEvent.change(screen.getByLabelText(m.onb_primaryArea()), { target: { value: '50' } });

		await fireEvent.click(screen.getByRole('button', { name: m.onb_skipLater() }));

		await waitFor(() => expect(onlater).toHaveBeenCalled());
		const settings = apiMock.updateTenant.mock.calls.at(-1)![1].settings;
		expect(settings.primary_practice_area).toBe('50');
		expect(settings.practice_areas.map((a: { code: string }) => a.code)).toContain('50');
		expect(apiMock.installStarterTemplate).not.toHaveBeenCalled();
		expect(apiMock.createSampleMatter).not.toHaveBeenCalled();
		expect(apiMock.completeOnboarding).not.toHaveBeenCalled();
	});

	it('finish later with blank required fields leaves without saving them', async () => {
		const onlater = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater } });
		const name = await screen.findByDisplayValue('Synthetic User');
		await fireEvent.input(name, { target: { value: ' ' } });

		await fireEvent.click(screen.getByRole('button', { name: m.onb_skipLater() }));

		await waitFor(() => expect(onlater).toHaveBeenCalled());
		expect(apiMock.updateCurrentUser).not.toHaveBeenCalled();
		expect(apiMock.updateTenant).not.toHaveBeenCalled();
	});

	it('shows an error and stays open when finish later cannot save', async () => {
		apiMock.updateTenant.mockRejectedValueOnce(new Error('down'));
		const onlater = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater } });
		await screen.findByDisplayValue('Synthetic User');

		await fireEvent.click(screen.getByRole('button', { name: m.onb_skipLater() }));
		expect(await screen.findByRole('alert')).toHaveTextContent('down');
		expect(onlater).not.toHaveBeenCalled();

		await fireEvent.click(screen.getByRole('button', { name: m.onb_skipLater() }));
		await waitFor(() => expect(onlater).toHaveBeenCalled());
	});

	it('moves focus to the step heading on Continue and Back', async () => {
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater: vi.fn() } });
		await screen.findByDisplayValue('Synthetic User');

		await next();
		await waitFor(() => expect(screen.getByRole('heading', { name: m.practiceOnboarding_practice() })).toHaveFocus());
		await fireEvent.click(screen.getByRole('button', { name: m.onboarding_back() }));
		await waitFor(() => expect(screen.getByRole('heading', { name: m.onb_youAndFirm() })).toHaveFocus());
	});

	it('keeps the typed name when navigating back from the practice step', async () => {
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater: vi.fn() } });
		const name = await screen.findByDisplayValue('Synthetic User');
		await fireEvent.input(name, { target: { value: 'Edited Name' } });

		await next();
		await fireEvent.click(screen.getByRole('button', { name: m.onboarding_back() }));

		expect(screen.getByLabelText(m.practiceOnboarding_fullName())).toHaveValue('Edited Name');
	});

	it('saves You and your firm on Continue, so a reload or interruption keeps them', async () => {
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });
		await screen.findByDisplayValue('Synthetic User');
		await fireEvent.input(screen.getByLabelText(m.practiceOnboarding_phone()), { target: { value: '416-555-0100' } });
		await fireEvent.change(screen.getByLabelText(m.practiceOnboarding_firmType()), { target: { value: 'paralegal' } });

		await next();

		await waitFor(() => expect(screen.getByRole('heading', { name: m.practiceOnboarding_practice() })).toBeInTheDocument());
		expect(apiMock.updateCurrentUser).toHaveBeenCalledWith(expect.objectContaining({ name: 'Synthetic User', phone: '416-555-0100' }));
		expect(apiMock.updateTenant).toHaveBeenCalledWith('tenant-1', {
			name: 'Synthetic Firm',
			settings: { firm_type: 'paralegal', province: 'ON', firm_size: 'solo' }
		});
		expect(apiMock.completeOnboarding).not.toHaveBeenCalled();
		expect(oncomplete).not.toHaveBeenCalled();
	});

	it('stays on You and your firm with an error when saving it on Continue fails', async () => {
		apiMock.updateTenant.mockRejectedValueOnce(new Error('Settings are invalid'));
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater: vi.fn() } });
		await screen.findByDisplayValue('Synthetic User');

		await next();

		expect(await screen.findByRole('alert')).toHaveTextContent('Settings are invalid');
		expect(screen.getByRole('heading', { name: m.onb_youAndFirm() })).toBeInTheDocument();
		await next();
		await waitFor(() => expect(screen.getByRole('heading', { name: m.practiceOnboarding_practice() })).toBeInTheDocument());
	});

	it('creates the sample matter when asked and still completes if it fails', async () => {
		apiMock.createSampleMatter.mockRejectedValue(new Error('boom'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_openSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.completeOnboarding).toHaveBeenCalled();
		expect(screen.queryByRole('alert')).not.toBeInTheDocument();
	});

	it('installs the starter matching the primary area, then builds the sample from it', async () => {
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_openSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.installStarterTemplate).toHaveBeenCalledWith('tenant-1', 'contract-review');
		expect(apiMock.createSampleMatter).toHaveBeenCalledWith('tenant-1', 't');
		const order = [apiMock.updateTenant, apiMock.installStarterTemplate, apiMock.createSampleMatter, apiMock.completeOnboarding, apiMock.getTenant]
			.map((fn) => fn.mock.invocationCallOrder[0]);
		expect(order).toEqual([...order].sort((a, b) => a - b));
	});

	it('installs nothing when Start blank is chosen', async () => {
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await screen.findByDisplayValue('Synthetic User');
		await next();
		await fireEvent.click(await screen.findByLabelText(m.practiceOnboarding_startBlank()));
		await next();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.installStarterTemplate).not.toHaveBeenCalled();
	});

	it('starter install failure is non-blocking: completes and shows a notice', async () => {
		apiMock.installStarterTemplate.mockRejectedValue(new Error('409'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.completeOnboarding).toHaveBeenCalled();
		expect(screen.getByRole('status')).toHaveTextContent(m.practiceOnboarding_starterFailed());
	});

	it('keeps the draft and does not complete when the profile save fails', async () => {
		apiMock.updateTenant.mockResolvedValueOnce(tenant()).mockRejectedValue(new Error('Settings are invalid'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		expect(await screen.findByRole('alert')).toBeInTheDocument();
		expect(apiMock.completeOnboarding).not.toHaveBeenCalled();
		expect(oncomplete).not.toHaveBeenCalled();
		// Still on the last step; going back shows the practice step intact.
		expect(screen.getByRole('button', { name: m.onb_openSample() })).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: m.onboarding_back() }));
		expect(screen.getByLabelText(m.onb_primaryArea())).toBeInTheDocument();
	});

	it('does not repeat a successful starter install when retrying after a failed completion', async () => {
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_openSample() }));
		await screen.findByRole('alert');
		await fireEvent.click(screen.getByRole('button', { name: m.onb_openSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.installStarterTemplate).toHaveBeenCalledTimes(1);
		expect(apiMock.createSampleMatter).toHaveBeenCalledTimes(1);
	});

	it('shows an error and does not complete when completion fails', async () => {
		apiMock.completeOnboarding.mockRejectedValue(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		expect(await screen.findByRole('alert')).toBeInTheDocument();
		expect(oncomplete).not.toHaveBeenCalled();
	});

	it('blocks Continue while starters are still loading on the practice step', async () => {
		let resolveStarters!: (v: unknown) => void;
		apiMock.listStarterTemplates.mockReturnValue(new Promise((r) => (resolveStarters = r)));
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater: vi.fn() } });

		await screen.findByDisplayValue('Synthetic User');
		await next();

		// Button label changes to loading text while starters load
		expect(screen.getByRole('button', { name: m.onb_preparing() })).toBeDisabled();
		expect(screen.getByText(`2. ${m.practiceOnboarding_practice()}`)).toHaveAttribute('aria-current', 'step');

		resolveStarters([]);
		await waitFor(() => expect(screen.getByRole('button', { name: m.onboarding_continue() })).toBeEnabled());
	});

	it('blocks Continue when the name is blank on About you', async () => {
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater: vi.fn() } });

		const name = await screen.findByDisplayValue('Synthetic User');
		await fireEvent.input(name, { target: { value: ' ' } });
		await next();

		expect(await screen.findByRole('alert')).toHaveTextContent(m.practiceOnboarding_invalidAbout());
	});

	it('keeps About you unavailable until the profile loads, so a late response never overwrites typing', async () => {
		let resolveUser!: (u: unknown) => void;
		apiMock.getCurrentUser.mockReturnValue(new Promise((r) => (resolveUser = r)));
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater: vi.fn() } });

		expect(screen.getByRole('status')).toHaveTextContent(m.practiceOnboarding_profileLoading());
		expect(screen.queryByLabelText(m.practiceOnboarding_fullName())).not.toBeInTheDocument();
		expect(screen.getByRole('button', { name: m.onb_loadingProfile() })).toBeDisabled();

		resolveUser({ id: 'u1', email: 'user@example.test', name: 'Loaded Name', created_at: '' });
		expect(await screen.findByLabelText(m.practiceOnboarding_fullName())).toHaveValue('Loaded Name');
		expect(screen.getByRole('button', { name: m.onboarding_continue() })).toBeEnabled();
	});

	it('on profile load failure offers retry, or an explicit skip that never saves the profile', async () => {
		apiMock.getCurrentUser.mockRejectedValueOnce(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		expect(await screen.findByRole('alert')).toHaveTextContent(m.practiceOnboarding_profileFailed());
		expect(screen.getByRole('button', { name: m.onb_loadingProfile() })).toBeDisabled();
		await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_profileRetry() }));
		await screen.findByDisplayValue('Synthetic User');

		cleanup();
		apiMock.getCurrentUser.mockRejectedValueOnce(new Error('down'));
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });
		await fireEvent.click(await screen.findByRole('button', { name: m.practiceOnboarding_profileSkip() }));
		expect(screen.getByText(`1. ${m.onb_youAndFirm()}`)).toHaveAttribute('aria-current', 'step');
		await next(); // you_firm → practice
		await next(); // practice → sample
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.updateCurrentUser).not.toHaveBeenCalled();
		expect(apiMock.updateTenant).toHaveBeenCalled();
	});

	it('a slow starter list does not override an explicit Start blank choice', async () => {
		let resolveStarters!: (v: unknown) => void;
		apiMock.listStarterTemplates.mockReturnValue(new Promise((r) => (resolveStarters = r)));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await screen.findByDisplayValue('Synthetic User');
		await next();
		await fireEvent.click(screen.getByLabelText(m.practiceOnboarding_startBlank()));
		resolveStarters([
			{ key: 'contract-review', name: 'Contract review', description: 'd', version: 1, reviewed: false, practice_areas: ['10'], stages: [], tasks: [] }
		]);
		await screen.findByText('Contract review');
		expect(screen.getByLabelText(m.practiceOnboarding_startBlank())).toBeChecked();
		await next();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		expect(apiMock.installStarterTemplate).not.toHaveBeenCalled();
	});

	it('never sends clients_served or practice_description (moved to Settings)', async () => {
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalled());
		const settings = apiMock.updateTenant.mock.calls[0][1].settings;
		expect(settings).not.toHaveProperty('clients_served');
		expect(settings).not.toHaveProperty('practice_description');
	});

	it('hands a starter failure notice to the caller so it survives the wizard closing', async () => {
		apiMock.installStarterTemplate.mockRejectedValue(new Error('409'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		await waitFor(() =>
			expect(oncomplete).toHaveBeenCalledWith(expect.objectContaining({ onboarding_completed: true }), m.practiceOnboarding_starterFailed(), undefined)
		);
	});

	it('cannot leave the practice step while starters are still loading', async () => {
		let resolveStarters!: (v: unknown) => void;
		apiMock.listStarterTemplates.mockReturnValue(new Promise((r) => (resolveStarters = r)));
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater: vi.fn() } });

		await screen.findByDisplayValue('Synthetic User');
		await next(); // you_firm → practice (not blocked by starters on you_firm)
		const loadingBtn = screen.getByRole('button', { name: m.onb_preparing() });
		expect(loadingBtn).toBeDisabled();
		await fireEvent.click(loadingBtn); // click is a no-op while disabled
		expect(screen.getByText(`2. ${m.practiceOnboarding_practice()}`)).toHaveAttribute('aria-current', 'step');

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
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));
		await screen.findByRole('alert');
		expect(screen.getByText(m.practiceOnboarding_starterFailed())).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));
		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.anything(), undefined, undefined));
		expect(apiMock.installStarterTemplate).toHaveBeenCalledTimes(2);
	});

	it('passes an unresolved starter failure on when a retry completes', async () => {
		apiMock.installStarterTemplate.mockRejectedValue(new Error('down'));
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));
		await screen.findByRole('alert');
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.anything(), m.practiceOnboarding_starterFailed(), undefined));
	});

	it('never installs a second starter after one succeeded, and locks the choice', async () => {
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));
		await screen.findByRole('alert');
		await fireEvent.click(screen.getByRole('button', { name: m.onboarding_back() }));
		expect(screen.getByLabelText(m.practiceOnboarding_startBlank())).toBeDisabled();
		await next();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));

		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.anything(), undefined, undefined));
		expect(apiMock.installStarterTemplate).toHaveBeenCalledTimes(1);
	});

	it('applies a recovered starter to a sample that was created without it', async () => {
		apiMock.installStarterTemplate.mockRejectedValueOnce(new Error('down'));
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_openSample() }));
		await screen.findByRole('alert');
		// First attempt: starter failed, so the sample was made blank.
		expect(apiMock.createSampleMatter).toHaveBeenCalledWith('tenant-1', undefined);
		expect(apiMock.applyTaskTemplate).not.toHaveBeenCalled();

		await fireEvent.click(screen.getByRole('button', { name: m.onb_openSample() }));
		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.anything(), undefined, 'sample-1'));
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
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		await fireEvent.click(screen.getByRole('button', { name: m.onb_openSample() }));
		await screen.findByRole('alert');
		await fireEvent.click(screen.getByRole('button', { name: m.onb_openSample() }));

		await waitFor(() =>
			expect(oncomplete).toHaveBeenCalledWith(expect.anything(), m.practiceOnboarding_sampleTasksFailed(), 'sample-1')
		);
		expect(apiMock.createSampleMatter).toHaveBeenCalledTimes(1);
	});

	it('never re-applies the starter to the sample after an apply whose response was lost', async () => {
		apiMock.installStarterTemplate.mockRejectedValueOnce(new Error('down'));
		apiMock.completeOnboarding.mockRejectedValueOnce(new Error('down')).mockRejectedValueOnce(new Error('down'));
		// The server may have committed the tasks; the client only sees a failure.
		apiMock.applyTaskTemplate.mockRejectedValue(new Error('network'));
		const oncomplete = vi.fn();
		render(OnboardingWizard, { props: { tenant: tenant(), oncomplete, onlater: vi.fn() } });

		await goToLastStep();
		const createSample = () => fireEvent.click(screen.getByRole('button', { name: m.onb_openSample() }));
		await createSample(); // starter fails, blank sample created, completion fails
		await screen.findByRole('alert');
		await createSample(); // starter installs, apply sent but throws, completion fails again
		await waitFor(() => expect(apiMock.completeOnboarding).toHaveBeenCalledTimes(2));
		expect(apiMock.applyTaskTemplate).toHaveBeenCalledTimes(1);
		expect(screen.getByText(m.practiceOnboarding_sampleTasksFailed())).toBeInTheDocument();

		await createSample(); // completion succeeds
		await waitFor(() => expect(oncomplete).toHaveBeenCalledWith(expect.anything(), m.practiceOnboarding_sampleTasksFailed(), 'sample-1'));
		expect(apiMock.applyTaskTemplate).toHaveBeenCalledTimes(1);
		expect(apiMock.createSampleMatter).toHaveBeenCalledTimes(1);
	});

	describe('Unlock AI step', () => {
		const assistant = (unlock: boolean, enabled = false) => ({
			id: 'assistant',
			navigation: null,
			managed: false,
			unlock,
			access: { enabled, read: enabled, write: enabled }
		});
		const labels = () => screen.getAllByRole('listitem').map((li) => li.textContent?.trim());
		const withStep = [
			`1. ${m.onb_youAndFirm()}`,
			`2. ${m.practiceOnboarding_practice()}`,
			`3. ${m.practiceOnboarding_aiUnlock()}`,
			`4. ${m.practiceOnboarding_sample()}`
		];

		async function renderEligible(oncomplete = vi.fn(), props: Partial<Tenant> = {}) {
			apiMock.listModules.mockResolvedValue([assistant(true)]);
			render(OnboardingWizard, { props: { tenant: tenant(props), oncomplete, onlater: vi.fn() } });
			await waitFor(() => expect(labels()).toEqual(withStep));
			await screen.findByDisplayValue('Synthetic User');
		}

		async function toUnlockStep() {
			for (let i = 0; i < 2; i++) await next();
		}

		// jsdom validates a form on click-submit, so the forms are submitted directly, as AssistantUnlock's own tests do.
		async function sendCode() {
			const email = screen.getByLabelText(m.assist_unlockEmailLabel());
			await fireEvent.input(email, { target: { value: 'user@example.com' } });
			await fireEvent.submit(email.closest('form') as HTMLFormElement);
		}

		async function unlock() {
			await sendCode();
			const code = await screen.findByLabelText(m.assist_unlockCodeLabel());
			await fireEvent.input(code, { target: { value: '123456' } });
			await fireEvent.submit(code.closest('form') as HTMLFormElement);
		}

		it('appears between practice areas and the sample step with continuous numbering', async () => {
			await renderEligible();

			expect(screen.getByText(withStep[0])).toHaveAttribute('aria-current', 'step');
			await toUnlockStep();
			expect(screen.getByText(withStep[2])).toHaveAttribute('aria-current', 'step');
			expect(screen.getByText(m.practiceOnboarding_aiUnlockBody())).toBeInTheDocument();
			expect(screen.getByText(m.assist_unlockConsent())).toBeInTheDocument();
			expect(apiMock.listModules).toHaveBeenCalledWith('tenant-1');
		});

		it.each([
			['hosted or demo (no unlock flag)', () => apiMock.listModules.mockResolvedValue([assistant(false)]), {}],
			['module not installed', () => apiMock.listModules.mockResolvedValue([]), {}],
			['already unlocked', () => apiMock.listModules.mockResolvedValue([assistant(true, true)]), {}],
			['AI off', () => apiMock.listModules.mockResolvedValue([assistant(true)]), { ai_enabled: false }],
			['the check fails', () => apiMock.listModules.mockRejectedValue(new HttpError('boom', 500)), {}]
		])('is left out when %s, and onboarding still completes', async (_name, setup, overrides) => {
			setup();
			const oncomplete = vi.fn();
			render(OnboardingWizard, { props: { tenant: tenant(overrides), oncomplete, onlater: vi.fn() } });
			await screen.findByDisplayValue('Synthetic User');
			await waitFor(() => expect(apiMock.listModules).toHaveBeenCalled());
			// Let the module check fully settle so a late (wrong) insert would be caught below.
			await Promise.allSettled([apiMock.listModules.mock.results[0].value]);
			await tick();

			expect(labels()).toEqual([
				`1. ${m.onb_youAndFirm()}`,
				`2. ${m.practiceOnboarding_practice()}`,
				`3. ${m.practiceOnboarding_sample()}`
			]);
			await toUnlockStep();
			expect(screen.getByText(`3. ${m.practiceOnboarding_sample()}`)).toHaveAttribute('aria-current', 'step');
			await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));
			await waitFor(() => expect(oncomplete).toHaveBeenCalled());
			expect(apiMock.startAssistantUnlock).not.toHaveBeenCalled();
		});

		it('adds the step when the module check settles late, keeping aria-current on the same step', async () => {
			let resolve!: (v: unknown[]) => void;
			apiMock.listModules.mockReturnValue(new Promise((res) => (resolve = res)));
			render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater: vi.fn() } });
			await screen.findByDisplayValue('Synthetic User');
			await next();
			expect(labels()).toHaveLength(3);

			resolve([assistant(true)]);

			await waitFor(() => expect(labels()).toEqual(withStep));
			expect(screen.getByText(withStep[1])).toHaveAttribute('aria-current', 'step');
		});

		it('does not insert the step once the user has reached the sample step', async () => {
			let resolve!: (v: unknown[]) => void;
			apiMock.listModules.mockReturnValue(new Promise((res) => (resolve = res)));
			render(OnboardingWizard, { props: { tenant: tenant(), oncomplete: vi.fn(), onlater: vi.fn() } });
			await screen.findByDisplayValue('Synthetic User');
			await toUnlockStep();
			expect(screen.getByText(`3. ${m.practiceOnboarding_sample()}`)).toHaveAttribute('aria-current', 'step');

			resolve([assistant(true)]);
			await Promise.allSettled([apiMock.listModules.mock.results[0].value]);
			await tick();

			expect(labels()).toHaveLength(3);
			expect(screen.getByText(`3. ${m.practiceOnboarding_sample()}`)).toHaveAttribute('aria-current', 'step');
		});

		it('skips to the sample step without calling the unlock API', async () => {
			await renderEligible();
			await toUnlockStep();

			await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_aiUnlockSkip() }));

			expect(screen.getByText(withStep[3])).toHaveAttribute('aria-current', 'step');
			expect(screen.getByRole('button', { name: m.onb_openSample() })).toBeInTheDocument();
			expect(apiMock.startAssistantUnlock).not.toHaveBeenCalled();
			expect(apiMock.confirmAssistantUnlock).not.toHaveBeenCalled();
		});

		it('unlocks once, continues, and shows the unlocked state when returning', async () => {
			const oncomplete = vi.fn();
			await renderEligible(oncomplete);
			await toUnlockStep();

			await unlock();

			const done = await screen.findByText(m.practiceOnboarding_aiUnlockDone());
			expect(done).toHaveAttribute('role', 'status');
			await waitFor(() => expect(done).toHaveFocus());
			expect(apiMock.startAssistantUnlock).toHaveBeenCalledExactlyOnceWith('tenant-1', 'user@example.com');
			expect(apiMock.confirmAssistantUnlock).toHaveBeenCalledExactlyOnceWith('tenant-1', 'user@example.com', '123456');
			expect(screen.queryByRole('button', { name: m.practiceOnboarding_aiUnlockSkip() })).not.toBeInTheDocument();

			await next();
			expect(screen.getByText(withStep[3])).toHaveAttribute('aria-current', 'step');
			await fireEvent.click(screen.getByRole('button', { name: m.onboarding_back() }));

			expect(screen.getByText(m.practiceOnboarding_aiUnlockDone())).toBeInTheDocument();
			expect(screen.queryByLabelText(m.assist_unlockEmailLabel())).not.toBeInTheDocument();
			await next();
			await fireEvent.click(screen.getByRole('button', { name: m.onb_finishWithoutSample() }));
			await waitFor(() => expect(oncomplete).toHaveBeenCalled());
			expect(apiMock.startAssistantUnlock).toHaveBeenCalledTimes(1);
			expect(apiMock.confirmAssistantUnlock).toHaveBeenCalledTimes(1);
		});

		it('shows a rate-limit error as an alert and still lets the user skip', async () => {
			apiMock.startAssistantUnlock.mockRejectedValue(new HttpError('Too many attempts. Try again later.', 429));
			await renderEligible();
			await toUnlockStep();

			await sendCode();

			expect(await screen.findByRole('alert')).toHaveTextContent('Too many attempts. Try again later.');
			await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_aiUnlockSkip() }));
			expect(screen.getByText(withStep[3])).toHaveAttribute('aria-current', 'step');
		});

		it('shows a wrong-code error as an alert and still lets the user skip', async () => {
			apiMock.confirmAssistantUnlock.mockRejectedValue(new HttpError('That code is not valid.', 400));
			await renderEligible();
			await toUnlockStep();

			await unlock();

			expect(await screen.findByRole('alert')).toHaveTextContent('That code is not valid.');
			expect(screen.queryByText(m.practiceOnboarding_aiUnlockDone())).not.toBeInTheDocument();
			await fireEvent.click(screen.getByRole('button', { name: m.practiceOnboarding_aiUnlockSkip() }));
			expect(screen.getByText(withStep[3])).toHaveAttribute('aria-current', 'step');
		});
	});
});
