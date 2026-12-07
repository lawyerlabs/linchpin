import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import { HttpError } from '#lib/errors.ts';

const mockApi = vi.hoisted(() => ({
	listPasskeys: vi.fn(),
	beginPasskeyRegistration: vi.fn(),
	finishPasskeyRegistration: vi.fn(),
	deletePasskey: vi.fn()
}));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));

import PersonalPasskeys from '#lib/components/settings/PersonalPasskeys.svelte';

const PASSWORD = 'synthetic-password';
const passkey = (id: string, label: string, extra: Record<string, unknown> = {}) => ({
	id,
	label,
	created_at: '2026-12-01T10:00:00Z',
	...extra
});
const begin = {
	ceremony: 'c1.secret',
	options: {
		publicKey: {
			challenge: 'AQID',
			rp: { id: 'localhost', name: 'Linchpin' },
			user: { id: 'dXNlcg', name: 'a@example.com', displayName: 'A' },
			pubKeyCredParams: [{ type: 'public-key', alg: -7 }],
			excludeCredentials: [{ type: 'public-key', id: 'BAUG' }]
		}
	}
};

function fakeCredential() {
	const buf = (n: number) => new Uint8Array([n]).buffer;
	return {
		id: 'AQ',
		rawId: buf(1),
		type: 'public-key',
		authenticatorAttachment: 'platform',
		getClientExtensionResults: () => ({}),
		response: { clientDataJSON: buf(2), attestationObject: buf(3), getTransports: () => ['internal'] }
	};
}

const create = vi.fn();

async function openAdd() {
	await fireEvent.click(await screen.findByRole('button', { name: 'Add a passkey' }));
}

async function confirm(password = PASSWORD) {
	await fireEvent.input(screen.getByLabelText('Confirm your current password'), { target: { value: password } });
}

describe('Personal passkeys', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		vi.clearAllMocks();
		mockApi.listPasskeys.mockResolvedValue([]);
		Object.defineProperty(window, 'isSecureContext', { value: true, configurable: true });
		Object.defineProperty(window, 'PublicKeyCredential', { value: function PublicKeyCredential() {}, configurable: true });
		Object.defineProperty(navigator, 'credentials', { value: { create }, configurable: true });
	});
	afterEach(() => cleanup());

	it('lists passkeys with created and last-used dates and no key material', async () => {
		mockApi.listPasskeys.mockResolvedValue([passkey('p1', 'Work laptop', { last_used_at: '2026-12-02T10:00:00Z' }), passkey('p2', 'Phone')]);
		render(PersonalPasskeys);
		expect(await screen.findByText('Work laptop')).toBeVisible();
		expect(screen.getByText('Phone')).toBeVisible();
		expect(screen.getByText('Not used')).toBeVisible();
		expect(screen.getByRole('button', { name: 'Remove Work laptop' })).toBeEnabled();
	});

	it('enrolls a labeled passkey after the password and moves focus to the form', async () => {
		mockApi.beginPasskeyRegistration.mockResolvedValue(begin);
		mockApi.finishPasskeyRegistration.mockResolvedValue(passkey('p9', 'Security key'));
		create.mockResolvedValue(fakeCredential());
		render(PersonalPasskeys);
		await openAdd();
		await waitFor(() => expect(screen.getByRole('heading', { name: 'Add a passkey' })).toHaveFocus());

		await fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
		expect(await screen.findByText('Enter your current password.')).toBeVisible();
		expect(mockApi.beginPasskeyRegistration).not.toHaveBeenCalled();

		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: '  Security key ' } });
		await confirm();
		await fireEvent.click(screen.getByRole('button', { name: 'Continue' }));

		expect(await screen.findByText('Passkey “Security key” added.')).toBeVisible();
		expect(mockApi.beginPasskeyRegistration).toHaveBeenCalledWith(PASSWORD);
		const publicKey = create.mock.calls[0][0].publicKey;
		expect(new Uint8Array(publicKey.challenge)).toEqual(new Uint8Array([1, 2, 3]));
		expect(new Uint8Array(publicKey.excludeCredentials[0].id)).toEqual(new Uint8Array([4, 5, 6]));
		expect(mockApi.finishPasskeyRegistration).toHaveBeenCalledWith(
			'c1.secret',
			expect.objectContaining({ id: 'AQ', rawId: 'AQ', response: { clientDataJSON: 'Ag', attestationObject: 'Aw', transports: ['internal'] } }),
			'Security key'
		);
		expect(screen.getByText('Security key')).toBeVisible();
		expect(screen.queryByLabelText('Confirm your current password')).toBeNull();
		await waitFor(() => expect(screen.getByRole('button', { name: 'Add a passkey' })).toHaveFocus());
	});

	it('treats a cancelled prompt as nothing changed', async () => {
		mockApi.beginPasskeyRegistration.mockResolvedValue(begin);
		create.mockRejectedValue(new DOMException('user cancelled', 'NotAllowedError'));
		render(PersonalPasskeys);
		await openAdd();
		await confirm();
		await fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
		expect(await screen.findByText('The passkey prompt was cancelled. Nothing changed.')).toBeVisible();
		expect(mockApi.finishPasskeyRegistration).not.toHaveBeenCalled();
		expect(screen.getByText('You have no passkeys yet.')).toBeVisible();
	});

	it('reports a wrong password and clears the field', async () => {
		mockApi.beginPasskeyRegistration.mockRejectedValue(new HttpError('Current password is incorrect', 403));
		render(PersonalPasskeys);
		await openAdd();
		await confirm('wrong');
		await fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
		expect(await screen.findByText('That password is not correct.')).toBeVisible();
		expect(screen.getByLabelText('Confirm your current password')).toHaveValue('');
		expect(create).not.toHaveBeenCalled();
	});

	it('removes a passkey after the password', async () => {
		mockApi.listPasskeys.mockResolvedValue([passkey('p1', 'Lost phone'), passkey('p2', 'Laptop')]);
		mockApi.deletePasskey.mockResolvedValue(undefined);
		render(PersonalPasskeys);
		await fireEvent.click(await screen.findByRole('button', { name: 'Remove Lost phone' }));
		expect(screen.getByRole('heading', { name: 'Remove Lost phone' })).toBeVisible();
		await confirm();
		await fireEvent.click(screen.getByRole('button', { name: 'Remove' }));
		expect(await screen.findByText('Passkey “Lost phone” removed.')).toBeVisible();
		expect(mockApi.deletePasskey).toHaveBeenCalledWith('p1', PASSWORD);
		expect(screen.queryByText('Lost phone', { selector: 'td' })).toBeNull();
		expect(screen.getByText('Laptop')).toBeVisible();
	});

	it('announces a loading status with a skeleton while passkeys load', async () => {
		mockApi.listPasskeys.mockReturnValue(new Promise(() => {}));
		render(PersonalPasskeys);
		expect(await screen.findByRole('status')).toHaveAttribute('aria-busy', 'true');
		expect(screen.getByText('Loading...', { selector: '.sr-only' })).toBeInTheDocument();
		expect(screen.queryByText('You have no passkeys yet.')).toBeNull();
	});

	it('explains when the server has passkeys turned off', async () => {
		mockApi.listPasskeys.mockRejectedValue(new HttpError('Passkeys are not configured', 503));
		render(PersonalPasskeys);
		expect(await screen.findByText(/Passkeys are not set up on this Linchpin server/)).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Add a passkey' })).toBeNull();
	});

	it('explains an unsupported browser and offers no enrollment', async () => {
		Object.defineProperty(window, 'PublicKeyCredential', { value: undefined, configurable: true });
		render(PersonalPasskeys);
		expect(await screen.findByText(/This browser cannot use passkeys/)).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Add a passkey' })).toBeNull();
	});
});
