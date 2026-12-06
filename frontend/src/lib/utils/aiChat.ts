import { HttpError, StreamError } from '#lib/errors.ts';
import { withTenant } from '#lib/components/shell/nav.ts';

/**
 * The in-app path to open for an assistant navigate action, with the current
 * tenant kept. Returns null for anything that is not a same-origin path, so a
 * model reply can never send the user to another site.
 */
export function chatNavigationTarget(path: string, tenantId: string): string | null {
	if (!path.startsWith('/') || path.startsWith('//') || path.includes('\\')) return null;
	return withTenant(path, tenantId);
}

/** A user-facing message for a failed chat request. */
export function chatErrorMessage(err: unknown): string {
	if (err instanceof StreamError) return err.message;
	if (err instanceof HttpError) {
		switch (err.status) {
			case 501:
				return 'The AI assistant is not set up on this server. Ask an administrator to configure it.';
			case 403:
				return "You don't have permission to use the AI assistant in this workspace.";
			case 401:
				return 'Your session expired. Please log in again.';
			case 413:
				return 'This conversation is too long to send. Clear the chat and try again.';
			case 400:
				// The server's validation text describes what was rejected.
				return err.message
					? `The assistant could not accept this request: ${err.message}`
					: 'The assistant could not accept this request.';
		}
		if (err.status >= 500) return 'The assistant could not answer right now. Try again in a moment.';
		return 'The assistant could not answer this request.';
	}
	if (err instanceof TypeError) return 'Could not reach the server. Check your connection and try again.';
	return 'Sorry, something went wrong.';
}
