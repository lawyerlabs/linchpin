<script lang="ts">
	import { describeHandoff } from './labels';
	import { tick } from 'svelte';
	import type { MatterTask, PatchTaskRequest, TaskColumn, TaskEvent } from '#lib/api.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { stageTone } from '#lib/components/statusTones.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Checkbox } from '#lib/components/ui/checkbox/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import { Separator } from '#lib/components/ui/separator/index.ts';
	import * as Sheet from '#lib/components/ui/sheet/index.ts';
	import { Textarea } from '#lib/components/ui/textarea/index.ts';
	import { formatDate } from '#lib/utils/formatting.ts';
	import * as m from '#lib/paraglide/messages.js';
	import type { AssignableMember, WorkflowGateway } from './gateway';
	import TaskCardBody from './TaskCardBody.svelte';
	import WorkspaceFiles from '#lib/files/WorkspaceFiles.svelte';
	import TaskDraftReview from './TaskDraftReview.svelte';

	let {
		open = $bindable(false),
		task = null,
		tenantId, gateway, onReviewChange,
		today, boardName = '',
		columns = [],
		matterLabel = 'Matter',
		matterReference = '',
		matterName = '',
		clientName = '',
		canEdit = false,
		assignees = [],
		assigneeLabels = new Map<string, string>(),
		history = [],
		historyLoading = false,
		historyError = '',
		saving = false,
		actionError = '',
		onDismissError,
		onMoveColumn,
		onSaveTask,
		onClose
	}: {
		open: boolean;
		task: MatterTask | null;
		tenantId: string | null; gateway: WorkflowGateway; onReviewChange: () => Promise<void>;
		today: string; boardName: string;
		columns: TaskColumn[];
		matterLabel: string;
		matterReference?: string;
		matterName: string;
		clientName: string;
		canEdit: boolean;
		assignees: AssignableMember[];
		assigneeLabels: Map<string, string>;
		history: TaskEvent[];
		historyLoading: boolean;
		historyError: string;
		saving: boolean;
		actionError: string;
		onDismissError?: () => void;
		onMoveColumn: (taskId: string, columnId: string) => Promise<void> | void;
		onSaveTask: (taskId: string, patch: PatchTaskRequest) => Promise<void> | void;
		onClose: () => void;
	} = $props();

	let editingId = $state('');
	let editButton = $state<HTMLButtonElement | null>(null);
	let pending = $state(false);
	let wholeMatter = $state(false);
	let hasDrafts = $state(false);
	let draftTitle = $state('');
	let draftDescription = $state('');
	let draftColumnId = $state('');
	let draftAssignee = $state('');
	let draftDueDate = $state('');

	function resetDraft() {
		if (!task) return;
		draftTitle = task.title;
		wholeMatter = Boolean(task.whole_matter);
		draftDescription = task.description;
		draftColumnId = task.column_id;
		draftAssignee = task.assignee_user_id ?? '';
		draftDueDate = task.due_date ?? '';
	}

	$effect(resetDraft);

	let currentColumn = $derived(columns.find((c) => c.id === task?.column_id) ?? null);
	let currentAssigneeLabel = $derived(
		task?.assignee_user_id
			? (task.assignee_name || assigneeLabels.get(task.assignee_user_id) || `Member (${task.assignee_user_id.slice(0, 8)})`)
			: m.workflows_unassigned()
	);

	function columnSnapshotName(value: unknown): string {
		if (value && typeof value === 'object' && 'name' in value) {
			const name = (value as { name?: unknown }).name;
			if (typeof name === 'string' && name.trim()) return name;
		}
		return 'Unknown column';
	}

	function resolveActorOrUser(userId: unknown): string {
		if (typeof userId !== 'string' || !userId) return m.workflows_unassigned();
		return assigneeLabels.get(userId) ?? `Member (${userId.slice(0, 8)})`;
	}

	function describeEvent(ev: TaskEvent): string {
		if (ev.field === 'handoff') return describeHandoff(ev.new_value);
		if (ev.field === 'high_priority') return ev.new_value === true ? m.taskCard_high() : m.taskCard_normal();
		if (ev.field === 'creation') {
			const next = (ev.new_value && typeof ev.new_value === 'object' ? ev.new_value : {}) as {
				column?: unknown;
			};
			return `Created in ${columnSnapshotName(next.column)}`;
		}
		if (ev.field === 'whole_matter') {
			const label = { matter: matterLabel.toLowerCase() };
			return ev.new_value === true ? m.workflows_setStageTask(label) : m.workflows_unsetStageTask(label);
		}
		if (ev.field === 'column') {
			return `Moved from ${columnSnapshotName(ev.old_value)} to ${columnSnapshotName(ev.new_value)}`;
		}
		if (ev.field === 'assignee') {
			return `Assignee: ${resolveActorOrUser(ev.old_value)} → ${resolveActorOrUser(ev.new_value)}`;
		}
		if (ev.field === 'due_date') {
			const prev = typeof ev.old_value === 'string' ? formatDate(ev.old_value) : m.workflows_noDueDate();
			const next = typeof ev.new_value === 'string' ? formatDate(ev.new_value) : m.workflows_noDueDate();
			return `Due date: ${prev} → ${next}`;
		}
		return ev.field;
	}

	async function handleMove() {
		if (!task || !canEdit || saving || !draftColumnId || draftColumnId === task.column_id) return;
		await onMoveColumn(task.id, draftColumnId);
	}

	async function handleSave(event: SubmitEvent) {
		event.preventDefault();
		if (!task || !canEdit || saving) return;

		const patch: PatchTaskRequest = {};
		if (wholeMatter !== Boolean(task.whole_matter)) patch.whole_matter = wholeMatter;
		const trimmedTitle = draftTitle.trim();
		if (trimmedTitle && trimmedTitle !== task.title) patch.title = trimmedTitle;
		if (draftDescription !== task.description) patch.description = draftDescription;
		const nextAssignee = draftAssignee || null;
		if (nextAssignee !== task.assignee_user_id) patch.assignee_user_id = nextAssignee;
		const nextDue = draftDueDate.trim() || null;
		if (nextDue !== task.due_date) patch.due_date = nextDue;

		if (Object.keys(patch).length === 0) return;
		const id = task.id;
		await onSaveTask(id, patch);
		await tick();
		if (open && task?.id === id && !actionError) await finishEdit();
	}
	async function finishEdit() {
		editingId = '';
		await tick();
		editButton?.focus();
	}
</script>

{#if open && task}
	<Sheet.Root
		open
		onOpenChange={(next) => {
			if (!next) {
				editingId = '';
				open = false;
				onClose();
			}
		}}
	>
		<Sheet.Content
			class="ui-root overflow-y-auto p-4 data-[side=right]:w-full sm:p-6 data-[side=right]:sm:max-w-lg"
			data-testid="task-detail-sheet"
		>
			<Sheet.Header class="gap-2 p-0 pe-8">
				<TaskCardBody detail {task} {matterLabel} matterName={matterName || task.matter_id} reference={matterReference}
					assignee={currentAssigneeLabel} {today} completed={currentColumn?.completed} />
				{#if clientName || boardName}
					<p class="text-muted-foreground text-xs wrap-anywhere">{[clientName, boardName].filter(Boolean).join(' · ')}</p>
				{/if}
				<div class="flex flex-wrap items-center gap-2 pt-1">
					{#if task.high_priority}<Badge variant="outline">{m.taskCard_high()}</Badge>{/if}
					{#if currentColumn}
						<Badge variant={stageTone(currentColumn.completed)}>
							{currentColumn.name}
						</Badge>
					{/if}
					{#if task.whole_matter}<Badge variant="outline">{m.workflows_wholeMatterBadge({matter: matterLabel})}</Badge>{/if}
					{#if !canEdit}
						<Badge variant="outline">{m.workflows_readOnlyNotice()}</Badge>
					{/if}
				</div>
			</Sheet.Header>

			<div class="mt-4 flex flex-col gap-5">
				<ErrorAlert message={actionError} onDismiss={onDismissError} />

				{#snippet summary(task: MatterTask)}
					{#if editingId !== task.id || !canEdit}
						<dl class="grid gap-3 text-sm" data-testid={canEdit ? "task-detail-summary" : "task-detail-readonly"}>
							<div class="flex flex-col gap-0.5">
								<dt class="text-muted-foreground text-xs">{m.workflows_taskDescription()}</dt>
								<dd class="m-0 whitespace-pre-wrap wrap-anywhere">{task.description || '—'}</dd>
							</div>
						</dl>
						{#if canEdit}
							<Button bind:ref={editButton} variant="outline" onclick={async () => { resetDraft(); editingId = task.id; await tick(); document.getElementById('detail-title')?.focus(); }}>{m.workflows_editTask()}</Button>
						{/if}
					{/if}
				{/snippet}
				{#if !pending || task.whole_matter}{@render summary(task)}{/if}

				{#if tenantId}
					{#key tenantId + task.id}
						<WorkspaceFiles {tenantId} scope={{type: 'task', id: task.id, name: task.title}} />
					{/key}
				{/if}

				{#if tenantId && !task.whole_matter}
					{#key task.id}
						<TaskDraftReview {tenantId} taskId={task.id} {gateway} {columns} {canEdit} labelFor={resolveActorOrUser} onChange={onReviewChange} onDraftState={(exists, undecided) => { hasDrafts = exists; pending = undecided; }} />
					{/key}
				{/if}
				{#if pending && !task.whole_matter}{@render summary(task)}{/if}
				{#if canEdit}
					{#if editingId !== task.id && (!pending || task.whole_matter)}
						<div
							class="bg-muted/40 flex flex-col gap-2 rounded-lg border p-3.5"
							data-testid="task-detail-move"
						>
							<Field.Field>
								<Field.Label for="detail-move-column">{m.workflows_moveToColumn()}</Field.Label>
								<div class="flex flex-wrap items-center gap-2">
									<NativeSelect.Root
										id="detail-move-column"
										bind:value={draftColumnId}
										disabled={saving}
										class="min-w-44 flex-1"
									>
										{#each columns as col (col.id)}
											<option value={col.id}>{col.name}</option>
										{/each}
									</NativeSelect.Root>
									<Button
										type="button"
										variant="secondary"
										disabled={saving || !draftColumnId || draftColumnId === task.column_id}
										onclick={handleMove}
									>
										{saving ? m.workflows_moving() : m.workflows_moveAction()}
									</Button>
								</div>
							</Field.Field>
						</div>

					{/if}
					{#if editingId === task.id}
					<form onsubmit={handleSave} class="flex flex-col gap-4" data-testid="task-detail-form">
						<Field.Field>
							<Field.Label for="detail-title">{m.workflows_taskTitle()}</Field.Label>
							<Input id="detail-title" maxlength={255} required bind:value={draftTitle} disabled={saving} />
						</Field.Field>

						<Field.Field>
							<Field.Label for="detail-description">{m.workflows_taskDescription()}</Field.Label>
							<Textarea id="detail-description" rows={3} bind:value={draftDescription} disabled={saving} />
						</Field.Field>

						<div class="grid gap-4 sm:grid-cols-2">
							<Field.Field>
								<Field.Label for="detail-assignee">{m.workflows_assigneeLabel()}</Field.Label>
								<NativeSelect.Root
									id="detail-assignee"
									bind:value={draftAssignee}
									disabled={saving}
									class="w-full"
								>
									<option value="">{m.workflows_unassigned()}</option>
									{#each assignees as member (member.user_id)}
										<option value={member.user_id}>{member.label}</option>
									{/each}
								</NativeSelect.Root>
							</Field.Field>

							<Field.Field>
								<Field.Label for="detail-due-date">{m.common_date()}</Field.Label>
								<Input id="detail-due-date" type="date" bind:value={draftDueDate} disabled={saving} />
							</Field.Field>
						</div>

						<label class="flex items-center gap-2 text-sm">
							<Checkbox bind:checked={wholeMatter} disabled={saving || (hasDrafts && !task.whole_matter)} />
							{m.workflows_wholeMatter({matter: matterLabel.toLowerCase()})}
						</label>
						<div class="flex justify-end gap-2">
							<Button type="button" variant="outline" disabled={saving} onclick={finishEdit}>{m.common_cancel()}</Button>
							<Button type="submit" disabled={saving || !draftTitle.trim()}>
								{saving ? m.workflows_saving() : m.workflows_saveChanges()}
							</Button>
						</div>
					</form>
					{/if}

				{/if}

				<Separator />

				<section aria-labelledby="task-audit-heading" class="flex flex-col gap-2.5">
					<h3 id="task-audit-heading" class="text-sm font-semibold">
						{m.workflows_auditHistory()}
					</h3>
					{#if historyError}
						<ErrorAlert message={historyError} dismissible={false} />
					{:else if historyLoading}
						<p class="text-muted-foreground text-xs">{m.workflows_historyLoading()}</p>
					{:else if history.length === 0}
						<p class="text-muted-foreground text-xs">{m.workflows_historyEmpty()}</p>
					{:else}
						<ol class="flex flex-col gap-2 text-xs" data-testid="task-history-list">
							{#each history as ev (ev.id)}
								<li class="border-border rounded-md border px-3 py-2">
									<div class="text-foreground font-medium">{describeEvent(ev)}</div>
									<div class="text-muted-foreground mt-0.5">
										{ev.actor_name || resolveActorOrUser(ev.actor_user_id)} · {formatDate(ev.occurred_at)}
									</div>
								</li>
							{/each}
						</ol>
					{/if}
				</section>
			</div>
		</Sheet.Content>
	</Sheet.Root>
{/if}
