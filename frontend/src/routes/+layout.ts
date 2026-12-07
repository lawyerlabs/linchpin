import { redirect } from '@sveltejs/kit';
import { browser } from '$app/env';
import { api } from '#lib/api.ts';
import { defaultTenantId } from '#lib/utils/tenant.ts';
import type { LayoutLoad } from './$types';

const TENANT_ROUTES = /^\/(dashboard|matters|boards|contacts|files|settings|admin)(\/|$)/;

// Workspace pages need ?tenant=. A bookmark or typed address without it opens the person's default firm
// instead of an error page. Only a missing param redirects; an invalid one is left to the page, so this never loops.
export const load: LayoutLoad = async ({ url }) => {
	if (!browser || url.searchParams.has('tenant') || !TENANT_ROUTES.test(url.pathname) || !api.isAuthenticated) return;
	// On failure, fall through to the page's own no-tenant message; a 401 is already sent to sign-in by api.request.
	const tenantId = defaultTenantId(await api.getMyTenants().catch(() => []));
	if (!tenantId) return;
	const target = new URL(url);
	target.searchParams.set('tenant', tenantId);
	redirect(307, target.pathname + target.search + target.hash);
};
