import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import LoginPage from '../../routes/login/+page.svelte';

// Mirrors origin/main's api.registrationStatus contract; api.ts gains the method at integration.
const { registrationStatus, publicEnv } = vi.hoisted(() => ({
	registrationStatus: vi.fn(),
	publicEnv: { PUBLIC_API_URL: 'http://localhost:8080', PUBLIC_DEMO_MODE: undefined as string | undefined }
}));

vi.mock('#lib/api.ts', () => ({
	api: {
		registrationStatus,
		login: vi.fn(),
		register: vi.fn(),
		beginPasskeyLogin: vi.fn(),
		finishPasskeyLogin: vi.fn()
	}
}));

vi.mock('$app/env/public', () => publicEnv);

function renderLogin() {
	return render(LoginPage);
}

describe('login registration status', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		registrationStatus.mockReset();
		publicEnv.PUBLIC_DEMO_MODE = undefined;
	});

	afterEach(() => {
		cleanup();
	});

	it('shows the owner-creation copy and hides the sign-in toggle on a first install', async () => {
		registrationStatus.mockResolvedValue({ open: true, first_user: true });
		renderLogin();

		await waitFor(() =>
			expect(screen.getByRole('button', { name: 'Create Owner Account' })).toBeInTheDocument()
		);
		expect(
			screen.getByText(
				'This is a new installation. The first account becomes the owner. Everyone else joins by invitation.'
			)
		).toBeInTheDocument();
		expect(screen.queryByText('Already have an account?')).not.toBeInTheDocument();
	});

	it('hides the create-account toggle when registration is closed', async () => {
		registrationStatus.mockResolvedValue({ open: false, first_user: false });
		renderLogin();

		await waitFor(() => expect(registrationStatus).toHaveBeenCalled());
		expect(screen.queryByText("Don't have an account?")).not.toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Sign In' })).toBeInTheDocument();
	});

	it('keeps the create-account toggle when registration is open', async () => {
		registrationStatus.mockResolvedValue({ open: true, first_user: false });
		renderLogin();

		await waitFor(() => expect(registrationStatus).toHaveBeenCalled());
		expect(screen.getByText("Don't have an account?")).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Create Owner Account' })).not.toBeInTheDocument();
	});

	it('keeps sign-up available when the status request fails', async () => {
		registrationStatus.mockRejectedValue(new Error('404 not found'));
		renderLogin();

		await waitFor(() => expect(registrationStatus).toHaveBeenCalled());
		expect(screen.getByText("Don't have an account?")).toBeInTheDocument();
	});
});

describe('login demo notice gate', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		registrationStatus.mockReset();
		registrationStatus.mockResolvedValue({ open: true, first_user: false });
		publicEnv.PUBLIC_DEMO_MODE = undefined;
	});

	afterEach(() => {
		cleanup();
	});

	it('shows demo credentials only when PUBLIC_DEMO_MODE is true, and leaves inputs blank', async () => {
		publicEnv.PUBLIC_DEMO_MODE = 'true';
		const { container } = renderLogin();

		expect(container.querySelector('.demo-notice')).not.toBeNull();
		expect(screen.getByText(/demo1@example\.com/)).toBeInTheDocument();
		expect((screen.getByLabelText('Email') as HTMLInputElement).value).toBe('');
		expect((screen.getByLabelText('Password') as HTMLInputElement).value).toBe('');
	});

	it('hides demo credentials when PUBLIC_DEMO_MODE is not true', async () => {
		publicEnv.PUBLIC_DEMO_MODE = 'false';
		const { container } = renderLogin();

		expect(container.querySelector('.demo-notice')).toBeNull();
		expect(screen.queryByText(/demo1@example\.com/)).not.toBeInTheDocument();
	});
});
