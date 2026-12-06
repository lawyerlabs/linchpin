/** The kinds of change a person can be allowed to make. They mirror the API's write rules. */
export type Permission =
	| 'contacts'
	| 'tasks' // matter tasks and workflow card movement
	| 'task_boards' // workflow boards, columns, and reusable templates
	| 'settings';

const ACCOUNTING_ROLES = ['owner', 'admin', 'accountant'];

const ALLOWED: Record<Permission, string[]> = {
	contacts: ACCOUNTING_ROLES,
	tasks: ACCOUNTING_ROLES,
	task_boards: ['owner', 'admin'],
	settings: ['owner', 'admin']
};

/**
 * Whether a role may make a kind of change. This only decides what the screen offers; the API
 * checks every write itself. While the role is not known yet the answer is yes, so a slow load
 * never hides a control from someone who is allowed to use it.
 */
export function can(role: string | null | undefined, permission: Permission): boolean {
	if (!role) return true;
	return ALLOWED[permission].includes(role);
}
