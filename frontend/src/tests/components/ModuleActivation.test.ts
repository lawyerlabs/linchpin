import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import ModuleActivation, { isActivationCode } from '#lib/components/settings/ModuleActivation.svelte';
import { HttpError } from '#lib/errors.ts';

const mockApi = vi.hoisted(() => ({ activateModule: vi.fn() }));

vi.mock('#lib/api.ts', () => ({ api: mockApi }));

const CODE = 'K7Q2M-9XWFD-3HTRP-B6YNC';

function finance(access: { enabled: boolean; read: boolean; write: boolean }, activate = true) {
	return { id: 'finance', activate, access };
}

const off = { enabled: false, read: false, write: false };

function renderCard(module = finance(off), onActivated = vi.fn()) {
	render(ModuleActivation, { tenantId: 't1', module, title: 'Finance', description: 'Accounting', onActivated });
	return onActivated;
}

async function submit(code: string) {
	const input = screen.getByLabelText('Activation code');
	await fireEvent.input(input, { target: { value: code } });
	await fireEvent.submit(input.closest('form') as HTMLFormElement);
}

describe('ModuleActivation', () => {
	beforeEach(() => vi.clearAllMocks());
	afterEach(() => cleanup());

	it('offers activation with a code when the module is not entitled', () => {
		renderCard();
		expect(screen.getByText('Not active')).toBeInTheDocument();
		expect(screen.getByText('Activate with a code')).toBeInTheDocument();
		const input = screen.getByLabelText('Activation code') as HTMLInputElement;
		expect(input.getAttribute('pattern')).toBeNull();
		expect(screen.getByRole('button', { name: 'Activate' })).toBeDisabled();
	});

	it('activates with the code as typed and reports success', async () => {
		mockApi.activateModule.mockResolvedValue(undefined);
		const refreshed = vi.fn();
		window.addEventListener('chat-agents-updated', refreshed);
		const onActivated = renderCard();
		await submit(` ${CODE.toLowerCase()} `);
		await waitFor(() => expect(onActivated).toHaveBeenCalled());
		expect(mockApi.activateModule).toHaveBeenCalledWith('t1', 'finance', CODE.toLowerCase());
		expect(refreshed).toHaveBeenCalled();
		window.removeEventListener('chat-agents-updated', refreshed);
		expect(await screen.findByText('Finance is now active for this workspace.')).toBeInTheDocument();
		expect((screen.getByLabelText('Activation code') as HTMLInputElement).value).toBe('');
	});

	it('refuses a malformed code without calling the server', async () => {
		renderCard();
		await submit('LOVE-1234');
		expect(await screen.findByText('This activation code is not valid.')).toBeInTheDocument();
		expect(mockApi.activateModule).not.toHaveBeenCalled();
	});

	it.each([
		[400, 'This activation code is not valid.'],
		[403, 'This activation code is not valid.'],
		[409, 'This workspace is activated on another installation.'],
		[429, 'Too many attempts. Try again later.'],
		[503, 'The licensing service is unavailable. Try again later.'],
		[500, 'The licensing service is unavailable. Try again later.']
	])('shows a plain message for HTTP %i', async (status, message) => {
		mockApi.activateModule.mockRejectedValue(new HttpError(`server text ${CODE}`, status));
		const onActivated = renderCard();
		await submit(CODE);
		expect(await screen.findByText(message)).toBeInTheDocument();
		expect(screen.queryByText(/server text/)).toBeNull();
		expect(onActivated).not.toHaveBeenCalled();
	});

	it('shows a network failure as unavailable', async () => {
		mockApi.activateModule.mockRejectedValue(new TypeError('Failed to fetch'));
		renderCard();
		await submit(CODE);
		expect(await screen.findByText('The licensing service is unavailable. Try again later.')).toBeInTheDocument();
	});

	it('shows an active module without the form', () => {
		renderCard(finance({ enabled: true, read: true, write: true }));
		expect(screen.getByText('Active')).toBeInTheDocument();
		expect(screen.getByText('Finance is active for this workspace.')).toBeInTheDocument();
		expect(screen.queryByLabelText('Activation code')).toBeNull();
	});

	it('shows a lapsed module as read-only and still offers renewal', () => {
		renderCard(finance({ enabled: true, read: true, write: false }));
		expect(screen.getByText('Read-only')).toBeInTheDocument();
		expect(screen.getByText(/The paid period ended/)).toBeInTheDocument();
		expect(screen.getByLabelText('Activation code')).toBeInTheDocument();
	});

	it('explains when this installation cannot activate', () => {
		renderCard(finance(off, false));
		expect(screen.getByText('Activation codes are not available on this installation.')).toBeInTheDocument();
		expect(screen.queryByLabelText('Activation code')).toBeNull();
	});
});

describe('isActivationCode', () => {
	it('accepts 20 Crockford characters ignoring case, spaces and dashes', () => {
		expect(isActivationCode(CODE)).toBe(true);
		expect(isActivationCode('k7q2m 9xwfd 3htrp b6ync')).toBe(true);
		expect(isActivationCode('K7Q2M9XWFD3HTRPB6YNC')).toBe(true);
	});

	it('rejects wrong lengths and excluded letters', () => {
		expect(isActivationCode('K7Q2M-9XWFD-3HTRP-B6YN')).toBe(false);
		expect(isActivationCode('K7Q2M-9XWFD-3HTRP-B6YNCC')).toBe(false);
		for (const letter of ['I', 'L', 'O', 'U']) {
			expect(isActivationCode(`${letter}7Q2M-9XWFD-3HTRP-B6YNC`)).toBe(false);
		}
	});
});
