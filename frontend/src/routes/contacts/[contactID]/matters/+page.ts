import { error } from '@sveltejs/kit';
import { api } from '#lib/api.ts';
import * as m from '#lib/paraglide/messages.js';
import { getMatterLabels } from '#lib/workflows/labels.ts';
import type { PageLoad } from './$types';

export const ssr = false;

export const load = (async ({ params, url }) => {
	const tenantId = url.searchParams.get('tenant');
	if (!tenantId) error(400, m.errors_noOrganizationSelected());
	const matterId = url.searchParams.get('matter');
	const [contact, matters, memberships] = await Promise.all([
		api.getContact(tenantId, params.contactID),
		api.listMatters(tenantId, params.contactID),
		api.getMyTenants().catch(() => []),
	]);
	const membership = memberships.find((item) => item.tenant.id === tenantId);
	const matter = matters.find((item) => item.id === matterId);
	if (matterId && !matter) error(404, m.matters_unavailable());
	return { tenantId, contact, matters, matter, labels: getMatterLabels(membership?.tenant) };
}) satisfies PageLoad;
