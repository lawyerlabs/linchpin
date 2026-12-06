<script lang="ts">
	import type {
		SaveTaskColumnRequest,
		SaveTaskTemplateRequest,
		TaskColumn,
		TaskTemplate,
		TaskTemplateItem
	} from '#lib/api.ts';
	import ColumnHandoffFields from './ColumnHandoffFields.svelte';
	import type { AssignableMember } from './gateway';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Checkbox } from '#lib/components/ui/checkbox/index.ts';
	import * as Dialog from '#lib/components/ui/dialog/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import { Textarea } from '#lib/components/ui/textarea/index.ts';
	import * as m from '#lib/paraglide/messages.js';

	let {
		showNewBoard = $bindable(false),
		showManageColumns = $bindable(false),
		showManageTemplates = $bindable(false),
		columns = [],
		members,
		templates = [],
		onCreateBoard,
		onCreateColumn,
		onUpdateColumn,
		onDeleteColumn,
		onCreateTemplate,
		onUpdateTemplate
	}: {
		showNewBoard: boolean;
		showManageColumns: boolean;
		showManageTemplates: boolean;
		columns: TaskColumn[];
		members: AssignableMember[];
		templates: TaskTemplate[];
		onCreateBoard: (name: string) => Promise<void>;
		onCreateColumn: (data: SaveTaskColumnRequest) => Promise<void>;
		onUpdateColumn: (columnId: string, data: SaveTaskColumnRequest) => Promise<void>;
		onDeleteColumn: (columnId: string) => Promise<void>;
		onCreateTemplate: (data: SaveTaskTemplateRequest) => Promise<void>;
		onUpdateTemplate: (templateId: string, data: SaveTaskTemplateRequest) => Promise<void>;
	} = $props();

	let boardName = $state('');
	let boardError = $state('');
	let boardSaving = $state(false);

	// Columns dialog state
	type ColumnDraft = { id: string; name: string; position: number; completed: boolean; handoff?: TaskColumn['handoff']; handoffEdited?: boolean };
	let columnDrafts = $state<ColumnDraft[]>([]);
	let newColName = $state('');
	let newColPosition = $state(0);
	let newColCompleted = $state(false);
	let newHandoff = $state<TaskColumn['handoff']>();
	let colError = $state('');
	let colSaving = $state(false);

	// Templates dialog state
	let selectedTemplateId = $state('__new__');
	let templateName = $state('');
	let templateItems = $state<TaskTemplateItem[]>([]);
	let templateError = $state('');
	let templateSaving = $state(false);

	let wasColumnsOpen = false;
	let wasTemplatesOpen = false;

	$effect(() => {
		if (showManageColumns && !wasColumnsOpen) {
			colError = '';
			newColPosition = columns.length ? Math.max(...columns.map((c) => c.position)) + 1 : 0;
		}
		wasColumnsOpen = showManageColumns;
		if (showManageColumns) {
			columnDrafts = columns.map((c) => ({
				id: c.id,
				name: c.name,
				position: c.position,
				completed: c.completed,
				handoff: c.handoff
			}));
		}
	});

	$effect(() => {
		if (showManageTemplates && !wasTemplatesOpen) {
			templateError = '';
			if (templates.length > 0) {
				loadTemplateIntoForm(templates[0].id);
			} else {
				loadTemplateIntoForm('__new__');
			}
		}
		wasTemplatesOpen = showManageTemplates;
	});

	function loadTemplateIntoForm(id: string) {
		if (id === '__new__') {
			selectedTemplateId = '__new__';
			templateName = '';
			templateItems = columns.length
				? [{ column_id: columns[0].id, title: '', description: '' }]
				: [];
			return;
		}
		const found = templates.find((t) => t.id === id);
		if (!found) {
			loadTemplateIntoForm('__new__');
			return;
		}
		selectedTemplateId = found.id;
		templateName = found.name;
		templateItems = found.items.map((item) => ({ ...item }));
	}

	async function submitBoard(event: SubmitEvent) {
		event.preventDefault();
		if (boardSaving || !boardName.trim()) return;
		boardSaving = true;
		boardError = '';
		try {
			await onCreateBoard(boardName.trim());
			boardName = '';
			showNewBoard = false;
		} catch (err) {
			boardError = err instanceof Error ? err.message : m.errors_saveFailed();
		} finally {
			boardSaving = false;
		}
	}

	async function saveExistingColumn(draft: ColumnDraft) {
		if (colSaving || !draft.name.trim()) return;
		colSaving = true;
		colError = '';
		try {
			await onUpdateColumn(draft.id, {
				name: draft.name.trim(),
				position: Number(draft.position),
				completed: draft.completed,
				...(draft.handoffEdited ? { handoff: draft.handoff } : {})
			});
		} catch (err) {
			colError = err instanceof Error ? err.message : m.errors_saveFailed();
		} finally {
			colSaving = false;
		}
	}

	async function removeColumn(columnId: string) {
		if (colSaving) return;
		colSaving = true;
		colError = '';
		try {
			await onDeleteColumn(columnId);
		} catch (err) {
			colError = err instanceof Error ? err.message : m.errors_saveFailed();
		} finally {
			colSaving = false;
		}
	}

	async function addColumn(event: SubmitEvent) {
		event.preventDefault();
		if (colSaving || !newColName.trim()) return;
		colSaving = true;
		colError = '';
		try {
			await onCreateColumn({
				name: newColName.trim(),
				position: Number(newColPosition),
				completed: newColCompleted,
				handoff: newHandoff
			});
			newColName = '';
			newHandoff = undefined;
			newColCompleted = false;
		} catch (err) {
			colError = err instanceof Error ? err.message : m.errors_saveFailed();
		} finally {
			colSaving = false;
		}
	}

	function addTemplateRow() {
		if (columns.length === 0) return;
		templateItems = [...templateItems, { column_id: columns[0].id, title: '', description: '' }];
	}

	function removeTemplateRow(index: number) {
		templateItems = templateItems.filter((_, i) => i !== index);
	}

	async function saveTemplate(event: SubmitEvent) {
		event.preventDefault();
		if (templateSaving || !templateName.trim()) return;
		const cleanedItems = templateItems
			.map((item) => ({
				column_id: item.column_id,
				title: item.title.trim(),
				description: item.description.trim()
			}))
			.filter((item) => item.column_id && item.title);
		if (cleanedItems.length === 0) {
			templateError = 'Add at least one template task with a title and column.';
			return;
		}
		templateSaving = true;
		templateError = '';
		try {
			const payload: SaveTaskTemplateRequest = { name: templateName.trim(), items: cleanedItems };
			if (selectedTemplateId === '__new__') {
				await onCreateTemplate(payload);
			} else {
				await onUpdateTemplate(selectedTemplateId, payload);
			}
			showManageTemplates = false;
		} catch (err) {
			templateError = err instanceof Error ? err.message : m.errors_saveFailed();
		} finally {
			templateSaving = false;
		}
	}
</script>

<!-- New Board Dialog -->
{#if showNewBoard}
	<Dialog.Root
		open
		onOpenChange={(next) => {
			if (!next) showNewBoard = false;
		}}
	>
		<Dialog.Content class="ui-root sm:max-w-md" data-testid="new-board-dialog">
			<Dialog.Header>
				<Dialog.Title>{m.workflows_createBoardTitle()}</Dialog.Title>
			</Dialog.Header>
			<ErrorAlert message={boardError} onDismiss={() => (boardError = '')} />
			<form onsubmit={submitBoard} class="flex flex-col gap-4">
				<Field.Field>
					<Field.Label for="new-board-name">{m.workflows_boardNameLabel()}</Field.Label>
					<Input id="new-board-name" maxlength={255} required bind:value={boardName} disabled={boardSaving} />
				</Field.Field>
				<div class="flex justify-end gap-2">
					<Button type="button" variant="outline" onclick={() => (showNewBoard = false)}>
						{m.common_cancel()}
					</Button>
					<Button type="submit" disabled={boardSaving || !boardName.trim()}>
						{m.workflows_createBoardSubmit()}
					</Button>
				</div>
			</form>
		</Dialog.Content>
	</Dialog.Root>
{/if}

<!-- Manage Columns Dialog -->
{#if showManageColumns}
	<Dialog.Root
		open
		onOpenChange={(next) => {
			if (!next) showManageColumns = false;
		}}
	>
		<Dialog.Content class="ui-root max-h-[85dvh] overflow-y-auto sm:max-w-xl" data-testid="manage-columns-dialog">
		<Dialog.Header>
			<Dialog.Title>{m.workflows_columnsModalTitle()}</Dialog.Title>
		</Dialog.Header>
		<ErrorAlert message={colError} onDismiss={() => (colError = '')} />

		<div class="flex flex-col gap-3">
			{#each columnDrafts as draft (draft.id)}
				<form onsubmit={(event) => { event.preventDefault(); void saveExistingColumn(draft); }}
					class="border-border flex flex-wrap items-end gap-2 rounded-lg border p-3"
					data-testid="column-editor-{draft.id}"
				>
					<Field.Field class="min-w-40 flex-1">
						<Field.Label for="col-name-{draft.id}">{m.workflows_columnNameLabel()}</Field.Label>
						<Input id="col-name-{draft.id}" maxlength={255} bind:value={draft.name} disabled={colSaving} />
					</Field.Field>
					<Field.Field class="w-20">
						<Field.Label for="col-pos-{draft.id}">{m.workflows_columnPositionLabel()}</Field.Label>
						<Input id="col-pos-{draft.id}" type="number" bind:value={draft.position} disabled={colSaving} />
					</Field.Field>
					<label class="flex items-center gap-2 pb-2 text-xs">
						<Checkbox bind:checked={draft.completed} disabled={colSaving} />
						<span>{m.workflows_columnCompletedLabel()}</span>
					</label>
					<ColumnHandoffFields {columns} {members} disabled={colSaving} columnId={draft.id} handoff={draft.handoff}
						onChange={(input) => { draft.handoff = input; draft.handoffEdited = true; }} />
					<div class="flex gap-1.5">
						<Button
							type="submit"
							size="sm"
							variant="secondary"
							disabled={colSaving || !draft.name.trim()}
						>
							{m.workflows_renameColumnSave()}
						</Button>
						<Button
							type="button"
							size="sm"
							variant="outline"
							disabled={colSaving}
							onclick={() => removeColumn(draft.id)}
						>
							{m.workflows_deleteColumn()}
						</Button>
					</div>
				</form>
			{/each}
		</div>

		<form onsubmit={addColumn} class="border-border mt-2 flex flex-wrap items-end gap-2 rounded-lg border border-dashed p-3">
			<Field.Field class="min-w-40 flex-1">
				<Field.Label for="new-col-name">{m.workflows_addColumn()}</Field.Label>
				<Input id="new-col-name" maxlength={255} bind:value={newColName} disabled={colSaving} />
			</Field.Field>
			<Field.Field class="w-20">
				<Field.Label for="new-col-pos">{m.workflows_columnPositionLabel()}</Field.Label>
				<Input id="new-col-pos" type="number" bind:value={newColPosition} disabled={colSaving} />
			</Field.Field>
			<label class="flex items-center gap-2 pb-2 text-xs">
				<Checkbox bind:checked={newColCompleted} disabled={colSaving} />
				<span>{m.workflows_columnCompletedLabel()}</span>
			</label>
			<ColumnHandoffFields {columns} {members} disabled={colSaving} handoff={newHandoff} onChange={(input) => newHandoff = input} />
			<Button type="submit" disabled={colSaving || !newColName.trim()}>
				{m.workflows_addColumn()}
			</Button>
		</form>
		</Dialog.Content>
	</Dialog.Root>
{/if}

<!-- Manage Templates Dialog -->
{#if showManageTemplates}
	<Dialog.Root
		open
		onOpenChange={(next) => {
			if (!next) showManageTemplates = false;
		}}
	>
		<Dialog.Content class="ui-root max-h-[85dvh] overflow-y-auto sm:max-w-xl" data-testid="manage-templates-dialog">
		<Dialog.Header>
			<Dialog.Title>{m.workflows_templatesModalTitle()}</Dialog.Title>
		</Dialog.Header>
		<ErrorAlert message={templateError} onDismiss={() => (templateError = '')} />

		<div class="flex flex-wrap items-center gap-2">
			<NativeSelect.Root
				aria-label={m.workflows_selectTemplate()}
				value={selectedTemplateId}
				onchange={(e) => loadTemplateIntoForm(e.currentTarget.value)}
				class="min-w-48 flex-1"
			>
				<option value="__new__">{m.workflows_newTemplate()}</option>
				{#each templates as tpl (tpl.id)}
					<option value={tpl.id}>{tpl.name}</option>
				{/each}
			</NativeSelect.Root>
		</div>

		<form onsubmit={saveTemplate} class="flex flex-col gap-4">
			<Field.Field>
				<Field.Label for="template-name">{m.workflows_templateNameLabel()}</Field.Label>
				<Input id="template-name" maxlength={255} required bind:value={templateName} disabled={templateSaving} />
			</Field.Field>

			<div class="flex flex-col gap-2">
				<div class="flex items-center justify-between">
					<span class="text-sm font-medium">{m.workflows_templateItemsLabel()}</span>
					<Button type="button" size="sm" variant="outline" onclick={addTemplateRow}>
						{m.workflows_addTemplateItem()}
					</Button>
				</div>
				{#each templateItems as item, idx (idx)}
					<div class="border-border flex flex-col gap-2 rounded-lg border p-3">
						<div class="flex flex-wrap items-center gap-2">
							<Input
								aria-label="Template item title"
								placeholder="Task title"
								maxlength={255}
								bind:value={item.title}
								class="min-w-40 flex-1"
							/>
							<NativeSelect.Root
								aria-label="Template item column"
								bind:value={item.column_id}
							>
								{#each columns as col (col.id)}
									<option value={col.id}>{col.name}</option>
								{/each}
							</NativeSelect.Root>
							{#if templateItems.length > 1}
								<Button type="button" size="sm" variant="ghost" onclick={() => removeTemplateRow(idx)}>
									{m.common_delete()}
								</Button>
							{/if}
						</div>
						<Textarea
							aria-label="Template item description"
							rows={2}
							placeholder="Optional description"
							bind:value={item.description}
						/>
					</div>
				{/each}
			</div>

			<div class="flex justify-end gap-2">
				<Button type="button" variant="outline" onclick={() => (showManageTemplates = false)}>
					{m.common_cancel()}
				</Button>
				<Button type="submit" disabled={templateSaving || !templateName.trim()}>
					{m.workflows_saveTemplate()}
				</Button>
			</div>
		</form>
		</Dialog.Content>
	</Dialog.Root>
{/if}
