/**
 * The matters this browser opened last, per tenant, for Today's "Recent matters" panel (ADR-009).
 * Only ids are kept: Today shows a matter only when the API still returns it to the viewer, so a
 * removed grant or another person on the same browser never sees a name they cannot open.
 */
const LIMIT = 5;
const key = (tenantId: string) => `recent-matters:${tenantId}`;

export function recentMatterIds(tenantId: string): string[] {
	try {
		const parsed: unknown = JSON.parse(localStorage.getItem(key(tenantId)) ?? '[]');
		return Array.isArray(parsed) ? parsed.filter((id): id is string => typeof id === 'string').slice(0, LIMIT) : [];
	} catch {
		return [];
	}
}

export function recordMatterVisit(tenantId: string, matterId: string): void {
	try {
		const ids = [matterId, ...recentMatterIds(tenantId).filter((id) => id !== matterId)].slice(0, LIMIT);
		localStorage.setItem(key(tenantId), JSON.stringify(ids));
	} catch {
		// Storage unavailable: the panel falls back to its empty state.
	}
}
