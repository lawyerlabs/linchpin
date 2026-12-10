import { api } from './api';

/**
 * The OpenRouter callback URL is fixed, so the workspace that started the sign-in is kept in this
 * tab's session storage until the callback page reads it. It holds a workspace ID, never a secret.
 */
const TENANT_KEY = 'linchpin.openrouterConnect.tenant';

/** Starts the OpenRouter sign-in for a workspace and sends the browser to openrouter.ai. */
export async function beginOpenRouterConnect(
	tenantId: string,
	go: (url: string) => void = (url) => window.location.assign(url)
): Promise<void> {
	const { authorization_url } = await api.startOpenRouterConnect(tenantId);
	try {
		sessionStorage.setItem(TENANT_KEY, tenantId);
	} catch {
		// Without storage the callback asks the admin to start again.
	}
	go(authorization_url);
}

/** Returns and forgets the workspace that started the sign-in in this tab. */
export function takeOpenRouterTenant(): string {
	try {
		const tenantId = sessionStorage.getItem(TENANT_KEY) ?? '';
		sessionStorage.removeItem(TENANT_KEY);
		return tenantId;
	} catch {
		return '';
	}
}
