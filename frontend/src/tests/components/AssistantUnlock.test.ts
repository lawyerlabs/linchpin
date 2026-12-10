import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import AssistantUnlock from '#lib/components/AssistantUnlock.svelte';
import { HttpError } from '#lib/errors.ts';
import { shouldShowAssistantUnlock } from '#lib/assistant-unlock.ts';

const mockApi = vi.hoisted(() => ({
	startAssistantUnlock: vi.fn(),
	confirmAssistantUnlock: vi.fn(),
}));

vi.mock('#lib/api.ts', () => ({ api: mockApi }));

describe('AssistantUnlock', () => {
	beforeEach(() => {
		vi.clearAllMocks();
	});
	afterEach(() => cleanup());

	it('shows the implied-consent wording under the email field', () => {
		render(AssistantUnlock, { tenantId: 't1' });
		expect(
			screen.getByText(
				"We'll email you a 6-digit code. By unlocking, you agree we may email you product updates and marketing. You can unsubscribe at any time.",
			),
		).toBeInTheDocument();
		expect(screen.getByLabelText('Email address')).toBeInTheDocument();
	});

	it('sends a code, then confirms it and reports unlocked', async () => {
		mockApi.startAssistantUnlock.mockResolvedValue({ status: 'code_sent' });
		mockApi.confirmAssistantUnlock.mockResolvedValue(undefined);
		const onUnlocked = vi.fn();
		render(AssistantUnlock, { tenantId: 't1', onUnlocked });

		await fireEvent.input(screen.getByLabelText('Email address'), { target: { value: ' person@example.invalid ' } });
		await fireEvent.submit(screen.getByLabelText('Email address').closest('form') as HTMLFormElement);
		expect(mockApi.startAssistantUnlock).toHaveBeenCalledWith('t1', 'person@example.invalid');

		const code = await screen.findByLabelText('6-digit code');
		await fireEvent.input(code, { target: { value: '123456' } });
		await fireEvent.submit(code.closest('form') as HTMLFormElement);
		await waitFor(() => expect(onUnlocked).toHaveBeenCalled());
		expect(mockApi.confirmAssistantUnlock).toHaveBeenCalledWith('t1', 'person@example.invalid', '123456');
		expect(await screen.findByText('AI is unlocked for this workspace.')).toBeInTheDocument();
	});

	it('lets the browser accept a six-digit code', async () => {
		// fireEvent.submit skips constraint validation, so check the field itself: a real browser blocks the form
		// with "Please match the requested format" when the pattern rejects the value.
		mockApi.startAssistantUnlock.mockResolvedValue({ status: 'code_sent' });
		render(AssistantUnlock, { tenantId: 't1' });
		await fireEvent.input(screen.getByLabelText('Email address'), { target: { value: 'owner@example.com' } });
		await fireEvent.submit(screen.getByLabelText('Email address').closest('form') as HTMLFormElement);
		const code = (await screen.findByLabelText('6-digit code')) as HTMLInputElement;
		await fireEvent.input(code, { target: { value: '123456' } });
		expect(code.validity.patternMismatch).toBe(false);
		expect(code.checkValidity()).toBe(true);
		await fireEvent.input(code, { target: { value: '12345a' } });
		expect(code.validity.patternMismatch).toBe(true);
	});

	it('announces the server reason for a refused code', async () => {
		mockApi.startAssistantUnlock.mockResolvedValue({ status: 'code_sent' });
		mockApi.confirmAssistantUnlock.mockRejectedValue(new HttpError('The code is wrong, expired or already used', 403));
		render(AssistantUnlock, { tenantId: 't1' });
		await fireEvent.input(screen.getByLabelText('Email address'), { target: { value: 'p@example.invalid' } });
		await fireEvent.submit(screen.getByLabelText('Email address').closest('form') as HTMLFormElement);
		const code = await screen.findByLabelText('6-digit code');
		await fireEvent.input(code, { target: { value: '000000' } });
		await fireEvent.submit(code.closest('form') as HTMLFormElement);
		expect(await screen.findByText('The code is wrong, expired or already used')).toBeInTheDocument();
	});

	it('uses generic text for server faults', async () => {
		mockApi.startAssistantUnlock.mockRejectedValue(new HttpError('internal detail', 500));
		render(AssistantUnlock, { tenantId: 't1' });
		await fireEvent.input(screen.getByLabelText('Email address'), { target: { value: 'p@example.invalid' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Email me a code' }));
		expect(await screen.findByText('AI could not be unlocked. Try again.')).toBeInTheDocument();
		expect(screen.queryByText('internal detail')).toBeNull();
	});
});

describe('shouldShowAssistantUnlock', () => {
	const mod = (unlock: boolean, enabled: boolean) => ({ id: 'assistant', unlock, access: { enabled } });
	it('offers unlock only when available, locked, and AI is on', () => {
		expect(shouldShowAssistantUnlock(mod(true, false), true)).toBe(true);
		expect(shouldShowAssistantUnlock(mod(true, true), true)).toBe(false);
		expect(shouldShowAssistantUnlock(mod(false, false), true)).toBe(false);
		expect(shouldShowAssistantUnlock(mod(true, false), false)).toBe(false);
		expect(shouldShowAssistantUnlock(undefined, true)).toBe(false);
	});
});
