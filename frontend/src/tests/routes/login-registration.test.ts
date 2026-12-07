import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import { api } from '#lib/api.ts';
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

describe('login sign-in help', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		registrationStatus.mockReset();
		registrationStatus.mockResolvedValue({ open: true, first_user: false });
		publicEnv.PUBLIC_DEMO_MODE = undefined;
	});

	afterEach(() => {
		cleanup();
	});

	it('shows the admin-contact help on normal sign-in and no redundant subtitle', async () => {
		renderLogin();

		await waitFor(() => expect(registrationStatus).toHaveBeenCalled());
		expect(
			screen.getByText(
				'Having trouble signing in? Contact the person who manages your Linchpin installation.'
			)
		).toBeInTheDocument();
		expect(screen.queryByText('Sign in to your account')).not.toBeInTheDocument();
	});

	it('hides the sign-in help on the register form', async () => {
		renderLogin();

		await waitFor(() => expect(registrationStatus).toHaveBeenCalled());
		await fireEvent.click(screen.getByRole('button', { name: 'Create Account' }));
		expect(screen.queryByText(/Having trouble signing in/)).not.toBeInTheDocument();
	});

	it('hides the sign-in help on first-owner creation', async () => {
		registrationStatus.mockResolvedValue({ open: true, first_user: true });
		renderLogin();

		await waitFor(() =>
			expect(screen.getByRole('button', { name: 'Create Owner Account' })).toBeInTheDocument()
		);
		expect(screen.queryByText(/Having trouble signing in/)).not.toBeInTheDocument();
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

describe('first-owner firm name', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		registrationStatus.mockReset();
		registrationStatus.mockResolvedValue({ open: true, first_user: true });
		vi.mocked(api.register).mockReset().mockResolvedValue({ id: 'u1', email: 'ada@example.com', name: 'Ada Lovelace' });
		vi.mocked(api.login).mockReset().mockResolvedValue(undefined as never);
		publicEnv.PUBLIC_DEMO_MODE = undefined;
	});

	afterEach(() => {
		cleanup();
	});

	async function fillOwnerForm(firm: string) {
		renderLogin();
		await waitFor(() =>
			expect(screen.getByRole('button', { name: 'Create Owner Account' })).toBeInTheDocument()
		);
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Ada Lovelace' } });
		await fireEvent.input(screen.getByLabelText('Firm name'), { target: { value: firm } });
		await fireEvent.input(screen.getByLabelText('Email'), { target: { value: 'ada@example.com' } });
		await fireEvent.input(screen.getByLabelText('Password'), { target: { value: 'password123' } });
	}

	it('requires the firm name next to the owner fields', async () => {
		renderLogin();

		await waitFor(() =>
			expect(screen.getByRole('button', { name: 'Create Owner Account' })).toBeInTheDocument()
		);
		expect(screen.getByLabelText('Firm name')).toBeRequired();
	});

	it('rejects a blank firm name without registering', async () => {
		await fillOwnerForm('   ');
		await fireEvent.click(screen.getByRole('button', { name: 'Create Owner Account' }));

		await waitFor(() =>
			expect(screen.getByText('Enter your firm name to create the owner account.')).toBeInTheDocument()
		);
		expect(api.register).not.toHaveBeenCalled();
		expect(api.login).not.toHaveBeenCalled();
		expect((screen.getByLabelText('Email') as HTMLInputElement).value).toBe('ada@example.com');
	});

	it('registers with the trimmed firm name, then signs in', async () => {
		await fillOwnerForm('  Lumen Law  ');
		await fireEvent.click(screen.getByRole('button', { name: 'Create Owner Account' }));

		await waitFor(() => expect(api.login).toHaveBeenCalledWith('ada@example.com', 'password123', false));
		expect(api.register).toHaveBeenCalledWith('ada@example.com', 'password123', 'Ada Lovelace', 'Lumen Law');
		expect(vi.mocked(api.register).mock.invocationCallOrder[0]).toBeLessThan(
			vi.mocked(api.login).mock.invocationCallOrder[0]
		);
	});

	it('keeps the form and typed values when registration fails', async () => {
		vi.mocked(api.register).mockRejectedValue(new Error('An account with this email already exists.'));
		await fillOwnerForm('Lumen Law');
		await fireEvent.click(screen.getByRole('button', { name: 'Create Owner Account' }));

		await waitFor(() =>
			expect(screen.getByText('An account with this email already exists.')).toBeInTheDocument()
		);
		expect(api.login).not.toHaveBeenCalled();
		expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('Ada Lovelace');
		expect((screen.getByLabelText('Firm name') as HTMLInputElement).value).toBe('Lumen Law');
		expect((screen.getByLabelText('Email') as HTMLInputElement).value).toBe('ada@example.com');
		expect((screen.getByLabelText('Password') as HTMLInputElement).value).toBe('password123');
	});
});

describe('normal registration omits the firm name', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		registrationStatus.mockReset();
		registrationStatus.mockResolvedValue({ open: true, first_user: false });
		vi.mocked(api.register).mockReset().mockResolvedValue({ id: 'u2', email: 'bo@example.com', name: 'Bo' });
		vi.mocked(api.login).mockReset().mockResolvedValue(undefined as never);
		publicEnv.PUBLIC_DEMO_MODE = undefined;
	});

	afterEach(() => {
		cleanup();
	});

	it('shows no firm field and calls register with three arguments', async () => {
		renderLogin();

		await waitFor(() => expect(registrationStatus).toHaveBeenCalled());
		await fireEvent.click(screen.getByRole('button', { name: 'Create Account' }));
		expect(screen.queryByLabelText('Firm name')).not.toBeInTheDocument();

		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Bo' } });
		await fireEvent.input(screen.getByLabelText('Email'), { target: { value: 'bo@example.com' } });
		await fireEvent.input(screen.getByLabelText('Password'), { target: { value: 'password123' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create Account' }));

		await waitFor(() => expect(api.login).toHaveBeenCalledWith('bo@example.com', 'password123', false));
		expect(vi.mocked(api.register).mock.calls[0]).toEqual(['bo@example.com', 'password123', 'Bo']);
	});
});
