import { error } from '@sveltejs/kit';
import { api } from '#lib/api.ts';
import * as m from '#lib/paraglide/messages.js';
import { getMatterLabels } from '#lib/workflows/labels.ts';
import type { PageLoad } from './$types';

export const ssr = false;

export const load: PageLoad = async ({ url, depends }) => {
	const tenantId = url.searchParams.get('tenant');
	if (!tenantId) error(400, m.errors_noOrganizationSelected());
	depends('workspace:matters');
	const [matters, memberships] = await Promise.all([api.listWorkspaceMatters(tenantId), api.getMyTenants()]);
	const membership = memberships.find((item) => item.tenant.id === tenantId);
	return {
		tenantId,
		matters,
		labels: getMatterLabels(membership?.tenant),
		canManage: membership?.role === 'owner' || membership?.role === 'admin',
	};
};
