import { derived, writable } from 'svelte/store';
import { api, type TenantMembership } from '#lib/api.ts';
import { getMatterLabels } from '#lib/workflows/labels.ts';
import { can, type Permission } from '#lib/utils/permissions.ts';

/** The signed-in person's role in the tenant on screen, or null while unknown. */
export const tenantRole = writable<string | null>(null);
/** Whether the signed-in user may administer instance-wide plugins. */
export const instanceOperator = writable(false);

/** `$canWrite('contacts')` tells a screen whether to offer a kind of change. */
export const canWrite = derived(tenantRole, (role) => (permission: Permission) => can(role, permission));

export const tenantMatterLabels = writable(getMatterLabels(null));
export const tenantDisplayName = writable<string | null>(null);
let targetTenant: string | null = null;
let memberships: ReturnType<typeof api.getMyTenants> | null = null;

/** Last resolved memberships, readable synchronously so a newly mounted switcher can render at once. */
export const cachedMemberships = writable<TenantMembership[] | null>(null);

/** The person's memberships, fetched once and shared. `refresh` replaces the cache with a new request. */
export function getMemberships(refresh = false): Promise<TenantMembership[]> {
	if (refresh || !memberships) {
		const request = api.getMyTenants();
		memberships = request;
		request.then(
			(list) => {
				if (memberships === request) cachedMemberships.set(list);
			},
			() => {
				if (memberships === request) memberships = null;
			}
		);
	}
	return memberships;
}

/** Look up the role in a tenant. Memberships are fetched once and reused as the tenant changes. */
export async function loadTenantRole(tenantId: string | null): Promise<void> {
	if (tenantId !== targetTenant) tenantRole.set(null);
	targetTenant = tenantId;
	tenantDisplayName.set(null);
	tenantMatterLabels.set(getMatterLabels(null));
	if (!tenantId) {
		tenantRole.set(null);
		return;
	}
	try {
		const found = (await getMemberships()).find((m) => m.tenant.id === tenantId);
		if (targetTenant !== tenantId) return;
		tenantMatterLabels.set(getMatterLabels(found?.tenant));
		tenantRole.set(found?.role ?? null);
		tenantDisplayName.set(found?.tenant.name ?? null);
	} catch {
		if (targetTenant !== tenantId) return;
		tenantRole.set(null);
	}
}

/** Forget the cached memberships, for example after signing out. */
export function resetTenantRole(): void {
	instanceOperator.set(false);
	targetTenant = null;
	tenantDisplayName.set(null);
	tenantMatterLabels.set(getMatterLabels(null));
	memberships = null;
	cachedMemberships.set(null);
	tenantRole.set(null);
}
