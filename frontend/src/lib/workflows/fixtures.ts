import type {
	CreateTaskRequest,
	DeadlinePeriod,
	MatterTask,
	PatchTaskRequest,
	SaveTaskColumnRequest,
	SaveTaskTemplateRequest,
	TaskBoard,
	TaskColumn,
	TaskEvent,
	TaskListFilter,
	TaskPage,
	TaskTemplate,
	Tenant
} from '#lib/api.ts';
import { HttpError } from '#lib/errors.ts';
import { todayInTimezone } from './labels';
import { fetchAllTaskPages } from './gateway';
import type {
	AccessibleMatterOption,
	AssignableMember,
	CurrentUserSummary,
	WorkflowContext,
	WorkflowGateway
} from './gateway';

export interface FixtureWorkflowOptions {
	tenantId?: string;
	role?: 'owner' | 'admin' | 'accountant' | 'viewer';
	matterLabel?: string;
	matterLabelPlural?: string;
	timezone?: string;
	referenceDate?: string;
}

export interface FixtureWorkflowController extends WorkflowGateway {
	revokeMatterAccess(matterId: string): void;
	grantMatterAccess(matterId: string): void;
	setRole(role: 'owner' | 'admin' | 'accountant' | 'viewer'): void;
	setRejectNextMove(message: string | null, status?: number): void;
	setMatterLabel(singular: string, plural?: string): void;
	deferNextPatch(): { release: () => void };
	/** Marks tasks as having an undecided current draft, as the `pending_review` filter reports. */
	setPendingReview(taskIds: string[]): void;
}

function addDays(baseIsoDate: string, deltaDays: number): string {
	const [y, m, d] = baseIsoDate.split('-').map(Number);
	const dt = new Date(Date.UTC(y, m - 1, d + deltaDays));
	return dt.toISOString().slice(0, 10);
}

function sortTasks(a: MatterTask, b: MatterTask): number {
	if (a.due_date && b.due_date) {
		if (a.due_date !== b.due_date) return a.due_date.localeCompare(b.due_date);
	} else if (a.due_date && !b.due_date) {
		return -1;
	} else if (!a.due_date && b.due_date) {
		return 1;
	}
	return a.id.localeCompare(b.id);
}

/**
 * Deterministic in-memory workflow gateway for #129 tests before and alongside Stage 2 API checks.
 * Never wired as the default gateway in production routes.
 */
export function createFixtureWorkflowGateway(
	options: FixtureWorkflowOptions = {}
): FixtureWorkflowController {
	const tenantId = options.tenantId ?? '00000000-0000-0000-0000-000000000101';
	const timezone = options.timezone ?? 'America/Toronto';
	const today = options.referenceDate ?? todayInTimezone(timezone);

	let role: 'owner' | 'admin' | 'accountant' | 'viewer' = options.role ?? 'owner';
	let nextMoveError: { message: string; status: number } | null = null;
	let deferredPatchGate: Promise<void> | null = null;
	let eventSeq = 100;
	let idSeq = 100;

	const currentUser: CurrentUserSummary = {
		id: '10000000-0000-0000-0000-000000000001',
		email: 'alex.rivera@example.com',
		name: 'Alex Rivera'
	};

	const tenant: Tenant = {
		id: tenantId,
		name: 'Alder Legal LLP',
		slug: 'alder-legal',
		schema_name: 'tenant_fixture',
		is_active: true,
		onboarding_completed: true,
		created_at: '2026-01-01T00:00:00Z',
		updated_at: '2026-01-01T00:00:00Z',
		settings: {
			country_code: 'CA',
			timezone,
			date_format: 'YYYY-MM-DD',
			matter_label: options.matterLabel,
			matter_label_plural: options.matterLabelPlural
		}
	};

	const assignees: AssignableMember[] = [
		{ user_id: currentUser.id, label: 'Alex Rivera (alex.rivera@example.com)', role: 'owner' },
		{
			user_id: '10000000-0000-0000-0000-000000000002',
			label: 'Priya Patel (priya.patel@example.com)',
			role: 'accountant'
		},
		{
			user_id: '10000000-0000-0000-0000-000000000003',
			label: 'Sam Lee (sam.lee@example.com)',
			role: 'viewer'
		}
	];

	const allMatters: AccessibleMatterOption[] = [
		{
			id: '20000000-0000-0000-0000-000000000001',
			name: 'Ontario OBCA Incorporation',
			contact_id: '30000000-0000-0000-0000-000000000001',
			client_name: 'Harbourview Ventures Inc.'
		},
		{
			id: '20000000-0000-0000-0000-000000000002',
			name: 'Federal Subsidiary Incorporation',
			contact_id: '30000000-0000-0000-0000-000000000001',
			client_name: 'Harbourview Ventures Inc.'
		},
		{
			id: '20000000-0000-0000-0000-000000000003',
			name: 'Share Restructuring',
			contact_id: '30000000-0000-0000-0000-000000000002',
			client_name: 'Northline Studio Ltd.'
		},
		{
			id: '20000000-0000-0000-0000-000000000004',
			name: 'King St. Retail Lease',
			contact_id: '30000000-0000-0000-0000-000000000003',
			client_name: 'Alder Street Foods'
		}
	];

	const revokedMatterIds = new Set<string>();
	const pendingReviewTaskIds = new Set<string>();

	const boards: TaskBoard[] = [
		{ id: 'board-inc', tenant_id: tenantId, name: 'Incorporation' },
		{ id: 'board-lease', tenant_id: tenantId, name: 'Real Estate & Leasing' }
	];

	const columns: TaskColumn[] = [
		{
			id: 'col-intake',
			tenant_id: tenantId,
			board_id: 'board-inc',
			name: 'Intake & Conflicts',
			position: 0,
			completed: false
		},
		{
			id: 'col-articles',
			tenant_id: tenantId,
			board_id: 'board-inc',
			name: 'Articles & Filings',
			position: 1,
			completed: false
		},
		{
			id: 'col-minutebook',
			tenant_id: tenantId,
			board_id: 'board-inc',
			name: 'Minute Book',
			position: 2,
			completed: false
		},
		{
			id: 'col-complete',
			tenant_id: tenantId,
			board_id: 'board-inc',
			name: 'Complete',
			position: 3,
			completed: true
		},
		{
			id: 'col-lease-review',
			tenant_id: tenantId,
			board_id: 'board-lease',
			name: 'Lease Review',
			position: 0,
			completed: false
		},
		{
			id: 'col-lease-done',
			tenant_id: tenantId,
			board_id: 'board-lease',
			name: 'Executed',
			position: 1,
			completed: true
		}
	];

	const templates: TaskTemplate[] = [
		{
			id: 'tpl-obca',
			tenant_id: tenantId,
			board_id: 'board-inc',
			name: 'Standard OBCA Incorporation',
			items: [
				{
					column_id: 'col-intake',
					title: 'Run NUANS & conflict clearance',
					description: 'Confirm corporate name availability and screen related parties.'
				},
				{
					column_id: 'col-articles',
					title: 'Prepare Articles & Form 1',
					description: 'Draft articles, initial directors notice, and registered office.'
				}
			]
		}
	];

	const tasks: MatterTask[] = [
		{
			id: 'task-obca-1',
			tenant_id: tenantId,
			contact_id: '30000000-0000-0000-0000-000000000001',
			matter_id: '20000000-0000-0000-0000-000000000001',
			board_id: 'board-inc',
			column_id: 'col-intake',
			title: 'Clear corporate name NUANS search',
			description: 'Review Ontario name reservation report before filing Articles.',
			assignee_user_id: currentUser.id,
			due_date: addDays(today, -2),
			created_by: currentUser.id,
			created_at: '2026-12-01T10:00:00Z',
			updated_at: '2026-12-01T10:00:00Z'
		},
		{
			id: 'task-obca-2',
			tenant_id: tenantId,
			contact_id: '30000000-0000-0000-0000-000000000001',
			matter_id: '20000000-0000-0000-0000-000000000001',
			board_id: 'board-inc',
			column_id: 'col-articles',
			title: 'File Ontario Articles of Incorporation',
			description: 'Submit OBCA Form 1 and confirm certificate of incorporation.',
			assignee_user_id: currentUser.id,
			due_date: addDays(today, 2),
			created_by: currentUser.id,
			created_at: '2026-12-01T11:00:00Z',
			updated_at: '2026-12-01T11:00:00Z'
		},
		{
			id: 'task-cbca-1',
			tenant_id: tenantId,
			contact_id: '30000000-0000-0000-0000-000000000001',
			matter_id: '20000000-0000-0000-0000-000000000002',
			board_id: 'board-inc',
			column_id: 'col-articles',
			title: 'Draft Federal subsidiary organizational resolutions',
			description: 'Prepare parent-subsidiary share subscription and director consents.',
			assignee_user_id: currentUser.id,
			due_date: addDays(today, 4),
			created_by: currentUser.id,
			created_at: '2026-12-01T12:00:00Z',
			updated_at: '2026-12-01T12:00:00Z'
		},
		{
			id: 'task-northline-1',
			tenant_id: tenantId,
			contact_id: '30000000-0000-0000-0000-000000000002',
			matter_id: '20000000-0000-0000-0000-000000000003',
			board_id: 'board-inc',
			column_id: 'col-minutebook',
			title: 'Update share register and certificates',
			description: 'Issue Class B preferred certificates after exchange.',
			assignee_user_id: '10000000-0000-0000-0000-000000000002',
			due_date: addDays(today, 6),
			created_by: currentUser.id,
			created_at: '2026-12-01T13:00:00Z',
			updated_at: '2026-12-01T13:00:00Z'
		},
		{
			id: 'task-obca-done',
			tenant_id: tenantId,
			contact_id: '30000000-0000-0000-0000-000000000001',
			matter_id: '20000000-0000-0000-0000-000000000001',
			board_id: 'board-inc',
			column_id: 'col-complete',
			title: 'Collect initial retainer and ID verification',
			description: 'Law Society client ID checks completed.',
			assignee_user_id: currentUser.id,
			due_date: addDays(today, -5),
			created_by: currentUser.id,
			created_at: '2026-11-28T09:00:00Z',
			updated_at: '2026-11-29T15:00:00Z'
		},
		{
			id: 'task-lease-1',
			tenant_id: tenantId,
			contact_id: '30000000-0000-0000-0000-000000000003',
			matter_id: '20000000-0000-0000-0000-000000000004',
			board_id: 'board-lease',
			column_id: 'col-lease-review',
			title: 'Review permitted use and indemnity clauses',
			description: 'Confirm landlord cap on consequential damages.',
			assignee_user_id: currentUser.id,
			due_date: addDays(today, 3),
			created_by: currentUser.id,
			created_at: '2026-12-01T14:00:00Z',
			updated_at: '2026-12-01T14:00:00Z'
		}
	];

	const historyByTask = new Map<string, TaskEvent[]>();
	for (const task of tasks) {
		const col = columns.find((c) => c.id === task.column_id);
		historyByTask.set(task.id, [
			{
				id: ++eventSeq,
				field: 'creation',
				actor_user_id: currentUser.id,
				occurred_at: task.created_at,
				old_value: null,
				new_value: {
					column: col ? { ...col } : { id: task.column_id },
					assignee_user_id: task.assignee_user_id,
					due_date: task.due_date
				}
			}
		]);
	}

	function visibleMatters() {
		return allMatters.filter((m) => !revokedMatterIds.has(m.id));
	}

	function requireMatterAccess(matterId: string): AccessibleMatterOption {
		const found = allMatters.find((m) => m.id === matterId);
		if (!found || revokedMatterIds.has(matterId)) {
			throw new HttpError('Record not found', 404);
		}
		return found;
	}

	function requireWriteTask(matterId: string) {
		requireMatterAccess(matterId);
		if (role === 'viewer') {
			throw new HttpError('Insufficient permissions', 403);
		}
	}

	function requireAdmin() {
		if (role !== 'owner' && role !== 'admin') {
			throw new HttpError('Insufficient permissions', 403);
		}
	}

	function deadlineCandidates(period: DeadlinePeriod): MatterTask[] {
		const incompleteColIds = new Set(columns.filter((c) => !c.completed).map((c) => c.id));
		const cutoff = addDays(today, -1);
		return tasks.filter((t) => {
			if (revokedMatterIds.has(t.matter_id)) return false;
			if (t.assignee_user_id !== currentUser.id) return false;
			if (!incompleteColIds.has(t.column_id)) return false;
			if (!t.due_date) return false;
			return period === 'overdue' ? t.due_date <= cutoff : t.due_date >= today;
		});
	}

	function filterTasks(list: MatterTask[], filter?: TaskListFilter): TaskPage {
		let filtered = list.filter((t) => !revokedMatterIds.has(t.matter_id));
		if (filter?.pending_review) filtered = filtered.filter((t) => pendingReviewTaskIds.has(t.id));
		if (filter?.matter_id) {
			requireMatterAccess(filter.matter_id);
			filtered = filtered.filter((t) => t.matter_id === filter.matter_id);
		}
		if (filter?.board_id) filtered = filtered.filter((t) => t.board_id === filter.board_id);
		if (filter?.column_id) filtered = filtered.filter((t) => t.column_id === filter.column_id);
		if (filter?.assignee) filtered = filtered.filter((t) => t.assignee_user_id === filter.assignee);
		if (filter?.due_before) {
			filtered = filtered.filter((t) => t.due_date !== null && t.due_date <= filter.due_before!);
		}
		if (filter?.due_after) {
			filtered = filtered.filter((t) => t.due_date !== null && t.due_date >= filter.due_after!);
		}

		filtered.sort(sortTasks);
		const limit = filter?.limit ?? 50;
		const offset = filter?.offset ?? 0;
		return {
			items: filtered.slice(offset, offset + limit).map((t) => ({ ...t })),
			total: filtered.length,
			limit,
			offset
		};
	}

	return {
		deferNextPatch() {
			let release = () => {};
			const gate = new Promise<void>((resolve) => {
				release = resolve;
			});
			deferredPatchGate = gate;
			return { release };
		},
		revokeMatterAccess(matterId: string) {
			revokedMatterIds.add(matterId);
		},
		grantMatterAccess(matterId: string) {
			revokedMatterIds.delete(matterId);
		},
		setRole(nextRole) {
			role = nextRole;
		},
		setPendingReview(taskIds) {
			pendingReviewTaskIds.clear();
			for (const id of taskIds) pendingReviewTaskIds.add(id);
		},
		setRejectNextMove(message, status = 409) {
			nextMoveError = message ? { message, status } : null;
		},
		setMatterLabel(singular, plural) {
			tenant.settings = {
				...tenant.settings,
				matter_label: singular,
				matter_label_plural: plural
			};
		},

		async loadContext(): Promise<WorkflowContext> {
			return {
				currentUser: { ...currentUser },
				tenant: { ...tenant, settings: { ...tenant.settings } },
				role,
				matters: visibleMatters().map((m) => ({ ...m })),
				assignees: role === 'viewer' ? [] : assignees.map((a) => ({ ...a }))
			};
		},

		async resolveMissingMatters(_tenantId, taskList, knownMatters) {
			return taskList
				.map((t) => t.matter_id)
				.filter((id, i, arr) => arr.indexOf(id) === i && !knownMatters.has(id) && !revokedMatterIds.has(id))
				.map((id) => allMatters.find((m) => m.id === id))
				.filter((m): m is AccessibleMatterOption => Boolean(m))
				.map((m) => ({ ...m }));
		},

		async listBoards() {
			return [...boards].sort((a, b) => a.name.localeCompare(b.name) || a.id.localeCompare(b.id));
		},

		async createBoard(_tenantId, name) {
			requireAdmin();
			const board: TaskBoard = { id: `board-${++idSeq}`, tenant_id: tenantId, name: name.trim() };
			boards.push(board);
			return { ...board };
		},

		async updateBoard(_tenantId, boardId, name) {
			requireAdmin();
			const board = boards.find((b) => b.id === boardId);
			if (!board) throw new HttpError('Record not found', 404);
			board.name = name.trim();
			return { ...board };
		},

		async listColumns(_tenantId, boardId) {
			return columns
				.filter((c) => c.board_id === boardId)
				.sort((a, b) => a.position - b.position || a.id.localeCompare(b.id))
				.map((c) => ({ ...c }));
		},

		async createColumn(_tenantId, boardId, data: SaveTaskColumnRequest) {
			requireAdmin();
			const col: TaskColumn = {
				id: `col-${++idSeq}`,
				tenant_id: tenantId,
				board_id: boardId,
				name: data.name.trim(),
				position: data.position,
				completed: Boolean(data.completed),
				handoff: data.handoff
			};
			columns.push(col);
			return { ...col };
		},

		async updateColumn(_tenantId, boardId, columnId, data: SaveTaskColumnRequest) {
			requireAdmin();
			const col = columns.find((c) => c.board_id === boardId && c.id === columnId);
			if (!col) throw new HttpError('Record not found', 404);
			col.name = data.name.trim();
			col.position = data.position;
			col.completed = Boolean(data.completed);
			if (data.handoff) col.handoff = data.handoff.handler_id ? { ...data.handoff } : undefined;
			return { ...col };
		},

		async deleteColumn(_tenantId, boardId, columnId) {
			requireAdmin();
			const idx = columns.findIndex((c) => c.board_id === boardId && c.id === columnId);
			if (idx === -1) throw new HttpError('Record not found', 404);
			const usedByTask = tasks.some((t) => t.column_id === columnId);
			const usedByTemplate = templates.some((tpl) => tpl.items.some((item) => item.column_id === columnId));
			if (usedByTask || usedByTemplate) {
				throw new HttpError('Record is unavailable or in use', 409);
			}
			columns.splice(idx, 1);
		},

		async listTemplates(_tenantId, boardId) {
			return templates
				.filter((t) => t.board_id === boardId)
				.map((t) => ({ ...t, items: t.items.map((item) => ({ ...item })) }));
		},

		async createTemplate(_tenantId, boardId, data: SaveTaskTemplateRequest) {
			requireAdmin();
			if (data.items.length === 0) throw new HttpError('Invalid task request', 400);
			const tpl: TaskTemplate = {
				id: `tpl-${++idSeq}`,
				tenant_id: tenantId,
				board_id: boardId,
				name: data.name.trim(),
				items: data.items.map((item) => ({ ...item }))
			};
			templates.push(tpl);
			return { ...tpl, items: tpl.items.map((item) => ({ ...item })) };
		},

		async updateTemplate(_tenantId, boardId, templateId, data: SaveTaskTemplateRequest) {
			requireAdmin();
			if (data.items.length === 0) throw new HttpError('Invalid task request', 400);
			const tpl = templates.find((t) => t.board_id === boardId && t.id === templateId);
			if (!tpl) throw new HttpError('Record not found', 404);
			tpl.name = data.name.trim();
			tpl.items = data.items.map((item) => ({ ...item }));
			return { ...tpl, items: tpl.items.map((item) => ({ ...item })) };
		},

		async applyTemplate(_tenantId, matterId, templateId) {
			requireWriteTask(matterId);
			const matter = requireMatterAccess(matterId);
			const tpl = templates.find((t) => t.id === templateId);
			if (!tpl) throw new HttpError('Record not found', 404);
			const created: MatterTask[] = [];
			for (const item of tpl.items) {
				const now = new Date().toISOString();
				const task: MatterTask = {
					id: `task-${++idSeq}`,
					tenant_id: tenantId,
					contact_id: matter.contact_id,
					matter_id: matter.id,
					board_id: tpl.board_id,
					column_id: item.column_id,
					title: item.title,
					description: item.description,
					assignee_user_id: null,
					due_date: null,
					created_by: currentUser.id,
					created_at: now,
					updated_at: now
				};
				tasks.push(task);
				const col = columns.find((c) => c.id === task.column_id);
				historyByTask.set(task.id, [
					{
						id: ++eventSeq,
						field: 'creation',
						actor_user_id: currentUser.id,
						occurred_at: now,
						old_value: null,
						new_value: { column: col ? { ...col } : { id: task.column_id }, assignee_user_id: null, due_date: null }
					}
				]);
				created.push({ ...task });
			}
			return created;
		},

		async listTasks(_tenantId, filter) {
			return filterTasks(tasks, filter);
		},

		async listMatterTasks(_tenantId, matterId, filter) {
			return filterTasks(tasks, { ...filter, matter_id: matterId });
		},

		async listDeadlines(_tenantId, period: DeadlinePeriod, filter) {
			return filterTasks(deadlineCandidates(period), { ...filter, assignee: currentUser.id });
		},

		async listCompletedTasksForUser(_tenantId, userId, completedColIds, filter) {
			const candidate = tasks.filter(
				(t) =>
					!revokedMatterIds.has(t.matter_id) &&
					t.assignee_user_id === userId &&
					completedColIds.has(t.column_id)
			);
			return fetchAllTaskPages(
				(page) => Promise.resolve(filterTasks(candidate, { ...filter, ...page, assignee: userId })),
				filter ?? {}
			);
		},

		async getTask(_tenantId, taskId, matterId) {
			const task = tasks.find((t) => t.id === taskId && (!matterId || t.matter_id === matterId));
			if (!task || revokedMatterIds.has(task.matter_id)) {
				throw new HttpError('Record not found', 404);
			}
			return { ...task };
		},

		async createTask(_tenantId, matterId, data: CreateTaskRequest) {
			requireWriteTask(matterId);
			const matter = requireMatterAccess(matterId);
			const col = columns.find((c) => c.board_id === data.board_id && c.id === data.column_id);
			if (!col) throw new HttpError('Record not found', 404);
			const now = new Date().toISOString();
			const task: MatterTask = {
				id: `task-${++idSeq}`,
				tenant_id: tenantId,
				contact_id: matter.contact_id,
				matter_id: matter.id,
				board_id: data.board_id,
				column_id: data.column_id,
				title: data.title.trim(),
				whole_matter: data.whole_matter ?? false,
				description: data.description.trim(),
				assignee_user_id: data.assignee_user_id ?? null,
				due_date: data.due_date ?? null,
				created_by: currentUser.id,
				created_at: now,
				updated_at: now
			};
			tasks.push(task);
			historyByTask.set(task.id, [
				{
					id: ++eventSeq,
					field: 'creation',
					actor_user_id: currentUser.id,
					occurred_at: now,
					old_value: null,
					new_value: {
						column: { ...col },
						assignee_user_id: task.assignee_user_id,
						due_date: task.due_date
					}
				}
			]);
			return { ...task };
		},

		async patchTask(_tenantId, taskId, data: PatchTaskRequest, matterId) {
			const task = tasks.find((t) => t.id === taskId && (!matterId || t.matter_id === matterId));
			if (!task || revokedMatterIds.has(task.matter_id)) {
				throw new HttpError('Record not found', 404);
			}
			if (deferredPatchGate) {
				const gate = deferredPatchGate;
				deferredPatchGate = null;
				await gate;
			}
			requireWriteTask(task.matter_id);

			if (data.column_id !== undefined && data.column_id !== task.column_id && nextMoveError) {
				const err = nextMoveError;
				nextMoveError = null;
				throw new HttpError(err.message, err.status);
			}

			const events = historyByTask.get(task.id) ?? [];
			const now = new Date().toISOString();

			if (data.high_priority !== undefined) task.high_priority = data.high_priority;
			if (data.whole_matter !== undefined) task.whole_matter = data.whole_matter;
			if (data.title !== undefined) task.title = data.title.trim();
			if (data.description !== undefined) task.description = data.description;
			if (data.column_id !== undefined && data.column_id !== task.column_id) {
				const prevCol = columns.find((c) => c.board_id === task.board_id && c.id === task.column_id);
				const nextCol = columns.find((c) => c.board_id === task.board_id && c.id === data.column_id);
				if (!nextCol) throw new HttpError('Record not found', 404);
				events.push({
					id: ++eventSeq,
					field: 'column',
					actor_user_id: currentUser.id,
					occurred_at: now,
					old_value: prevCol ? { ...prevCol } : { id: task.column_id },
					new_value: { ...nextCol }
				});
				task.column_id = data.column_id;
			}
			if (data.assignee_user_id !== undefined && data.assignee_user_id !== task.assignee_user_id) {
				events.push({
					id: ++eventSeq,
					field: 'assignee',
					actor_user_id: currentUser.id,
					occurred_at: now,
					old_value: task.assignee_user_id,
					new_value: data.assignee_user_id
				});
				task.assignee_user_id = data.assignee_user_id;
			}
			if (data.due_date !== undefined && data.due_date !== task.due_date) {
				events.push({
					id: ++eventSeq,
					field: 'due_date',
					actor_user_id: currentUser.id,
					occurred_at: now,
					old_value: task.due_date,
					new_value: data.due_date
				});
				task.due_date = data.due_date;
			}
			task.updated_at = now;
			historyByTask.set(task.id, events);
			return { ...task };
		},

		async setTaskPin(_tenantId, id, pinned) {
			const task = tasks.find((item) => item.id === id);
			if (!task) throw new Error('Task unavailable');
			task.pinned = pinned;
		},
		async getTaskReview() { return { drafts: [], decisions: [], can_review: false }; },
		async submitTaskDraft() { throw new Error('Provide a draft fixture for this test'); },
		async decideTaskReview() { throw new Error('Provide a decision fixture for this test'); },
		async getTaskHistory(_tenantId, taskId) {
			const task = tasks.find((t) => t.id === taskId);
			if (!task || revokedMatterIds.has(task.matter_id)) {
				throw new HttpError('Record not found', 404);
			}
			return [...(historyByTask.get(taskId) ?? [])];
		}
	};
}
