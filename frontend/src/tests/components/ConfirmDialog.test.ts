import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import ConfirmDialog from '#lib/components/ConfirmDialog.svelte';
import { confirmAction, confirmState, settleConfirm } from '#lib/stores/confirm.svelte.ts';

afterEach(() => {
	cleanup();
	// Reset any pending confirm state.
	confirmState.current = null;
});

describe('ConfirmDialog component', () => {
	it('calls onconfirm when the confirm button is clicked', async () => {
		let confirmed: boolean | null = null;
		render(ConfirmDialog, {
			open: true,
			title: 'Delete file?',
			body: 'This cannot be undone.',
			confirmLabel: 'Delete',
			destructive: true,
			onconfirm: () => { confirmed = true; },
			oncancel: () => { confirmed = false; }
		});
		expect(screen.getByRole('alertdialog')).toBeInTheDocument();
		expect(screen.getByText('Delete file?')).toBeVisible();
		expect(screen.getByText('This cannot be undone.')).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
		expect(confirmed).toBe(true);
	});

	it('calls oncancel when the Cancel button is clicked', async () => {
		let confirmed: boolean | null = null;
		render(ConfirmDialog, {
			open: true,
			title: 'Remove user?',
			onconfirm: () => { confirmed = true; },
			oncancel: () => { confirmed = false; }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(confirmed).toBe(false);
	});

	it('uses "Confirm" as default label and shows no description when body is omitted', () => {
		render(ConfirmDialog, {
			open: true,
			title: 'Proceed?',
			onconfirm: () => {},
			oncancel: () => {}
		});
		expect(screen.getByRole('button', { name: 'Confirm' })).toBeInTheDocument();
		expect(screen.queryByRole('note')).toBeNull();
	});
});

describe('confirmAction store', () => {
	it('resolves true when settleConfirm(true) is called', async () => {
		const promise = confirmAction({ title: 'Sign out everywhere?' });
		expect(confirmState.current).not.toBeNull();
		expect(confirmState.current?.title).toBe('Sign out everywhere?');
		settleConfirm(true);
		await expect(promise).resolves.toBe(true);
		expect(confirmState.current).toBeNull();
	});

	it('resolves false when settleConfirm(false) is called (Escape / Cancel)', async () => {
		const promise = confirmAction({ title: 'Delete?' });
		settleConfirm(false);
		await expect(promise).resolves.toBe(false);
		expect(confirmState.current).toBeNull();
	});

	it('cancels a pending confirmation when a second one is requested', async () => {
		const first = confirmAction({ title: 'First' });
		const second = confirmAction({ title: 'Second' });
		// First should have resolved false (cancelled).
		await expect(first).resolves.toBe(false);
		expect(confirmState.current?.title).toBe('Second');
		settleConfirm(true);
		await expect(second).resolves.toBe(true);
	});

	it('passes destructive and body options through to the state', () => {
		const p = confirmAction({ title: 'Remove?', body: 'Cannot undo.', destructive: true, confirmLabel: 'Remove' });
		expect(confirmState.current?.destructive).toBe(true);
		expect(confirmState.current?.body).toBe('Cannot undo.');
		expect(confirmState.current?.confirmLabel).toBe('Remove');
		settleConfirm(false);
		void p;
	});
});
