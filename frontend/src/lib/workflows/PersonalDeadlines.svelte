<script lang="ts">
	import { tick, untrack } from 'svelte';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import type {
		MatterTask,
		PatchTaskRequest,
		TaskBoard,
		TaskColumn,
		TaskEvent,
		TaskListFilter,
		TaskPage
	} from '#lib/api.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { stageTone } from '#lib/components/statusTones.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Card from '#lib/components/ui/card/index.ts';
	import * as Empty from '#lib/components/ui/empty/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import { Skeleton } from '#lib/components/ui/skeleton/index.ts';
	import * as Tabs from '#lib/components/ui/tabs/index.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import { formatDate } from '#lib/utils/formatting.ts';
	import { can } from '#lib/utils/permissions.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import * as m from '#lib/paraglide/messages.js';
	import {
		fetchAllTaskPages,
		apiWorkflowGateway,
		type AccessibleMatterOption,
		type WorkflowContext,
		type WorkflowGateway
	} from './gateway';
	import { getMatterLabels, todayInTimezone } from './labels';
	import TaskDetailSheet from './TaskDetailSheet.svelte';

	export type DeadlineViewTab = 'overdue' | 'upcoming' | 'complete';

	let {
		tenantId,
		initialTab = 'overdue',
		boardsHref = '',
		gateway = apiWorkflowGateway,
		onStateChange
	}: {
		tenantId: string | null;
		initialTab?: DeadlineViewTab;
		boardsHref?: string;
		gateway?: WorkflowGateway;
		onStateChange?: (state: { period: DeadlineViewTab; boardId: string; dueAfter: string; dueBefore: string }) => void;
	} = $props();

	let loading = $state(true);
	let refreshing = $state(false);
	let loadError = $state('');
	let actionError = $state('');

	let activeTab = $state<DeadlineViewTab>(untrack(() => initialTab));
	let filterBoardId = $state('');
	let filterDueAfter = $state('');
	let filterDueBefore = $state('');

	let context = $state<WorkflowContext | null>(null);
	let boards = $state<TaskBoard[]>([]);
	let columnsByBoard = $state<Map<string, TaskColumn[]>>(new Map());
	let extraMatters = $state<AccessibleMatterOption[]>([]);

	let overduePage = $state<TaskPage>({ items: [], total: 0, limit: 50, offset: 0 });
	let upcomingPage = $state<TaskPage>({ items: [], total: 0, limit: 50, offset: 0 });
	let completePage = $state<TaskPage>({ items: [], total: 0, limit: 200, offset: 0 });

	let selectedTaskId = $state('');
	let selectedTask = $state<MatterTask | null>(null);
	let detailOpen = $state(false);
	let detailSaving = $state(false);
	let detailError = $state('');
	let taskHistory = $state<TaskEvent[]>([]);
	let historyLoading = $state(false);
	let historyError = $state('');

	let lastFocusedTrigger: HTMLElement | null = null;
	let loadGeneration = 0;
	let historyGeneration = 0;

	let effectiveRole = $derived(context?.role ?? $tenantRole);
	let canEditTasks = $derived(Boolean(context) && can(effectiveRole, 'tasks'));
	let matterLabels = $derived(getMatterLabels(context?.tenant));

	let boardMap = $derived(new Map(boards.map((b) => [b.id, b])));
	let columnMap = $derived.by(() => {
		const map = new Map<string, TaskColumn>();
		for (const cols of columnsByBoard.values()) {
			for (const col of cols) map.set(col.id, col);
		}
		return map;
	});

	let matterMap = $derived.by(() => {
		const map = new Map<string, AccessibleMatterOption>();
		for (const item of context?.matters ?? []) map.set(item.id, item);
		for (const item of extraMatters) {
			if (!map.has(item.id)) map.set(item.id, item);
		}
		return map;
	});

	let assigneeLabels = $derived.by(() => {
		const map = new Map<string, string>();
		if (context?.currentUser) {
			map.set(context.currentUser.id, context.currentUser.name || context.currentUser.email);
		}
		for (const member of context?.assignees ?? []) {
			map.set(member.user_id, member.label);
		}
		return map;
	});

	let activePage = $derived(
		activeTab === 'overdue' ? overduePage : activeTab === 'upcoming' ? upcomingPage : completePage
	);

	function formatMatterContext(matterIdValue: string): string {
		const item = matterMap.get(matterIdValue);
		if (!item) return `${matterLabels.singular} ${matterIdValue.slice(0, 8)}`;
		return item.client_name ? `${item.client_name} · ${item.name}` : item.name;
	}

	async function loadTaskHistory(id: string) {
		if (!tenantId) return;
		const generation = ++historyGeneration;
		historyLoading = true;
		historyError = '';
		taskHistory = [];
		try {
			const events = await gateway.getTaskHistory(tenantId, id);
			if (generation === historyGeneration && selectedTaskId === id) taskHistory = events;
		} catch (err) {
			if (generation === historyGeneration && selectedTaskId === id) historyError = parseApiError(err);
		} finally {
			if (generation === historyGeneration && selectedTaskId === id) historyLoading = false;
		}
	}

	function clearDetailPanel() {
		detailOpen = false;
		selectedTask = null;
		selectedTaskId = '';
		taskHistory = [];
		historyError = '';
		detailError = '';
	}

	async function openTask(task: MatterTask, trigger?: HTMLElement | null) {
		lastFocusedTrigger = trigger ?? (document.activeElement instanceof HTMLElement ? document.activeElement : null);
		selectedTask = task;
		selectedTaskId = task.id;
		detailError = '';
		detailOpen = true;
		await loadTaskHistory(task.id);
	}

	async function loadDeadlines(isRefresh = false) {
		if (!tenantId) {
			loading = false;
			context = null;
			boards = [];
			columnsByBoard = new Map();
			overduePage = { items: [], total: 0, limit: 50, offset: 0 };
			upcomingPage = { items: [], total: 0, limit: 50, offset: 0 };
			completePage = { items: [], total: 0, limit: 200, offset: 0 };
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
			boards = loadedBoards;

			const colEntries = await Promise.all(
				loadedBoards.map(async (b) => {
					const cols = await gateway.listColumns(tenantId, b.id);
					return [b.id, [...cols].sort((a, bCol) => a.position - bCol.position || a.id.localeCompare(bCol.id))] as const;
				})
			);
			if (generation !== loadGeneration) return;

			const nextColsMap = new Map<string, TaskColumn[]>(colEntries);
			columnsByBoard = nextColsMap;

			const completedColIds = new Set<string>();
			for (const cols of nextColsMap.values()) {
				for (const col of cols) {
					if (col.completed) completedColIds.add(col.id);
				}
			}

			const filter: TaskListFilter = {
				board_id: filterBoardId || undefined,
				due_after: filterDueAfter || undefined,
				due_before: filterDueBefore || undefined
			};

			const activeTenant = tenantId;
			const [overdueRes, upcomingRes, completeRes] = await Promise.all([
				fetchAllTaskPages((page) => gateway.listDeadlines(activeTenant, 'overdue', page), filter),
				fetchAllTaskPages((page) => gateway.listDeadlines(activeTenant, 'upcoming', page), filter),
				gateway.listCompletedTasksForUser(tenantId, ctx.currentUser.id, completedColIds, filter)
			]);
			if (generation !== loadGeneration) return;

			overduePage = overdueRes;
			upcomingPage = upcomingRes;
			completePage = completeRes;

			const allTasks = [...overdueRes.items, ...upcomingRes.items, ...completeRes.items];
			const knownMap = new Map(ctx.matters.map((item) => [item.id, item]));
			extraMatters = await gateway.resolveMissingMatters(tenantId, allTasks, knownMap);
			if (generation !== loadGeneration) return;

			if (selectedTaskId) {
				const refreshedTask = allTasks.find((t) => t.id === selectedTaskId);
				if (refreshedTask) {
					selectedTask = refreshedTask;
					await loadTaskHistory(refreshedTask.id);
				} else {
					const openedId = selectedTaskId;
					try {
						const checked = await gateway.getTask(tenantId, openedId);
						if (generation !== loadGeneration || selectedTaskId !== openedId) return;
						selectedTask = checked;
						await loadTaskHistory(checked.id);
					} catch {
						if (generation !== loadGeneration || selectedTaskId !== openedId) return;
						clearDetailPanel();
					}
				}
			}

			onStateChange?.({
				period: activeTab,
				boardId: filterBoardId,
				dueAfter: filterDueAfter,
				dueBefore: filterDueBefore
			});
		} catch (err) {
			if (generation !== loadGeneration) return;
			loadError = parseApiError(err);
		} finally {
			if (generation === loadGeneration) {
				loading = false;
				refreshing = false;
			}
		}
	}

	async function handleMoveColumn(taskId: string, targetColumnId: string) {
		if (!tenantId || !canEditTasks) return;
		detailSaving = true;
		detailError = '';
		actionError = '';
		try {
			await gateway.patchTask(tenantId, taskId, { column_id: targetColumnId });
			await loadDeadlines(true);
		} catch (err) {
			const msg = parseApiError(err);
			actionError = msg;
			detailError = msg;
		} finally {
			detailSaving = false;
		}
	}

	async function handleSaveTask(taskId: string, patch: PatchTaskRequest) {
		if (!tenantId || !canEditTasks) return;
		detailSaving = true;
		detailError = '';
		try {
			await gateway.patchTask(tenantId, taskId, patch);
			await loadDeadlines(true);
		} catch (err) {
			detailError = parseApiError(err);
		} finally {
			detailSaving = false;
		}
	}

	function handleDetailClose() {
		const trigger = lastFocusedTrigger;
		clearDetailPanel();
		if (trigger?.isConnected) {
			void tick().then(() => trigger.focus());
		}
	}

	$effect(() => {
		tenantId;
		void loadDeadlines(false);
	});
</script>

<div class="ui-root flex min-w-0 flex-col gap-5" data-testid="personal-deadlines-root">
	<Card.Root>
		<Card.Header class="flex flex-col gap-4">
			<div class="flex flex-wrap items-start justify-between gap-4">
				<div>
					<h1 class="m-0 text-2xl font-semibold tracking-tight">{m.deadlines_title()}</h1>
					<p class="text-muted-foreground mt-1 text-sm">{m.deadlines_description()}</p>
				</div>

				<div class="flex flex-wrap items-center gap-2">
					{#if boardsHref}
						<Button variant="outline" href={boardsHref}>{m.workflows_backToBoards()}</Button>
					{/if}
					<Button
						type="button"
						variant="outline"
						onclick={() => loadDeadlines(true)}
						disabled={loading || refreshing}
						data-testid="deadlines-refresh"
					>
						<RefreshCw class="size-4 {refreshing ? 'animate-spin' : ''}" aria-hidden="true" />
						{m.workflows_refresh()}
					</Button>
				</div>
			</div>

			{#if boards.length > 0}
				<div class="flex flex-wrap items-end gap-3">
					<Field.Field class="min-w-44">
						<Field.Label for="deadlines-board">{m.workflows_boardLabel()}</Field.Label>
						<NativeSelect.Root
							id="deadlines-board"
							value={filterBoardId}
							onchange={(e) => {
								filterBoardId = e.currentTarget.value;
								void loadDeadlines(true);
							}}
						>
							<option value="">All boards</option>
							{#each boards as board (board.id)}
								<option value={board.id}>{board.name}</option>
							{/each}
						</NativeSelect.Root>
					</Field.Field>

					<Field.Field class="w-36">
						<Field.Label for="deadlines-due-after">{m.workflows_dueAfterLabel()}</Field.Label>
						<Input
							id="deadlines-due-after"
							type="date"
							value={filterDueAfter}
							onchange={(e) => {
								filterDueAfter = e.currentTarget.value;
								void loadDeadlines(true);
							}}
						/>
					</Field.Field>

					<Field.Field class="w-36">
						<Field.Label for="deadlines-due-before">{m.workflows_dueBeforeLabel()}</Field.Label>
						<Input
							id="deadlines-due-before"
							type="date"
							value={filterDueBefore}
							onchange={(e) => {
								filterDueBefore = e.currentTarget.value;
								void loadDeadlines(true);
							}}
						/>
					</Field.Field>
				</div>
			{/if}
		</Card.Header>
	</Card.Root>

	{#if context && !canEditTasks}
		<div
			class="border-border bg-muted/40 text-muted-foreground rounded-lg border px-4 py-2.5 text-sm"
			data-testid="deadlines-viewer-readonly"
		>
			{m.workflows_readOnlyNotice()}
		</div>
	{/if}

	<ErrorAlert message={loadError} onDismiss={() => (loadError = '')} />
	<ErrorAlert message={actionError} onDismiss={() => (actionError = '')} />

	{#if loading}
		<div class="flex flex-col gap-3" data-testid="deadlines-loading">
			<Skeleton class="h-10 w-80" />
			<Skeleton class="h-20 w-full" />
			<Skeleton class="h-20 w-full" />
		</div>
	{:else if !tenantId}
		<Empty.Root>
			<Empty.Header>
				<Empty.Title>{m.errors_noOrganizationSelected()}</Empty.Title>
			</Empty.Header>
		</Empty.Root>
	{:else}
		<Tabs.Root
			bind:value={activeTab}
			onValueChange={() =>
				onStateChange?.({
					period: activeTab,
					boardId: filterBoardId,
					dueAfter: filterDueAfter,
					dueBefore: filterDueBefore
				})}
		>
			<Tabs.List aria-label={m.deadlines_title()}>
				<Tabs.Trigger value="overdue" data-testid="deadlines-tab-overdue">
					{m.deadlines_tabOverdue()} ({overduePage.total})
				</Tabs.Trigger>
				<Tabs.Trigger value="upcoming" data-testid="deadlines-tab-upcoming">
					{m.deadlines_tabUpcoming()} ({upcomingPage.total})
				</Tabs.Trigger>
				<Tabs.Trigger value="complete" data-testid="deadlines-tab-complete">
					{m.deadlines_tabComplete()} ({completePage.total})
				</Tabs.Trigger>
			</Tabs.List>

			<Tabs.Content value={activeTab} class="mt-4">
				{#if activePage.items.length === 0}
					<Empty.Root data-testid="deadlines-empty-{activeTab}">
						<Empty.Header>
							<Empty.Title>
								{activeTab === 'overdue'
									? m.deadlines_emptyOverdue()
									: activeTab === 'upcoming'
										? m.deadlines_emptyUpcoming()
										: m.deadlines_emptyComplete()}
							</Empty.Title>
						</Empty.Header>
					</Empty.Root>
				{:else}
					<div class="flex flex-col gap-2.5" data-testid="deadlines-list-{activeTab}">
						{#each activePage.items as task (task.id)}
							{@const col = columnMap.get(task.column_id)}
							{@const board = boardMap.get(task.board_id)}
							{@const boardCols = columnsByBoard.get(task.board_id) ?? []}
							<Card.Root class="p-3.5" data-testid="deadline-item-{task.id}">
								<div class="flex flex-wrap items-start justify-between gap-3">
									<button
										type="button"
										class="min-w-0 flex-1 text-left"
										onclick={(e) => openTask(task, e.currentTarget)}
									>
										<div class="text-muted-foreground truncate text-xs font-medium">
											{formatMatterContext(task.matter_id)}
											{#if board}
												· {board.name}
											{/if}
										</div>
										<div class="text-foreground mt-0.5 text-sm font-semibold">{task.title}</div>
										<div class="mt-1 flex flex-wrap items-center gap-2 text-xs">
											{#if col}
												<Badge variant={stageTone(col.completed)}>{col.name}</Badge>
											{/if}
											{#if task.due_date}
												<span class="text-muted-foreground">
													{m.workflows_duePrefix({ date: formatDate(task.due_date) })}
												</span>
											{/if}
											{#if activeTab === 'overdue'}
												<Badge variant="destructive">{m.workflows_overdueBadge()}</Badge>
											{/if}
										</div>
									</button>

									{#if canEditTasks && boardCols.length > 0}
										<NativeSelect.Root
											aria-label="Move {task.title} to column"
											value={task.column_id}
											disabled={detailSaving}
											onchange={(e) => void handleMoveColumn(task.id, e.currentTarget.value)}
										>
											{#each boardCols as optionCol (optionCol.id)}
												<option value={optionCol.id}>{optionCol.name}</option>
											{/each}
										</NativeSelect.Root>
									{/if}
								</div>
							</Card.Root>
						{/each}
					</div>
				{/if}
			</Tabs.Content>
		</Tabs.Root>
	{/if}
</div>

<TaskDetailSheet
	today={todayInTimezone(context?.tenant?.settings?.timezone)}
	{tenantId}
	{gateway}
	onReviewChange={() => loadDeadlines(true)}
	bind:open={detailOpen}
	task={selectedTask}
	boardName={selectedTask ? (boardMap.get(selectedTask.board_id)?.name ?? '') : ''}
	columns={selectedTask ? (columnsByBoard.get(selectedTask.board_id) ?? []) : []}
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
	onMoveColumn={handleMoveColumn}
	onSaveTask={handleSaveTask}
	onClose={handleDetailClose}
/>
