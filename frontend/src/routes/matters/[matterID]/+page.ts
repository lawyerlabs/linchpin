import { error } from '@sveltejs/kit';
import { api } from '#lib/api.ts';
import * as m from '#lib/paraglide/messages.js';
import { getMatterLabels } from '#lib/workflows/labels.ts';
import type { PageLoad } from './$types';

export const ssr = false;

export const load = (async ({ params, url }) => {
	const tenantId = url.searchParams.get('tenant');
	if (!tenantId) error(400, m.errors_noOrganizationSelected());
	const [matter, tenant] = await Promise.all([
		api.getMatter(tenantId, params.matterID),
		api.getTenant(tenantId),
	]);
	return { tenantId, matter, labels: getMatterLabels(tenant) };
}) satisfies PageLoad;
