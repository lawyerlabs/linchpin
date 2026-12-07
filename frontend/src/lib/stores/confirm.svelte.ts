/**
 * Shared imperative confirm dialog. Mount <ConfirmHost /> once in the authenticated
 * layout; call confirmAction() everywhere else instead of window.confirm().
 */

export interface ConfirmOptions {
	title: string;
	/** What will happen and whether it can be undone. */
	body?: string;
	confirmLabel?: string;
	destructive?: boolean;
}

export const confirmState = $state<{ current: (ConfirmOptions & { resolve: (ok: boolean) => void }) | null }>({
	current: null
});

/** Resolves true on confirm, false on cancel, Escape or outside click. */
export function confirmAction(options: ConfirmOptions): Promise<boolean> {
	confirmState.current?.resolve(false);
	return new Promise<boolean>((resolve) => {
		confirmState.current = { ...options, resolve };
	});
}

export function settleConfirm(ok: boolean): void {
	const current = confirmState.current;
	confirmState.current = null;
	current?.resolve(ok);
}
