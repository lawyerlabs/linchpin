import type { Page } from '$app/state';
import type { Tenant } from '#lib/api.ts';
import * as m from '#lib/paraglide/messages.js';
import { HttpError } from '#lib/errors.ts';

export function hasCompanyProfile(tenant: Tenant): boolean {
	const s = tenant.settings ?? {};
	return Boolean(s.reg_code || s.address || s.email || s.phone);
}

/**
 * Result of tenant validation
 */
export interface TenantValidationResult {
	tenantId: string | null;
	valid: boolean;
	error?: string;
}

/** The firm to open when the URL names none: the person's default membership, else their first. */
export function defaultTenantId(memberships: { tenant: { id: string }; is_default: boolean }[]): string | null {
	return (memberships.find((item) => item.is_default) ?? memberships[0])?.tenant.id ?? null;
}

export function tenantSwitchUrl(page: Pick<Page, 'url' | 'route'>, tenantId: string): URL {
	const url = new URL(page.url.href);
	if (url.searchParams.get('tenant') === tenantId) return url;

	if (page.route.id === '/contacts/[contactID]/matters') url.pathname = '/contacts';
	url.searchParams.delete('contact');
	url.searchParams.delete('matter');
	url.searchParams.delete('board');
	url.searchParams.delete('column');
	url.searchParams.delete('assignee');
	url.searchParams.delete('due_before');
	url.searchParams.delete('due_after');
	url.searchParams.delete('period');
	url.searchParams.delete('task');
	url.searchParams.set('tenant', tenantId);
	return url;
}

/**
 * Get tenant ID from page URL with validation
 * Returns tenantId if valid, null with error message if invalid
 */
export function getTenantId(page: Page): TenantValidationResult {
	const tenantId = page.url.searchParams.get('tenant');

	if (!tenantId) {
		return {
			tenantId: null,
			valid: false,
			error: m.errors_noOrganizationSelected()
		};
	}

	return {
		tenantId,
		valid: true
	};
}

/**
 * Require tenant ID - throws error if not present
 * Use this in action handlers where tenant is required
 */
export function requireTenantId(
	page: Page,
	onError?: (error: string) => void
): string | null {
	const result = getTenantId(page);

	if (!result.valid) {
		if (onError && result.error) {
			onError(result.error);
		}
		return null;
	}

	return result.tenantId;
}

/**
 * Parse API error response into user-friendly message
 */
export function parseApiError(err: unknown): string {
	if (err instanceof HttpError) {
		// The server's own text explains a refused request (400) or a conflict (409), so it is
		// shown as written. A missing permission and a server fault get a fixed, plain message.
		if (err.status === 403) return m.errors_forbidden();
		if (err.status >= 500) return m.errors_serverError();
		if (err.status === 409) return err.message || m.errors_conflict();
	}
	if (err instanceof Error) {
		const message = err.message.toLowerCase();

		// Handle specific error types
		if (message.includes('access denied') || message.includes('forbidden')) {
			return m.errors_accessDenied();
		}
		if (message.includes('unauthorized') || message.includes('401')) {
			return m.errors_unauthorized();
		}
		if (message.includes('not found') || message.includes('404')) {
			return m.errors_notFound();
		}
		if (message.includes('network') || message.includes('fetch')) {
			return m.errors_networkError();
		}

		// Return the original message if it's informative
		return err.message;
	}

	return m.errors_loadFailed();
}

/**
 * Create a standard action handler wrapper that handles tenant validation and errors
 */
export function createActionHandler<T extends unknown[]>(
	page: Page,
	action: (tenantId: string, ...args: T) => Promise<void>,
	options: {
		onError: (error: string) => void;
		onLoading?: (loading: boolean) => void;
		onSuccess?: (message: string) => void;
		successMessage?: string;
	}
) {
	return async (...args: T) => {
		const tenantId = requireTenantId(page, options.onError);
		if (!tenantId) return;

		options.onLoading?.(true);
		try {
			await action(tenantId, ...args);
			if (options.successMessage && options.onSuccess) {
				options.onSuccess(options.successMessage);
			}
		} catch (err) {
			options.onError(parseApiError(err));
		} finally {
			options.onLoading?.(false);
		}
	};
}
