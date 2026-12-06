import type { ColumnConfig } from '@svar-ui/svelte-kanban';
import type { MatterTask, TaskBoard, TaskColumn, TaskListFilter } from '#lib/api.ts';
import * as m from '#lib/paraglide/messages.js';
import type { AccessibleMatterOption, WorkflowContext } from './gateway';
import type { CardMark } from './TaskCardFooter.svelte';
import type { WorkflowKanbanCard } from './BoardCardContent.svelte';

// Pure derivations for WorkflowBoard. No state, no gateway calls.

export function sortBoards(list: TaskBoard[]): TaskBoard[] {
	return [...list].sort((a, b) => a.name.localeCompare(b.name) || a.id.localeCompare(b.id));
}

export function sortColumns(list: TaskColumn[]): TaskColumn[] {
	return [...list].sort((a, b) => a.position - b.position || a.id.localeCompare(b.id));
}

export function buildMatterMap(
	matters: AccessibleMatterOption[] | undefined,
	extraMatters: AccessibleMatterOption[]
): Map<string, AccessibleMatterOption> {
	const map = new Map<string, AccessibleMatterOption>();
	for (const mItem of matters ?? []) map.set(mItem.id, mItem);
	for (const mItem of extraMatters) {
		if (!map.has(mItem.id)) map.set(mItem.id, mItem);
	}
	return map;
}

export function buildAssigneeLabels(context: WorkflowContext | null): Map<string, string> {
	const map = new Map<string, string>();
	if (context?.currentUser) {
		map.set(context.currentUser.id, context.currentUser.name || context.currentUser.email);
	}
	for (const member of context?.assignees ?? []) {
		map.set(member.user_id, member.label);
	}
	return map;
}

export function formatAssignee(userId: string | null, labels: Map<string, string>): string {
	if (!userId) return m.workflows_unassigned();
	return labels.get(userId) ?? `Member (${userId.slice(0, 8)})`;
}

export function formatMatterContext(
	matterId: string,
	matterMap: Map<string, AccessibleMatterOption>,
	singularLabel: string
): string {
	const item = matterMap.get(matterId);
	if (!item) return `${singularLabel} ${matterId.slice(0, 8)}`;
	return item.client_name ? `${item.client_name} · ${item.name}` : item.name;
}

export function buildSvarColumns(columns: TaskColumn[], canCreateInLane: boolean): ColumnConfig[] {
	return columns.map((col) => ({
		id: col.id,
		label: col.handoff?.handler_name ? col.name + ' → ' + col.handoff.handler_name : col.name,
		addCard: canCreateInLane,
		menu: false,
		summaries: [
			{
				id: 'count',
				calculate: (cards) => cards.length,
				format: (value: number) => String(value)
			}
		]
	}));
}

interface SvarCardInput {
	tasks: MatterTask[];
	columnMap: Map<string, TaskColumn>;
	matterMap: Map<string, AccessibleMatterOption>;
	pendingReviewIds: Set<string>;
	canEditTasks: boolean;
	today: string;
	applyMark: (task: MatterTask, field: CardMark, value: boolean) => Promise<void>;
	cardFooter: WorkflowKanbanCard['cardFooter'];
	formatAssignee: (userId: string | null) => string;
	formatMatterContext: (matterId: string) => string;
}

export function buildSvarCards(input: SvarCardInput): WorkflowKanbanCard[] {
	return input.tasks.map((task) => {
		const col = input.columnMap.get(task.column_id);
		const isCompleted = Boolean(col?.completed);
		const matter = input.matterMap.get(task.matter_id);
		const matterName = matter?.name ?? input.formatMatterContext(task.matter_id);
		const clientName = matter?.client_name;
		return {
			id: task.id,
			label: [task.title, matter?.reference, matterName, clientName].filter(Boolean).join(' · '),
			column: task.column_id,
			cardFooter: input.cardFooter,
			canFlag: input.canEditTasks,
			applyMark: input.applyMark,
			today: input.today,
			reference: matter?.reference,
			task,
			matterName,
			assigneeLabel: input.formatAssignee(task.assignee_user_id),
			isCompleted,
			inReview: input.pendingReviewIds.has(task.id)
		};
	});
}

export interface ListGroup {
	id: string;
	name: string;
	tasks: MatterTask[];
}

export function buildListGroups(
	crossBoardQueue: boolean,
	columns: TaskColumn[],
	tasks: MatterTask[],
	filterColumnId: string,
	canCreateInLane: boolean
): ListGroup[] {
	if (crossBoardQueue) return [{ id: 'queue', name: '', tasks }];
	return columns
		.filter((column) => !filterColumnId || column.id === filterColumnId)
		.map((column) => ({
			id: column.id,
			name: column.name,
			tasks: tasks.filter((task) => task.column_id === column.id)
		}))
		.filter((group) => group.tasks.length || canCreateInLane);
}

export interface TaskFilterInput {
	crossBoardQueue: boolean;
	boardId: string;
	filterReview: string;
	filterColumnId: string;
	filterAssignee: string;
	filterDueAfter: string;
	filterDueBefore: string;
}

export function buildTaskListFilter(input: TaskFilterInput): TaskListFilter {
	return {
		board_id: input.crossBoardQueue ? undefined : input.boardId,
		needs_my_review: input.filterReview === 'mine' || undefined,
		pending_review: input.crossBoardQueue || undefined,
		column_id: input.crossBoardQueue ? undefined : input.filterColumnId || undefined,
		assignee: input.filterAssignee || undefined,
		due_after: input.filterDueAfter || undefined,
		due_before: input.filterDueBefore || undefined,
		limit: 200
	};
}

/** Column one step left/right of the task's column, or null when there is none. */
export function adjacentColumnId(columns: TaskColumn[], task: MatterTask, step: 1 | -1): string | null {
	const idx = columns.findIndex((c) => c.id === task.column_id);
	if (idx === -1) return null;
	const nextIdx = idx + step;
	if (nextIdx < 0 || nextIdx >= columns.length) return null;
	return columns[nextIdx].id;
}

/** Resolves the SVAR card element under a DOM event target to its task id. */
export function cardIdFromElement(target: EventTarget | null): { cardEl: HTMLElement; taskId: string } | null {
	if (!(target instanceof Element)) return null;
	const cardEl = target.closest('.wx-card[data-id]');
	if (!(cardEl instanceof HTMLElement)) return null;
	const raw = cardEl.getAttribute('data-id');
	if (!raw) return null;
	return { cardEl, taskId: raw.startsWith(':') ? raw.slice(1) : raw };
}
