import { error } from '@sveltejs/kit';
import { api } from '#lib/api.ts';
import * as m from '#lib/paraglide/messages.js';
import type { PageLoad } from './$types';

export const ssr = false;

export const load = (async ({ params, url }) => {
	const tenantId = url.searchParams.get('tenant');
	if (!tenantId) error(400, m.errors_noOrganizationSelected());
	const matterId = url.searchParams.get('matter');
	const [contact, matters] = await Promise.all([
		api.getContact(tenantId, params.contactID),
		api.listMatters(tenantId, params.contactID),
	]);
	const matter = matters.find((item) => item.id === matterId);
	if (matterId && !matter) error(404, m.matters_unavailable());
	return { tenantId, contact, matters, matter };
}) satisfies PageLoad;
