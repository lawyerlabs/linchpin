<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { Kanban, type ColumnConfig, type KanbanInstanceApi } from '@svar-ui/svelte-kanban';
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import Columns3 from '@lucide/svelte/icons/columns-3';
	import Layers from '@lucide/svelte/icons/layers';
	import Plus from '@lucide/svelte/icons/plus';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import type {
		CreateTaskRequest,
		MatterTask,
		PatchTaskRequest,
		SaveTaskColumnRequest,
		SaveTaskTemplateRequest,
		TaskBoard,
		TaskColumn,
		TaskEvent,
		TaskListFilter,
		TaskPage,
		TaskTemplate
	} from '#lib/api.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import SvarRoot from '#lib/components/svar/SvarRoot.svelte';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Card from '#lib/components/ui/card/index.ts';
	import * as Empty from '#lib/components/ui/empty/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import { Skeleton } from '#lib/components/ui/skeleton/index.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import TaskCardBody from './TaskCardBody.svelte';
	import { can } from '#lib/utils/permissions.ts';
	import { HttpError } from '#lib/errors.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import * as m from '#lib/paraglide/messages.js';
	import BoardAdminDialogs from './BoardAdminDialogs.svelte';
	import TaskCardFooter, { type CardMark } from './TaskCardFooter.svelte';
	import * as Tooltip from '#lib/components/ui/tooltip/index.ts';
	import BoardCardContent, { type WorkflowKanbanCard } from './BoardCardContent.svelte';
	import BoardTaskDialogs from './BoardTaskDialogs.svelte';
	import {
		apiWorkflowGateway,
		fetchAllTaskPages,
		type AccessibleMatterOption,
		type WorkflowContext,
		type WorkflowGateway
	} from './gateway';
	import { getMatterLabels, todayInTimezone } from './labels';
	import TaskDetailSheet from './TaskDetailSheet.svelte';
	import {
		adjacentColumnId,
		buildAssigneeLabels,
		buildListGroups,
		buildMatterMap,
		buildSvarCards,
		buildSvarColumns,
		buildTaskListFilter,
		cardIdFromElement,
		formatAssignee as formatAssigneeFor,
		formatMatterContext as formatMatterContextFor,
		sortBoards,
		sortColumns
	} from './boardModel';

	export interface WorkflowFilterState {
		boardId: string;
		matterId: string;
		columnId: string;
		assignee: string;
		dueAfter: string;
		dueBefore: string;
		taskId: string;
		review: string;
	}

	let {
		tenantId,
		matterId = '',
		initialBoardId = '',
		initialMatterId = '',
		initialColumnId = '',
		initialAssignee = '',
		initialDueAfter = '',
		initialDueBefore = '',
		initialTaskId = '',
		initialReview = '',
		createRequested = false,
		onConsumeCreate,
		onReturnToOrigin,
		deadlinesHref = '',
		gateway = apiWorkflowGateway,
		onStateChange,
		refreshing = $bindable(false)
	}: {
		tenantId: string | null;
		matterId?: string;
		initialBoardId?: string;
		initialMatterId?: string;
		initialColumnId?: string;
		initialAssignee?: string;
		initialDueAfter?: string;
		initialDueBefore?: string;
		initialTaskId?: string;
		initialReview?: string;
		createRequested?: boolean;
		onConsumeCreate?: () => void;
		onReturnToOrigin?: (taskId: string) => boolean;
		deadlinesHref?: string;
		gateway?: WorkflowGateway;
		onStateChange?: (state: WorkflowFilterState) => void;
		/** Bindable so the route's header Refresh button can show progress. */
		refreshing?: boolean;
	} = $props();

	let loading = $state(true);
	let loadError = $state('');
	let actionError = $state('');

	let context = $state<WorkflowContext | null>(null);
	let boards = $state<TaskBoard[]>([]);
	let columns = $state<TaskColumn[]>([]);
	let templates = $state<TaskTemplate[]>([]);
	let tasksPage = $state<TaskPage>({ items: [], total: 0, limit: 200, offset: 0 });
	let extraMatters = $state<AccessibleMatterOption[]>([]);

	// Filters synced with backend query parameters (seeded once from initial* props)
	let selectedBoardId = $state(untrack(() => initialBoardId));
	let filterMatterId = $state(untrack(() => matterId || initialMatterId));
	let filterColumnId = $state(untrack(() => initialColumnId));
	let filterAssignee = $state(untrack(() => initialAssignee));
	let filterReview = $state(untrack(() => initialReview));
	let detailColumns = $state<TaskColumn[]>([]);
	let filterDueAfter = $state(untrack(() => initialDueAfter));
	let filterDueBefore = $state(untrack(() => initialDueBefore));

	// View & responsive mode
	let viewMode = $state<'board' | 'list'>('board');
	let filtersOpen = $state(false);

	// Detail sheet state
	let selectedTaskId = $state(untrack(() => initialTaskId));
	let selectedTask = $state<MatterTask | null>(null);
	const pendingMoveTaskIds = new Set<string>();
	// Tasks whose current draft awaits a decision. The API rejects ordinary moves for them,
	// so the board blocks the move up front and points to the review panel instead.
	let pendingReviewIds = $state<Set<string>>(new Set());
	let detailOpen = $state(false);
	let detailSaving = $state(false);
	let detailError = $state('');
	let taskHistory = $state<TaskEvent[]>([]);
	let historyLoading = $state(false);
	let historyError = $state('');

	// Dialog state
	let taskColumnId = $state('');
	let showCreateTask = $state(false);
	let showApplyTemplate = $state(false);
	let showNewBoard = $state(false);
	let showManageColumns = $state(false);
	let showManageTemplates = $state(false);

	let kanbanApi: KanbanInstanceApi | null = null;
	let boardContainer = $state<HTMLElement | null>(null);
	let canScrollRight = $state(false);

	function checkScrollRight() {
		const el = boardContainer?.querySelector<HTMLElement>('.wx-scroll');
		canScrollRight = !!el && el.scrollWidth > el.clientWidth + el.scrollLeft + 1;
	}
	let lastFocusedTrigger: HTMLElement | null = null;
	let loadGeneration = 0;

	let effectiveMatterId = $derived(matterId || filterMatterId);
	let effectiveRole = $derived(context?.role ?? $tenantRole);
	let canEditTasks = $derived(Boolean(context) && can(effectiveRole, 'tasks'));
	let canManageBoards = $derived(Boolean(context) && can(effectiveRole, 'task_boards'));
	let matterLabels = $derived(getMatterLabels(context?.tenant));
	let today = $derived(todayInTimezone(context?.tenant?.settings?.timezone));
	let crossBoardQueue = $derived(filterReview === 'pending');
	let effectiveView = $derived<'board' | 'list'>(crossBoardQueue ? 'list' : viewMode);

	let activeBoard = $derived(boards.find((b) => b.id === selectedBoardId) ?? null);
	let matterMap = $derived(buildMatterMap(context?.matters, extraMatters));

	let assigneeLabels = $derived(buildAssigneeLabels(context));

	let columnMap = $derived(new Map(columns.map((c) => [c.id, c])));

	function formatAssignee(userId: string | null): string {
		return formatAssigneeFor(userId, assigneeLabels);
	}

	function formatMatterContext(matterIdValue: string): string {
		return formatMatterContextFor(matterIdValue, matterMap, matterLabels.singular);
	}

	let canCreateInLane = $derived(canEditTasks && !crossBoardQueue && Boolean(context?.matters.length));

	function openLaneTask(columnId: string) {
		if (!canCreateInLane || !columnMap.has(columnId)) return;
		taskColumnId = columnId;
		showCreateTask = true;
	}

	let svarColumns = $derived<ColumnConfig[]>(buildSvarColumns(columns, canCreateInLane));

	async function applyMark(task: MatterTask, field: CardMark, value: boolean) {
		const tenant = tenantId;
		if (!tenant) return;
		if (field === 'pinned') await gateway.setTaskPin(tenant, task.id, value);
		else await gateway.patchTask(tenant, task.id, { high_priority: value }, task.matter_id);
		if (tenant !== tenantId) return;
		tasksPage = { ...tasksPage, items: tasksPage.items.map((item) => item.id === task.id ? { ...item, [field]: value } : item) };
		if (selectedTask?.id === task.id) selectedTask = { ...selectedTask, [field]: value };
	}

	let svarCards = $derived<WorkflowKanbanCard[]>(
		buildSvarCards({
			tasks: tasksPage.items,
			columnMap,
			matterMap,
			pendingReviewIds,
			canEditTasks,
			today,
			applyMark,
			cardFooter: TaskCardFooter,
			formatAssignee,
			formatMatterContext
		})
	);

	let listGroups = $derived(
		buildListGroups(crossBoardQueue, columns, tasksPage.items, filterColumnId, canCreateInLane)
	);

	let appliedFilters = $derived([
		{ value: !matterId && filterMatterId, label: matterMap.get(filterMatterId)?.name ?? filterMatterId, clear: () => filterMatterId = '' },
		{ value: !crossBoardQueue && filterColumnId, label: columnMap.get(filterColumnId)?.name ?? filterColumnId, clear: () => filterColumnId = '' },
		{ value: filterAssignee, label: formatAssignee(filterAssignee), clear: () => filterAssignee = '' },
		{ value: filterDueAfter, label: m.workflows_dueAfterLabel() + ' ' + filterDueAfter, clear: () => filterDueAfter = '' },
		{ value: filterDueBefore, label: m.workflows_dueBeforeLabel() + ' ' + filterDueBefore, clear: () => filterDueBefore = '' },
		{ value: filterReview === 'mine', label: m.review_mine(), clear: () => filterReview = '' }
	].filter((filter) => filter.value));

	function changeQueue(pending: boolean) {
		filterReview = pending ? 'pending' : '';
		filterColumnId = '';
		tasksPage = { ...tasksPage, items: [], total: 0 };
		void reloadTasksOnly();
	}

	function emitStateChange() {
		onStateChange?.({
			boardId: selectedBoardId,
			matterId: filterMatterId,
			columnId: filterColumnId,
			assignee: filterAssignee,
			dueAfter: filterDueAfter,
			dueBefore: filterDueBefore,
			review: filterReview,
			taskId: selectedTaskId
		});
	}

	function clearDetailPanel() {
		detailOpen = false;
		selectedTask = null;
		selectedTaskId = '';
		taskHistory = [];
		detailColumns = [];
		historyError = '';
		detailError = '';
		emitStateChange();
	}

	async function loadTaskHistory(id: string) {
		if (!tenantId) return;
		historyLoading = true;
		historyError = '';
		try {
			const [events, taskColumns] = await Promise.all([
				gateway.getTaskHistory(tenantId, id),
				selectedTask && selectedTask.board_id !== selectedBoardId
					? gateway.listColumns(tenantId, selectedTask.board_id) : Promise.resolve(columns)
			]);
			if (selectedTaskId !== id) return;
			taskHistory = events;
			detailColumns = taskColumns;
		} catch (err) {
			if (selectedTaskId !== id) return;
			historyError = parseApiError(err);
			taskHistory = [];
		} finally {
			if (selectedTaskId === id) historyLoading = false;
		}
	}

	async function openTask(task: MatterTask, trigger?: HTMLElement | null) {
		lastFocusedTrigger = trigger ?? (document.activeElement instanceof HTMLElement ? document.activeElement : null);
		detailColumns = task.board_id === selectedBoardId ? columns : [];
		taskHistory = [];
		selectedTask = task;
		selectedTaskId = task.id;
		detailError = '';
		detailOpen = true;
		emitStateChange();
		await loadTaskHistory(task.id);
	}

	function openTaskById(taskId: string, trigger?: HTMLElement | null) {
		const task = tasksPage.items.find((t) => t.id === taskId);
		if (task) {
			void openTask(task, trigger);
		}
	}

	async function fetchTasksForBoard(activeTenantId: string, boardId: string, known: AccessibleMatterOption[]) {
		const filter = buildTaskListFilter({
			crossBoardQueue,
			boardId,
			filterReview,
			filterColumnId,
			filterAssignee,
			filterDueAfter,
			filterDueBefore
		});

		const scopedMatterId = effectiveMatterId;
		const getPage = (query: TaskListFilter) => scopedMatterId
			? gateway.listMatterTasks(activeTenantId, scopedMatterId, query)
			: gateway.listTasks(activeTenantId, query);
		const [pageResult, pendingPage] = await Promise.all([
			fetchAllTaskPages(getPage, filter),
			// The review queue already lists only pending tasks; otherwise ask for this board's pending set.
			crossBoardQueue ? null : fetchAllTaskPages(getPage, { board_id: boardId, pending_review: true, limit: 200 })
		]);
		const pendingIds = new Set((pendingPage ?? pageResult).items.map((t) => t.id));
		const knownMap = new Map(known.map((mItem) => [mItem.id, mItem]));
		const missing = await gateway.resolveMissingMatters(activeTenantId, pageResult.items, knownMap);
		return { page: pageResult, missing, pendingIds };
	}

	async function syncSelectedTaskAfterRefresh(activeTenantId: string, generation: number) {
		const id = selectedTaskId;
		if (!id) return;
		const inList = tasksPage.items.find((t) => t.id === id);
		if (inList) {
			selectedTask = inList;
			detailOpen = true;
			await loadTaskHistory(inList.id);
			return;
		}
		try {
			const fetched = await gateway.getTask(activeTenantId, id, effectiveMatterId || undefined);
			if (generation !== loadGeneration || selectedTaskId !== id) return;
			selectedTask = fetched;
			detailOpen = true;
			await loadTaskHistory(fetched.id);
		} catch {
			if (generation !== loadGeneration || selectedTaskId !== id) return;
			clearDetailPanel();
		}
	}

	function clearDeniedScope(err: unknown) {
		if (err instanceof HttpError && (err.status === 403 || err.status === 404)) {
			tasksPage = { items: [], total: 0, limit: 200, offset: 0 };
			extraMatters = [];
			context = null;
			boards = [];
			columns = [];
			templates = [];
			clearDetailPanel();
		}
	}

	async function loadWorkspace(isRefresh = false) {
		if (!tenantId) {
			loading = false;
			context = null;
			boards = [];
			columns = [];
			templates = [];
			tasksPage = { items: [], total: 0, limit: 200, offset: 0 };
			return;
		}

		const generation = ++loadGeneration;
		if (isRefresh) refreshing = true;
		else loading = true;
		loadError = '';
		actionError = '';

		try {
			const [ctx, loadedBoards] = await Promise.all([
				gateway.loadContext(tenantId),
				gateway.listBoards(tenantId)
			]);
			if (generation !== loadGeneration) return;

			context = ctx;
			boards = sortBoards(loadedBoards);

			if (selectedTaskId && !selectedTask) {
				const taskId = selectedTaskId;
				try {
					const linked = await gateway.getTask(tenantId, taskId, effectiveMatterId || undefined);
					if (generation !== loadGeneration || selectedTaskId !== taskId) return;
					if (boards.some((board) => board.id === linked.board_id)) {
						if (!crossBoardQueue || !boards.some((board) => board.id === selectedBoardId)) {
							selectedBoardId = linked.board_id;
						}
						selectedTask = linked;
						detailOpen = true;
					} else clearDetailPanel();
				} catch {
					if (generation !== loadGeneration || selectedTaskId !== taskId) return;
					clearDetailPanel();
				}
			}

			const nextBoardId =
				selectedBoardId && boards.some((b) => b.id === selectedBoardId)
					? selectedBoardId
					: (boards[0]?.id ?? '');
			selectedBoardId = nextBoardId;

			if (!nextBoardId) {
				columns = [];
				templates = [];
				tasksPage = { items: [], total: 0, limit: 200, offset: 0 };
				if (selectedTaskId) clearDetailPanel();
				emitStateChange();
				return;
			}

			const [loadedColumns, loadedTemplates] = await Promise.all([
				gateway.listColumns(tenantId, nextBoardId),
				gateway.listTemplates(tenantId, nextBoardId)
			]);
			if (generation !== loadGeneration) return;

			columns = sortColumns(loadedColumns);
			templates = loadedTemplates;
			if (filterColumnId && !columns.some((c) => c.id === filterColumnId)) {
				filterColumnId = '';
			}

			const result = await fetchTasksForBoard(tenantId, nextBoardId, ctx.matters);
			if (generation !== loadGeneration) return;
			tasksPage = result.page;
			extraMatters = result.missing;
			pendingReviewIds = result.pendingIds;

			await syncSelectedTaskAfterRefresh(tenantId, generation);
			emitStateChange();
		} catch (err) {
			if (generation !== loadGeneration) return;
			clearDeniedScope(err);
			loadError = parseApiError(err);
		} finally {
			if (generation === loadGeneration) {
				loading = false;
				refreshing = false;
			}
		}
	}

	async function reloadBoardOnly() {
		if (!tenantId || !selectedBoardId || !context) return;
		const generation = ++loadGeneration;
		refreshing = true;
		loadError = '';
		actionError = '';
		try {
			const [loadedColumns, loadedTemplates] = await Promise.all([
				gateway.listColumns(tenantId, selectedBoardId),
				gateway.listTemplates(tenantId, selectedBoardId)
			]);
			if (generation !== loadGeneration) return;
			columns = sortColumns(loadedColumns);
			templates = loadedTemplates;
			if (filterColumnId && !columns.some((c) => c.id === filterColumnId)) {
				filterColumnId = '';
			}
			const result = await fetchTasksForBoard(tenantId, selectedBoardId, context.matters);
			if (generation !== loadGeneration) return;
			tasksPage = result.page;
			extraMatters = result.missing;
			pendingReviewIds = result.pendingIds;
			await syncSelectedTaskAfterRefresh(tenantId, generation);
			emitStateChange();
		} catch (err) {
			if (generation !== loadGeneration) return;
			clearDeniedScope(err);
			loadError = parseApiError(err);
		} finally {
			if (generation === loadGeneration) refreshing = false;
		}
	}

	async function reloadTasksOnly() {
		if (!tenantId || !selectedBoardId || !context) return;
		const generation = ++loadGeneration;
		refreshing = true;
		actionError = '';
		try {
			const result = await fetchTasksForBoard(tenantId, selectedBoardId, context.matters);
			if (generation !== loadGeneration) return;
			tasksPage = result.page;
			extraMatters = result.missing;
			pendingReviewIds = result.pendingIds;
			await syncSelectedTaskAfterRefresh(tenantId, generation);
			emitStateChange();
		} catch (err) {
			if (generation !== loadGeneration) return;
			clearDeniedScope(err);
			actionError = parseApiError(err);
		} finally {
			if (generation === loadGeneration) refreshing = false;
		}
	}

	async function performMove(task: MatterTask, targetColumnId: string): Promise<boolean> {
		if (!tenantId || !canEditTasks || detailSaving || task.column_id === targetColumnId) return false;
		if (pendingReviewIds.has(task.id)) {
			actionError = m.workflows_moveBlockedByReview();
			if (selectedTask?.id === task.id) detailError = actionError;
			// A drag has already moved the card visually; re-render so it returns to its column.
			tasksPage = { ...tasksPage, items: [...tasksPage.items] };
			return false;
		}
		// One move in flight per task: a stale response must not overwrite a newer column.
		if (pendingMoveTaskIds.has(task.id)) return false;
		pendingMoveTaskIds.add(task.id);

		const generation = loadGeneration;
		const previousColumnId = task.column_id;
		actionError = '';
		detailError = '';
		detailSaving = true;

		// Optimistically display the card in the target column, then confirm or roll back on error.
		tasksPage = {
			...tasksPage,
			items: tasksPage.items.map((t) => (t.id === task.id ? { ...t, column_id: targetColumnId } : t))
		};
		if (selectedTask?.id === task.id) {
			selectedTask = { ...selectedTask, column_id: targetColumnId };
		}

		try {
			const updated = await gateway.patchTask(
				tenantId,
				task.id,
				{ column_id: targetColumnId },
				effectiveMatterId || undefined
			);
			if (generation !== loadGeneration) return true;
			tasksPage = {
				...tasksPage,
				items: tasksPage.items.map((t) => (t.id === updated.id ? updated : t))
			};
			if (selectedTask?.id === updated.id) {
				selectedTask = updated;
				await loadTaskHistory(updated.id);
			}
			return true;
		} catch (err) {
			if (generation !== loadGeneration) return false;
			const msg = parseApiError(err);
			actionError = msg;
			if (selectedTask?.id === task.id) {
				detailError = msg;
				selectedTask = { ...selectedTask, column_id: previousColumnId };
			}
			tasksPage = {
				...tasksPage,
				items: tasksPage.items.map((t) => (t.id === task.id ? { ...t, column_id: previousColumnId } : t))
			};
			return false;
		} finally {
			pendingMoveTaskIds.delete(task.id);
			detailSaving = false;
		}
	}

	function handleKanbanMove(ev: { id?: string | number; column?: string | number }) {
		const taskId = ev.id != null ? String(ev.id) : '';
		const nextCol = ev.column != null ? String(ev.column) : '';
		if (!taskId || !nextCol) return;
		const current = tasksPage.items.find((t) => t.id === taskId);
		if (!current || current.column_id === nextCol) return;
		if (!canEditTasks) {
			tasksPage = { ...tasksPage, items: [...tasksPage.items] };
			return;
		}
		void performMove(current, nextCol);
	}

	function handleKanbanSelect(ev: { id?: string | number | null }) {
		if (ev.id == null) return;
		const id = String(ev.id);
		openTaskById(id, boardContainer?.querySelector<HTMLElement>(`.wx-card[data-id=":${CSS.escape(id)}"]`));
	}

	function handleBoardClick(event: MouseEvent) {
		if (canEditTasks) return; // SVAR select-card handles clickable writers; viewers need explicit delegation.
		const hit = cardIdFromElement(event.target);
		if (!hit) return;
		openTaskById(hit.taskId, hit.cardEl);
	}

	async function handleBoardKeydown(event: KeyboardEvent) {
		if (event.target === boardContainer && (event.key === 'ArrowLeft' || event.key === 'ArrowRight')) {
			const scroller = boardContainer?.querySelector<HTMLElement>('.wx-scroll');
			if (scroller) {
				event.preventDefault();
				scroller.scrollBy({ left: scroller.clientWidth * (event.key === 'ArrowRight' ? 1 : -1) });
			}
			return;
		}
		const hit = cardIdFromElement(event.target);
		if (!hit) return;
		const task = tasksPage.items.find((t) => t.id === hit.taskId);
		if (!task) return;

		if (!canEditTasks && (event.key === 'Enter' || event.key === ' ')) {
			event.preventDefault();
			openTaskById(task.id, hit.cardEl);
			return;
		}

		if (canEditTasks && event.altKey && (event.key === 'ArrowRight' || event.key === 'ArrowLeft')) {
			event.preventDefault();
			const nextColumnId = adjacentColumnId(columns, task, event.key === 'ArrowRight' ? 1 : -1);
			if (!nextColumnId) return;
			await performMove(task, nextColumnId);
			await tick();
			boardContainer?.querySelector<HTMLElement>(`.wx-card[data-id=":${task.id}"]`)?.focus();
		}
	}

	async function handleSaveTask(taskId: string, patch: PatchTaskRequest) {
		if (!tenantId || !canEditTasks || detailSaving) return;
		const generation = loadGeneration;
		detailSaving = true;
		detailError = '';
		actionError = '';
		try {
			const updated = await gateway.patchTask(tenantId, taskId, patch, effectiveMatterId || undefined);
			if (generation !== loadGeneration) return;
			tasksPage = {
				...tasksPage,
				items: tasksPage.items.map((t) => (t.id === updated.id ? updated : t))
			};
			if (selectedTaskId === updated.id) {
				selectedTask = updated;
				await loadTaskHistory(updated.id);
			}
		} catch (err) {
			if (generation === loadGeneration && selectedTaskId === taskId) detailError = parseApiError(err);
		} finally {
			detailSaving = false;
		}
	}

	async function handleCreateTask(targetMatterId: string, data: CreateTaskRequest) {
		if (!tenantId) return;
		await gateway.createTask(tenantId, targetMatterId, data);
		await reloadTasksOnly();
	}

	async function handleApplyTemplate(targetMatterId: string, templateId: string) {
		if (!tenantId) return;
		await gateway.applyTemplate(tenantId, targetMatterId, templateId);
		await reloadTasksOnly();
	}

	async function handleCreateBoard(name: string) {
		if (!tenantId) return;
		const board = await gateway.createBoard(tenantId, name);
		selectedBoardId = board.id;
		await loadWorkspace(true);
	}

	async function handleCreateColumn(data: SaveTaskColumnRequest) {
		if (!tenantId || !selectedBoardId) return;
		await gateway.createColumn(tenantId, selectedBoardId, data);
		await reloadBoardOnly();
	}

	async function handleUpdateColumn(columnId: string, data: SaveTaskColumnRequest) {
		if (!tenantId || !selectedBoardId) return;
		await gateway.updateColumn(tenantId, selectedBoardId, columnId, data);
		await reloadBoardOnly();
	}

	async function handleDeleteColumn(columnId: string) {
		if (!tenantId || !selectedBoardId) return;
		await gateway.deleteColumn(tenantId, selectedBoardId, columnId);
		await reloadBoardOnly();
	}

	async function handleCreateTemplate(data: SaveTaskTemplateRequest) {
		if (!tenantId || !selectedBoardId) return;
		await gateway.createTemplate(tenantId, selectedBoardId, data);
		await reloadBoardOnly();
	}

	async function handleUpdateTemplate(templateId: string, data: SaveTaskTemplateRequest) {
		if (!tenantId || !selectedBoardId) return;
		await gateway.updateTemplate(tenantId, selectedBoardId, templateId, data);
		await reloadBoardOnly();
	}

	function clearFilters() {
		if (!matterId) filterMatterId = '';
		filterColumnId = '';
		filterAssignee = '';
		if (!crossBoardQueue) filterReview = '';
		filterDueAfter = '';
		filterDueBefore = '';
		void reloadTasksOnly();
	}

	function handleDetailClose() {
		const trigger = lastFocusedTrigger;
		const taskId = selectedTaskId;
		if (onReturnToOrigin?.(taskId)) return;
		clearDetailPanel();
		void tick().then(() => {
			if (trigger?.isConnected && trigger !== document.body) trigger.focus();
			else {
				const card = boardContainer?.querySelector<HTMLElement>(`.wx-card[data-id=":${CSS.escape(taskId)}"]`);
				(card ?? document.getElementById('filter-board'))?.focus();
			}
		});
	}

	let handledCreate = false;
	$effect(() => {
		if (!createRequested) {
			handledCreate = false;
			return;
		}
		if (handledCreate || loading || !context) return;
		handledCreate = true;
		if (canEditTasks && selectedBoardId && columns.length && context.matters.length) {
			showCreateTask = true;
		}
		onConsumeCreate?.();
	});

	$effect(() => {
		tenantId;
		void loadWorkspace(false);
	});

	$effect(() => {
		if (!boardContainer) return;
		const observer = new ResizeObserver(checkScrollRight);
		observer.observe(boardContainer);
		// also listen on the svar inner scroller which does the actual overflow
		const scroller = boardContainer.querySelector<HTMLElement>('.wx-scroll');
		scroller?.addEventListener('scroll', checkScrollRight, { passive: true });
		checkScrollRight();
		return () => {
			observer.disconnect();
			scroller?.removeEventListener('scroll', checkScrollRight);
		};
	});

	const showReviewItem = $derived(boards.length > 0 && !crossBoardQueue);
	const showManageItems = $derived(canManageBoards && !!selectedBoardId && !crossBoardQueue);
	const showApplyItem = $derived(canEditTasks && !crossBoardQueue && columns.length > 0 && (context?.matters.length ?? 0) > 0 && templates.length > 0);
	const hasMoreItems = $derived(showReviewItem || showManageItems || showApplyItem);
	// A menu item that opens a dialog must keep focus in that dialog, not return it to the trigger.
	let menuOpenedDialog = false;
	function openFromMenu(open: () => void) {
		menuOpenedDialog = true;
		open();
	}

	/** Called by the route's PageHeader Refresh button. */
	export function triggerRefresh() { void loadWorkspace(true); }
</script>

<Tooltip.Provider>
<div class="ui-root flex min-w-0 flex-col gap-5" data-testid="workflow-board-root">
	<Card.Root>
		<Card.Header class="gap-2 p-3">
			<div class="flex min-w-0 flex-wrap items-center gap-2">
				{#if crossBoardQueue}
					<h2 class="text-base font-semibold" data-testid="queue-heading">{m.workflows_queueScope()}</h2>
				{/if}
				{#if activeBoard && !crossBoardQueue}
					<NativeSelect.Root id="filter-board" aria-label={m.workflows_boardLabel()} class="max-w-full" value={selectedBoardId}
						onchange={(e) => { selectedBoardId = e.currentTarget.value; void reloadBoardOnly(); }}>
						{#each boards as board (board.id)}<option value={board.id}>{board.name}</option>{/each}
					</NativeSelect.Root>
				{/if}
				<Badge variant="secondary" data-testid="workflow-total-count">{m.workflows_taskCount({ count: String(tasksPage.total) })}</Badge>

			</div>
			<div class="flex flex-wrap items-center gap-2">
				{#if boards.length}
					{#if crossBoardQueue}
						<Button variant="outline" onclick={() => changeQueue(false)}>{m.workflows_backBoard({ board: activeBoard?.name ?? m.workflows_title() })}</Button>
					{:else}
						<div role="group" aria-label={m.workflows_viewLabel()} class="flex">
							<Button size="sm" variant={viewMode === 'board' ? 'secondary' : 'ghost'} aria-pressed={viewMode === 'board'} onclick={() => viewMode = 'board'}>{m.workflows_viewBoard()}</Button>
							<Button size="sm" variant={viewMode === 'list' ? 'secondary' : 'ghost'} aria-pressed={viewMode === 'list'} onclick={() => viewMode = 'list'}>{m.workflows_viewList()}</Button>
						</div>
					{/if}
					<Button size="sm" variant="outline" aria-expanded={filtersOpen} onclick={() => filtersOpen = !filtersOpen}>
						{m.workflows_filters()}{appliedFilters.length ? ' (' + appliedFilters.length + ')' : ''}
					</Button>
				{/if}
				{#if canCreateInLane && selectedBoardId && columns.length}
					<!-- Desktop: visible toolbar button; mobile FAB takes over below 1024px -->
					<Button
						type="button"
						size="sm"
						class="max-lg:hidden"
						onclick={() => openLaneTask(filterColumnId || columns[0].id)}
						data-testid="new-task-btn"
					>
						<Plus class="size-4" aria-hidden="true" />
						{m.workflows_newTask()}
					</Button>
					<!-- Mobile FAB — fixed, hides when nav drawer is open -->
					<Button
						type="button"
						class="board-task-action"
						data-testid="new-task-fab"
						aria-label={m.workflows_newTask()}
						onclick={() => openLaneTask(filterColumnId || columns[0].id)}
					>
						<Plus aria-hidden="true" />
					</Button>
				{/if}

				{#if canManageBoards}
					<Button
						type="button"
						variant="outline"
						size="sm"
						onclick={() => (showNewBoard = true)}
						data-testid="new-board-btn"
					>
						<Plus class="size-4" aria-hidden="true" />
						{m.workflows_newBoard()}
					</Button>
				{/if}
				{#if hasMoreItems}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}
							<Button {...props} variant="outline" size="sm" aria-label={m.boards_moreActions()} data-testid="more-actions-btn">
								<ChevronDown class="size-4" aria-hidden="true" />
								{m.workflows_more()}
							</Button>
						{/snippet}
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" onCloseAutoFocus={(e) => { if (menuOpenedDialog) { e.preventDefault(); menuOpenedDialog = false; } }}>
						{#if showReviewItem}
							<DropdownMenu.Item onSelect={() => changeQueue(true)}>{m.boards_reviewQueue()}</DropdownMenu.Item>
						{/if}
						{#if showReviewItem && (showManageItems || showApplyItem)}<DropdownMenu.Separator />{/if}
						{#if showManageItems}
							<DropdownMenu.Item onSelect={() => openFromMenu(() => (showManageColumns = true))} data-testid="manage-columns-btn">
								<Columns3 class="size-4" aria-hidden="true" />
								{m.workflows_manageColumns()}
							</DropdownMenu.Item>
							<DropdownMenu.Item onSelect={() => openFromMenu(() => (showManageTemplates = true))} data-testid="manage-templates-btn">
								<Layers class="size-4" aria-hidden="true" />
								{m.workflows_manageTemplates()}
							</DropdownMenu.Item>
						{/if}
						{#if showApplyItem}
							<DropdownMenu.Item onSelect={() => openFromMenu(() => (showApplyTemplate = true))} data-testid="apply-template-btn">
								{m.workflows_applyTemplate()}
							</DropdownMenu.Item>
						{/if}
					</DropdownMenu.Content>
				</DropdownMenu.Root>
				{/if}
			</div>
			{#if appliedFilters.length}
				<div class="flex flex-wrap gap-1">
					{#each appliedFilters as filter}
						<Button size="sm" variant="secondary" aria-label={m.workflows_removeFilter({ label: filter.label })} onclick={() => { filter.clear(); void reloadTasksOnly(); }}>{filter.label} ×</Button>
					{/each}
				</div>
			{/if}
			{#if boards.length && filtersOpen}
				<div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4" role="search" aria-label={m.workflows_filters()} data-testid="workflow-filters">
					{#if !crossBoardQueue}
						<Field.Field>
							<Field.Label for="filter-review">{m.review_filter()}</Field.Label>
							<NativeSelect.Root id="filter-review" value={filterReview} onchange={(e) => { filterReview = e.currentTarget.value; void reloadTasksOnly(); }}>
								<option value="">{m.review_any()}</option>
								<option value="mine">{m.review_mine()}</option>
							</NativeSelect.Root>
						</Field.Field>
					{/if}
					{#if !matterId}
						<Field.Field class="min-w-48">
							<Field.Label for="filter-matter">{matterLabels.singular}</Field.Label>
							<NativeSelect.Root
								id="filter-matter"
								value={filterMatterId}
								onchange={(e) => {
									filterMatterId = e.currentTarget.value;
									void reloadTasksOnly();
								}}
							>
								<option value="">All {matterLabels.plural}</option>
								{#each context?.matters ?? [] as matter (matter.id)}
									<option value={matter.id}>
										{matter.client_name ? `${matter.client_name} · ${matter.name}` : matter.name}
									</option>
								{/each}
							</NativeSelect.Root>
						</Field.Field>
					{/if}

					{#if !crossBoardQueue}
						<Field.Field class="min-w-40">
							<Field.Label for="filter-column">{m.workflows_columnLabel()}</Field.Label>
							<NativeSelect.Root
								id="filter-column"
								value={filterColumnId}
								onchange={(e) => {
									filterColumnId = e.currentTarget.value;
									void reloadTasksOnly();
								}}
							>
								<option value="">{m.workflows_allColumns()}</option>
								{#each columns as col (col.id)}
									<option value={col.id}>{col.name}</option>
								{/each}
							</NativeSelect.Root>
						</Field.Field>
					{/if}
					{#if context?.assignees.length}
						<Field.Field class="min-w-44">
							<Field.Label for="filter-assignee">{m.workflows_assigneeLabel()}</Field.Label>
							<NativeSelect.Root
								id="filter-assignee"
								value={filterAssignee}
								onchange={(e) => {
									filterAssignee = e.currentTarget.value;
									void reloadTasksOnly();
								}}
							>
								<option value="">{m.workflows_allAssignees()}</option>
								{#each context.assignees as member (member.user_id)}
									<option value={member.user_id}>{member.label}</option>
								{/each}
							</NativeSelect.Root>
						</Field.Field>
					{/if}

					<Field.Field class="w-36">
						<Field.Label for="filter-due-after">{m.workflows_dueAfterLabel()}</Field.Label>
						<Input
							id="filter-due-after"
							type="date"
							value={filterDueAfter}
							onchange={(e) => {
								filterDueAfter = e.currentTarget.value;
								void reloadTasksOnly();
							}}
						/>
					</Field.Field>

					<Field.Field class="w-36">
						<Field.Label for="filter-due-before">{m.workflows_dueBeforeLabel()}</Field.Label>
						<Input
							id="filter-due-before"
							type="date"
							value={filterDueBefore}
							onchange={(e) => {
								filterDueBefore = e.currentTarget.value;
								void reloadTasksOnly();
							}}
						/>
					</Field.Field>

					{#if appliedFilters.length}
						<Button type="button" variant="ghost" size="sm" onclick={clearFilters}>
							{m.workflows_clearFilters()}
						</Button>
					{/if}
				</div>
			{/if}
		</Card.Header>
	</Card.Root>

	{#if context && !canEditTasks}
		<div
			class="border-border bg-muted/40 text-muted-foreground rounded-lg border px-4 py-2.5 text-sm"
			data-testid="viewer-readonly-banner"
		>
			{m.workflows_readOnlyNotice()}
		</div>
	{/if}

	<ErrorAlert message={loadError} onDismiss={() => (loadError = '')} />
	<ErrorAlert message={actionError} onDismiss={() => (actionError = '')} />

	{#if loading}
		<div class="grid gap-4 md:grid-cols-4" data-testid="workflow-loading">
			{#each [1, 2, 3, 4] as item (item)}
				<Card.Root class="p-4">
					<Skeleton class="mb-3 h-5 w-32" />
					<Skeleton class="mb-2 h-20 w-full" />
					<Skeleton class="h-20 w-full" />
				</Card.Root>
			{/each}
		</div>
	{:else if !tenantId}
		<Empty.Root>
			<Empty.Header>
				<Empty.Title>{m.errors_noOrganizationSelected()}</Empty.Title>
			</Empty.Header>
		</Empty.Root>
	{:else if boards.length === 0}
		<Empty.Root data-testid="workflow-empty-boards">
			<Empty.Header>
				<Empty.Title>{m.workflows_noBoardsTitle()}</Empty.Title>
				<Empty.Description>{m.workflows_noBoardsDesc()}</Empty.Description>
			</Empty.Header>
		</Empty.Root>
	{:else if columns.length === 0 && !crossBoardQueue}
		<Empty.Root data-testid="workflow-empty-columns">
			<Empty.Header>
				<Empty.Title>{m.workflows_noColumnsTitle()}</Empty.Title>
				<Empty.Description>{m.workflows_noColumnsDesc()}</Empty.Description>
			</Empty.Header>
		</Empty.Root>
	{:else if effectiveView === 'list'}
		<div class="flex flex-col gap-3" data-testid="workflow-mobile-list">
			{#if !listGroups.length || (crossBoardQueue && !tasksPage.items.length)}
				<Empty.Root>
					<Empty.Header>
						<Empty.Title>{m.workflows_noTasksTitle()}</Empty.Title>
						<Empty.Description>
							{m.workflows_noTasksDesc({ matter: matterLabels.singular.toLowerCase() })}
						</Empty.Description>
					</Empty.Header>
				</Empty.Root>
			{:else}
				<div class="flex flex-col gap-2.5">
					{#each listGroups as group (group.id)}
					{#if group.name}
						<div class="flex items-center justify-between">
							<h2 class="text-sm font-semibold">{group.name} ({group.tasks.length}){#if columnMap.get(group.id)?.handoff?.handler_name} → {columnMap.get(group.id)?.handoff?.handler_name}{/if}</h2>
							{#if canCreateInLane}
								<Button variant="ghost" size="icon" aria-label={m.workflows_addTaskTo({ column: group.name })} onclick={() => openLaneTask(group.id)}><Plus aria-hidden="true" /></Button>
							{/if}
						</div>
					{/if}
					{#each group.tasks as task (task.id)}
						{@const col = columnMap.get(task.column_id)}
						{@const isCompleted = Boolean(col?.completed)}
						{@const matter = matterMap.get(task.matter_id)}
						<Card.Root class="p-3.5" data-testid="workflow-list-item-{task.id}">
							<div class="flex flex-wrap items-start justify-between gap-3">
								<button
									type="button"
									class="min-w-0 flex-1 text-left"
									onclick={(e) => openTask(task, e.currentTarget)}
								>
									{#if crossBoardQueue}<Badge variant="outline">{boards.find((board) => board.id === task.board_id)?.name ?? task.board_id}</Badge>{/if}
									<TaskCardBody {task} matterName={matter?.name ?? formatMatterContext(task.matter_id)} reference={matter?.reference}
										assignee={formatAssignee(task.assignee_user_id)} {today} completed={isCompleted}/>
								</button>

								{#if canEditTasks && !crossBoardQueue}
									<div class="flex items-center gap-2">
										<NativeSelect.Root
											aria-label="Move {task.title} to column"
											value={task.column_id}
											disabled={detailSaving || pendingReviewIds.has(task.id)}
											title={pendingReviewIds.has(task.id) ? m.workflows_moveBlockedByReview() : undefined}
											onchange={(e) => void performMove(task, e.currentTarget.value)}
										>
											{#each columns as optionCol (optionCol.id)}
												<option value={optionCol.id}>{optionCol.name}</option>
											{/each}
										</NativeSelect.Root>
									</div>
								{/if}
							</div>
							<TaskCardFooter card={{ task, inReview: pendingReviewIds.has(task.id), isCompleted, canFlag: canEditTasks, applyMark }} />
						</Card.Root>
					{/each}
					{/each}
				</div>
			{/if}
		</div>
	{:else}
		{#if tasksPage.items.length === 0}
			<p class="text-muted-foreground text-sm" data-testid="workflow-empty-tasks">
				{m.workflows_noTasksTitle()}
			</p>
		{/if}
		<div class="workflow-lanes-wrap" class:can-scroll-right={canScrollRight}>
		<!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_no_noninteractive_tabindex (The focusable board region scrolls lanes with arrow keys.) -->
		<div
			bind:this={boardContainer}
			class="workflow-lanes max-md:[&_.wx-add]:size-11! max-md:[&_.wx-add]:basis-11! [&_.wx-card]:touch-auto! border-border w-full max-w-full min-w-0 overflow-x-auto overscroll-x-contain rounded-xl border"
			tabindex="0"
			role="region"
			aria-label={activeBoard ? `${activeBoard.name} board` : m.workflows_title()}
			data-testid="workflow-board-scroll"
			onpointerdowncapture={(event) => {
				// Let a swipe starting on a card pan the lanes. A tap still opens task detail.
				if (event.pointerType === 'touch') event.stopPropagation();
			}}
			onclick={handleBoardClick}
			onkeydown={handleBoardKeydown}
		>
			<SvarRoot class="h-[min(70dvh,40rem)] min-h-96 w-full min-w-0">
				<Kanban
					columns={svarColumns}
					cards={svarCards}
					readonly={!canEditTasks}
					render={{ fixedColumnWidth: false, columnScroll: true }}
					cardContent={BoardCardContent}
					init={(instance) => {
						kanbanApi = instance;
						instance.intercept('add-card', (event) => {
							if ('card' in event && event.card && 'column' in event.card) {
								openLaneTask(String(event.card.column));
							}
							return false;
						});
					}}
					onselectcard={handleKanbanSelect}
					onmovecard={handleKanbanMove}
				/>
			</SvarRoot>
		</div>
		</div>
	{/if}
</div>
</Tooltip.Provider>

<TaskDetailSheet
	{today}
	bind:open={detailOpen}
	task={selectedTask}
	boardName={boards.find((b) => b.id === selectedTask?.board_id)?.name ?? ''}
	columns={detailColumns}
	{tenantId}
	{gateway}
	onReviewChange={reloadTasksOnly}
	matterLabel={matterLabels.singular}
	matterReference={selectedTask ? matterMap.get(selectedTask.matter_id)?.reference : undefined}
	matterName={selectedTask ? (matterMap.get(selectedTask.matter_id)?.name ?? '') : ''}
	clientName={selectedTask ? (matterMap.get(selectedTask.matter_id)?.client_name ?? '') : ''}
	canEdit={canEditTasks}
	assignees={context?.assignees ?? []}
	{assigneeLabels}
	history={taskHistory}
	{historyLoading}
	{historyError}
	saving={detailSaving}
	actionError={detailError}
	onDismissError={() => (detailError = '')}
	onMoveColumn={async (taskId, colId) => {
		const target = tasksPage.items.find((t) => t.id === taskId) ?? selectedTask;
		if (target) await performMove(target, colId);
	}}
	onSaveTask={handleSaveTask}
	onClose={handleDetailClose}
/>

{#if canEditTasks && selectedBoardId}
	<BoardTaskDialogs
		bind:showCreateTask
		bind:taskColumnId
		bind:showApplyTemplate
		boardId={selectedBoardId}
		fixedMatterId={effectiveMatterId}
		matterLabel={matterLabels.singular}
		matters={context?.matters ?? []}
		{columns}
		assignees={context?.assignees ?? []}
		{templates}
		onCreateTask={handleCreateTask}
		onApplyTemplate={handleApplyTemplate}
	/>
{/if}

{#if canManageBoards}
	<BoardAdminDialogs
		members={context?.assignees ?? []}
		bind:showNewBoard
		bind:showManageColumns
		bind:showManageTemplates
		{columns}
		{templates}
		onCreateBoard={handleCreateBoard}
		onCreateColumn={handleCreateColumn}
		onUpdateColumn={handleUpdateColumn}
		onDeleteColumn={handleDeleteColumn}
		onCreateTemplate={handleCreateTemplate}
		onUpdateTemplate={handleUpdateTemplate}
	/>
{/if}

<style>
	.workflow-lanes-wrap {
		position: relative;
	}
	/* Fade-out on the right edge to signal horizontal scroll (RTL-safe, only when scrollable) */
	.workflow-lanes-wrap.can-scroll-right {
		border-radius: var(--radius-xl);
		overflow: hidden;
	}
	.workflow-lanes-wrap.can-scroll-right::after {
		content: '';
		pointer-events: none;
		position: absolute;
		inset-block: 0;
		inset-inline-end: 0;
		width: calc(var(--spacing) * 12);
		background: linear-gradient(to inline-end, transparent, var(--background));
	}
	:global(.board-task-action) { display: none; }
	@media (width < 64rem) {
		:global(.board-task-action) {
			display: inline-flex;
			position: fixed;
			left: calc(50% + min(12.8rem, 40vw - 6.4px));
			bottom: var(--mobile-dock-offset);
			transform: translateX(-50%);
			z-index: 30;
			width: 48px;
			height: 48px;
			padding: 0;
			border-radius: 50%;
			background: var(--primary);
			color: var(--primary-foreground);
			box-shadow: var(--shadow-soft);
		}
		/* Out of the way while the mobile menu popover is open. */
		:global(body:has(#mobile-navigation) .board-task-action) { visibility: hidden; }
	}
	.workflow-lanes :global(.wx-card:has(+ [data-task-footer])) {
		border-end-start-radius: 0;
		border-end-end-radius: 0;
		box-shadow: none;
	}
	/* SVAR omits its count element when a lane has no cards. */
	.workflow-lanes :global(.wx-column-header:not(:has(.wx-column-summaries)) .wx-title::after) {
		content: '0';
		margin-inline-start: 0.5rem;
		color: var(--muted-foreground);
		font-weight: normal;
	}
</style>
