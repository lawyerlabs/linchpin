import {
	api,
	type CreateTaskRequest,
	type DeadlinePeriod,
	type MatterTask,
	type PatchTaskRequest,
	type SaveTaskColumnRequest,
	type SaveTaskTemplateRequest,
	type TaskBoard,
	type TaskColumn,
	type TaskEvent,
	type TaskListFilter,
	type TaskPage,
	type TaskTemplate,
	type Tenant,
	type TenantUser
} from '#lib/api.ts';

export interface AccessibleMatterOption {
	reference?: string;
	id: string;
	name: string;
	contact_id: string;
	client_name: string;
}

export interface AssignableMember {
	user_id: string;
	label: string;
	role?: string;
}

export interface CurrentUserSummary {
	id: string;
	email: string;
	name: string;
}

export interface WorkflowContext {
	currentUser: CurrentUserSummary;
	tenant: Tenant | null;
	role: string | null;
	matters: AccessibleMatterOption[];
	assignees: AssignableMember[];
}

export interface WorkflowGateway extends Pick<typeof api, 'setTaskPin' | 'getTaskReview' | 'submitTaskDraft' | 'decideTaskReview'> {
	loadContext(tenantId: string): Promise<WorkflowContext>;
	resolveMissingMatters(
		tenantId: string,
		tasks: MatterTask[],
		knownMatters: Map<string, AccessibleMatterOption>
	): Promise<AccessibleMatterOption[]>;
	listBoards(tenantId: string): Promise<TaskBoard[]>;
	createBoard(tenantId: string, name: string): Promise<TaskBoard>;
	updateBoard(tenantId: string, boardId: string, name: string): Promise<TaskBoard>;
	listColumns(tenantId: string, boardId: string): Promise<TaskColumn[]>;
	createColumn(tenantId: string, boardId: string, data: SaveTaskColumnRequest): Promise<TaskColumn>;
	updateColumn(
		tenantId: string,
		boardId: string,
		columnId: string,
		data: SaveTaskColumnRequest
	): Promise<TaskColumn>;
	deleteColumn(tenantId: string, boardId: string, columnId: string): Promise<void>;
	listTemplates(tenantId: string, boardId: string): Promise<TaskTemplate[]>;
	createTemplate(
		tenantId: string,
		boardId: string,
		data: SaveTaskTemplateRequest
	): Promise<TaskTemplate>;
	updateTemplate(
		tenantId: string,
		boardId: string,
		templateId: string,
		data: SaveTaskTemplateRequest
	): Promise<TaskTemplate>;
	applyTemplate(tenantId: string, matterId: string, templateId: string): Promise<MatterTask[]>;
	listTasks(tenantId: string, filter?: TaskListFilter): Promise<TaskPage>;
	listMatterTasks(tenantId: string, matterId: string, filter?: TaskListFilter): Promise<TaskPage>;
	listDeadlines(tenantId: string, period: DeadlinePeriod, filter?: TaskListFilter): Promise<TaskPage>;
	listCompletedTasksForUser(
		tenantId: string,
		userId: string,
		completedColumnIds: Set<string>,
		filter?: TaskListFilter
	): Promise<TaskPage>;
	getTask(tenantId: string, taskId: string, matterId?: string): Promise<MatterTask>;
	createTask(tenantId: string, matterId: string, data: CreateTaskRequest): Promise<MatterTask>;
	patchTask(
		tenantId: string,
		taskId: string,
		data: PatchTaskRequest,
		matterId?: string
	): Promise<MatterTask>;
	getTaskHistory(tenantId: string, taskId: string): Promise<TaskEvent[]>;
}

type TenantUserWithOptionalProfile = TenantUser & {
	name?: string;
	email?: string;
};

function formatMemberLabel(member: TenantUserWithOptionalProfile, currentUser: CurrentUserSummary): string {
	if (member.user_id === currentUser.id) {
		return currentUser.name || currentUser.email || 'You';
	}
	if (member.name && member.email) return `${member.name} (${member.email})`;
	if (member.name) return member.name;
	if (member.email) return member.email;
	const shortId = member.user_id.slice(0, 8);
	return member.role ? `${member.role} (${shortId})` : shortId;
}

/** Collect the API's bounded task pages for views that show the entire filtered list. */
export async function fetchAllTaskPages(
	getPage: (query: TaskListFilter) => Promise<TaskPage>,
	filter: TaskListFilter
): Promise<TaskPage> {
	const limit = 200;
	const items = new Map<string, MatterTask>();
	let offset = 0;
	let total: number;
	do {
		const page = await getPage({ ...filter, limit, offset });
		for (const task of page.items) items.set(task.id, task);
		offset += page.items.length;
		total = page.total;
		if (!page.items.length) break;
	} while (offset < total);
	return { items: Array.from(items.values()), total: items.size, limit, offset: 0 };
}

export function createApiWorkflowGateway(client: typeof api = api): WorkflowGateway {
	return {
		async loadContext(tenantId: string): Promise<WorkflowContext> {
			const [currentUser, memberships, matters] = await Promise.all([
				client.getCurrentUser(),
				client.getMyTenants(),
				client.listWorkspaceMatters(tenantId)
			]);

			const membership = memberships.find((m) => m.tenant.id === tenantId) ?? null;
			const tenant = membership?.tenant ?? null;
			const role = membership?.role ?? null;

			const assignees: AssignableMember[] = [];
			const seen = new Set<string>();

			if (role === 'owner' || role === 'admin') {
				try {
					const members = await client.listTenantUsers(tenantId);
					for (const member of members) {
						if (!member.is_active || seen.has(member.user_id)) continue;
						seen.add(member.user_id);
						assignees.push({
							user_id: member.user_id,
							label: formatMemberLabel(member, currentUser),
							role: member.role
						});
					}
				} catch {
					// Fall back to the signed-in user when user directory access is denied.
				}
			}

			if (!seen.has(currentUser.id) && role !== 'viewer') {
				seen.add(currentUser.id);
				assignees.unshift({
					user_id: currentUser.id,
					label: currentUser.name || currentUser.email || 'You',
					role: role ?? undefined
				});
			}

			return {
				currentUser: {
					id: currentUser.id,
					email: currentUser.email,
					name: currentUser.name
				},
				tenant,
				role,
				matters,
				assignees
			};
		},

		async resolveMissingMatters(
			tenantId: string,
			tasks: MatterTask[],
			knownMatters: Map<string, AccessibleMatterOption>
		): Promise<AccessibleMatterOption[]> {
			const missingIds = Array.from(
				new Set(tasks.map((task) => task.matter_id).filter((id) => id && !knownMatters.has(id)))
			);
			if (missingIds.length === 0) return [];

			const resolved = await Promise.all(
				missingIds.map(async (matterId) => {
					try {
						const matter = await client.getMatter(tenantId, matterId);
						return {
							id: matter.id,
							name: matter.name,
							contact_id: matter.contact_id,
							client_name: ''
						} satisfies AccessibleMatterOption;
					} catch {
						return null;
					}
				})
			);
			return resolved.filter((item): item is AccessibleMatterOption => item !== null);
		},

		setTaskPin: (tenantId, id, pinned) => client.setTaskPin(tenantId, id, pinned),
		listBoards: (tenantId) => client.listTaskBoards(tenantId),
		createBoard: (tenantId, name) => client.createTaskBoard(tenantId, name),
		updateBoard: (tenantId, boardId, name) => client.updateTaskBoard(tenantId, boardId, name),
		listColumns: (tenantId, boardId) => client.listTaskColumns(tenantId, boardId),
		createColumn: (tenantId, boardId, data) => client.createTaskColumn(tenantId, boardId, data),
		updateColumn: (tenantId, boardId, columnId, data) =>
			client.updateTaskColumn(tenantId, boardId, columnId, data),
		deleteColumn: (tenantId, boardId, columnId) =>
			client.deleteTaskColumn(tenantId, boardId, columnId),
		listTemplates: (tenantId, boardId) => client.listTaskTemplates(tenantId, boardId),
		createTemplate: (tenantId, boardId, data) =>
			client.createTaskTemplate(tenantId, boardId, data),
		updateTemplate: (tenantId, boardId, templateId, data) =>
			client.updateTaskTemplate(tenantId, boardId, templateId, data),
		applyTemplate: (tenantId, matterId, templateId) =>
			client.applyTaskTemplate(tenantId, matterId, templateId),
		listTasks: (tenantId, filter) => client.listTasks(tenantId, filter),
		listMatterTasks: (tenantId, matterId, filter) =>
			client.listMatterTasks(tenantId, matterId, filter),
		listDeadlines: (tenantId, period, filter) => client.listDeadlines(tenantId, period, filter),

		async listCompletedTasksForUser(
			tenantId: string,
			userId: string,
			completedColumnIds: Set<string>,
			filter?: TaskListFilter
		): Promise<TaskPage> {
			if (completedColumnIds.size === 0) {
				return { items: [], total: 0, limit: filter?.limit ?? 200, offset: 0 };
			}

			// Deadlines exclude completed columns, so use the signed-in user's task list.
			const all = await fetchAllTaskPages(
				(query) => client.listTasks(tenantId, query),
				{ ...filter, assignee: userId }
			);
			const completed = all.items.filter((task) => completedColumnIds.has(task.column_id));
			return {
				items: completed,
				total: completed.length,
				limit: all.limit,
				offset: 0
			};
		},

		getTask: (tenantId, taskId, matterId) => client.getTask(tenantId, taskId, matterId),
		createTask: (tenantId, matterId, data) => client.createTask(tenantId, matterId, data),
		patchTask: (tenantId, taskId, data, matterId) =>
			client.patchTask(tenantId, taskId, data, matterId),
		getTaskReview: (tenantId, taskId) => client.getTaskReview(tenantId, taskId),
		submitTaskDraft: (tenantId, taskId, data) => client.submitTaskDraft(tenantId, taskId, data),
		decideTaskReview: (tenantId, taskId, version, decision) => client.decideTaskReview(tenantId, taskId, version, decision),
		getTaskHistory: (tenantId, taskId) => client.getTaskHistory(tenantId, taskId)
	};
}

export const apiWorkflowGateway = createApiWorkflowGateway();
