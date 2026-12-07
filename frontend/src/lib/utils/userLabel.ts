import type { TenantUser } from '#lib/api.ts';

type Labelled = { name?: string; email?: string; user_id: string };

const shortId = (id: string) => id.slice(0, 8) + '…';

/** Display name for a user: name, else email, else a shortened id. */
export function userLabel(u: Labelled | null | undefined): string {
	if (!u) return '-';
	return u.name || u.email || shortId(u.user_id);
}

/** Look an id up in a user list or map; unknown ids show shortened, an empty id shows '-'. */
export function userLabelById(
	id: string | null | undefined,
	users: TenantUser[] | Map<string, TenantUser>
): string {
	if (!id) return '-';
	const u = Array.isArray(users) ? users.find((x) => x.user_id === id) : users.get(id);
	return u ? userLabel(u) : shortId(id);
}
