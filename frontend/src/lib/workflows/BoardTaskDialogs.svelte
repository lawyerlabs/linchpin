<script lang="ts">
	import type { CreateTaskRequest, TaskColumn, TaskTemplate } from '#lib/api.ts';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Dialog from '#lib/components/ui/dialog/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Checkbox } from '#lib/components/ui/checkbox/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import { Textarea } from '#lib/components/ui/textarea/index.ts';
	import * as m from '#lib/paraglide/messages.js';
	import type { AccessibleMatterOption, AssignableMember } from './gateway';

	let {
		showCreateTask = $bindable(false),
		taskColumnId = $bindable(''),
		showApplyTemplate = $bindable(false),
		boardId = '',
		fixedMatterId = '',
		matterLabel = 'Matter',
		matters = [],
		columns = [],
		assignees = [],
		templates = [],
		onCreateTask,
		onApplyTemplate
	}: {
		showCreateTask: boolean;
		taskColumnId?: string;
		showApplyTemplate: boolean;
		boardId: string;
		fixedMatterId?: string;
		matterLabel: string;
		matters: AccessibleMatterOption[];
		columns: TaskColumn[];
		assignees: AssignableMember[];
		templates: TaskTemplate[];
		onCreateTask: (matterId: string, data: CreateTaskRequest) => Promise<void>;
		onApplyTemplate: (matterId: string, templateId: string) => Promise<void>;
	} = $props();

	let taskMatterId = $state('');
	let taskTitle = $state('');
	let taskDescription = $state('');
	let taskAssignee = $state('');
	let wholeMatter = $state(false);
	let taskDueDate = $state('');
	let taskError = $state('');
	let taskSaving = $state(false);

	let applyMatterId = $state('');
	let applyTemplateId = $state('');
	let applyError = $state('');
	let applySaving = $state(false);

	$effect(() => {
		if (!showCreateTask) return;
		taskError = '';
		taskMatterId = fixedMatterId || taskMatterId || matters[0]?.id || '';
		taskColumnId = columns.some((c) => c.id === taskColumnId) ? taskColumnId : (columns[0]?.id ?? '');
	});

	$effect(() => {
		if (!showApplyTemplate) return;
		applyError = '';
		applyMatterId = fixedMatterId || applyMatterId || matters[0]?.id || '';
		applyTemplateId = templates.some((t) => t.id === applyTemplateId)
			? applyTemplateId
			: (templates[0]?.id ?? '');
	});

	async function submitTask(event: SubmitEvent) {
		event.preventDefault();
		if (taskSaving || !taskMatterId || !taskColumnId || !taskTitle.trim()) return;
		taskSaving = true;
		taskError = '';
		try {
			await onCreateTask(taskMatterId, {
				board_id: boardId,
				column_id: taskColumnId,
				whole_matter: wholeMatter,
				title: taskTitle.trim(),
				description: taskDescription.trim(),
				assignee_user_id: taskAssignee || null,
				due_date: taskDueDate.trim() || null
			});
			taskTitle = '';
			taskDescription = '';
			taskAssignee = '';
			taskDueDate = '';
			wholeMatter = false;
			showCreateTask = false;
		} catch (err) {
			taskError = err instanceof Error ? err.message : m.errors_saveFailed();
		} finally {
			taskSaving = false;
		}
	}

	async function submitApply(event: SubmitEvent) {
		event.preventDefault();
		if (applySaving || !applyMatterId || !applyTemplateId) return;
		applySaving = true;
		applyError = '';
		try {
			await onApplyTemplate(applyMatterId, applyTemplateId);
			showApplyTemplate = false;
		} catch (err) {
			applyError = err instanceof Error ? err.message : m.errors_saveFailed();
		} finally {
			applySaving = false;
		}
	}
</script>

<!-- Create Task Dialog -->
{#if showCreateTask}
	<Dialog.Root
		open
		onOpenChange={(next) => {
			if (!next) showCreateTask = false;
		}}
	>
		<Dialog.Content class="ui-root sm:max-w-lg" data-testid="create-task-dialog">
		<Dialog.Header>
			<Dialog.Title>{m.workflows_createTaskTitle()}</Dialog.Title>
		</Dialog.Header>
		<ErrorAlert message={taskError} onDismiss={() => (taskError = '')} />
		<form onsubmit={submitTask} class="flex flex-col gap-4">
			{#if !fixedMatterId}
				<Field.Field>
					<Field.Label for="create-task-matter">{matterLabel}</Field.Label>
					<NativeSelect.Root id="create-task-matter" bind:value={taskMatterId} disabled={taskSaving} class="w-full">
						{#each matters as matter (matter.id)}
							<option value={matter.id}>
								{matter.client_name ? `${matter.client_name} · ${matter.name}` : matter.name}
							</option>
						{/each}
					</NativeSelect.Root>
				</Field.Field>
			{/if}

			<Field.Field>
				<Field.Label for="create-task-title">{m.workflows_taskTitle()}</Field.Label>
				<Input id="create-task-title" maxlength={255} required bind:value={taskTitle} disabled={taskSaving} />
			</Field.Field>

			<Field.Field>
				<Field.Label for="create-task-desc">{m.workflows_taskDescription()}</Field.Label>
				<Textarea id="create-task-desc" rows={3} bind:value={taskDescription} disabled={taskSaving} />
			</Field.Field>

			<div class="grid gap-4 sm:grid-cols-3">
				<Field.Field>
					<Field.Label for="create-task-col">{m.workflows_columnLabel()}</Field.Label>
					<NativeSelect.Root id="create-task-col" bind:value={taskColumnId} disabled={taskSaving} class="w-full">
						{#each columns as col (col.id)}
							<option value={col.id}>{col.name}</option>
						{/each}
					</NativeSelect.Root>
				</Field.Field>

				<Field.Field>
					<Field.Label for="create-task-assignee">{m.workflows_assigneeLabel()}</Field.Label>
					<NativeSelect.Root id="create-task-assignee" bind:value={taskAssignee} disabled={taskSaving} class="w-full">
						<option value="">{m.workflows_unassigned()}</option>
						{#each assignees as member (member.user_id)}
							<option value={member.user_id}>{member.label}</option>
						{/each}
					</NativeSelect.Root>
				</Field.Field>

				<Field.Field>
					<Field.Label for="create-task-due">{m.common_date()}</Field.Label>
					<Input id="create-task-due" type="date" bind:value={taskDueDate} disabled={taskSaving} />
				</Field.Field>
			</div>

			<label class="flex items-center gap-2 text-sm">
				<Checkbox bind:checked={wholeMatter} disabled={taskSaving} />
				{m.workflows_wholeMatter({matter: matterLabel.toLowerCase()})}
			</label>

			<div class="flex justify-end gap-2">
				<Button type="button" variant="outline" onclick={() => (showCreateTask = false)}>
					{m.common_cancel()}
				</Button>
				<Button type="submit" disabled={taskSaving || !taskMatterId || !taskColumnId || !taskTitle.trim()}>
					{m.workflows_createTaskSubmit()}
				</Button>
			</div>
		</form>
		</Dialog.Content>
	</Dialog.Root>
{/if}

<!-- Apply Template Dialog -->
{#if showApplyTemplate}
	<Dialog.Root
		open
		onOpenChange={(next) => {
			if (!next) showApplyTemplate = false;
		}}
	>
		<Dialog.Content class="ui-root sm:max-w-md" data-testid="apply-template-dialog">
		<Dialog.Header>
			<Dialog.Title>{m.workflows_applyTemplateTitle()}</Dialog.Title>
		</Dialog.Header>
		<ErrorAlert message={applyError} onDismiss={() => (applyError = '')} />
		{#if templates.length === 0}
			<p class="text-muted-foreground text-sm">{m.workflows_noTemplates()}</p>
		{:else}
			<form onsubmit={submitApply} class="flex flex-col gap-4">
				{#if !fixedMatterId}
					<Field.Field>
						<Field.Label for="apply-template-matter">{matterLabel}</Field.Label>
						<NativeSelect.Root id="apply-template-matter" bind:value={applyMatterId} disabled={applySaving} class="w-full">
							{#each matters as matter (matter.id)}
								<option value={matter.id}>
									{matter.client_name ? `${matter.client_name} · ${matter.name}` : matter.name}
								</option>
							{/each}
						</NativeSelect.Root>
					</Field.Field>
				{/if}

				<Field.Field>
					<Field.Label for="apply-template-select">{m.workflows_selectTemplate()}</Field.Label>
					<NativeSelect.Root id="apply-template-select" bind:value={applyTemplateId} disabled={applySaving} class="w-full">
						{#each templates as tpl (tpl.id)}
							<option value={tpl.id}>{tpl.name} ({tpl.items.length})</option>
						{/each}
					</NativeSelect.Root>
				</Field.Field>

				<div class="flex justify-end gap-2">
					<Button type="button" variant="outline" onclick={() => (showApplyTemplate = false)}>
						{m.common_cancel()}
					</Button>
					<Button type="submit" disabled={applySaving || !applyMatterId || !applyTemplateId}>
						{m.workflows_applyTemplateSubmit()}
					</Button>
				</div>
			</form>
		{/if}
		</Dialog.Content>
	</Dialog.Root>
{/if}
