<script lang="ts">
	import { onMount } from 'svelte';
	import type { ReviewDecision, TaskColumn, TaskReview } from '#lib/api.ts';
	import { HttpError } from '#lib/errors.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import * as m from '#lib/paraglide/messages.js';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import { Textarea } from '#lib/components/ui/textarea/index.ts';
	import type { WorkflowGateway } from './gateway';

	let {
		tenantId,
		taskId,
		gateway,
		columns,
		canEdit,
		labelFor,
		onChange,
		onDraftState,
	}: {
		tenantId: string;
		taskId: string;
		gateway: WorkflowGateway;
		columns: TaskColumn[];
		canEdit: boolean;
		labelFor: (id: string) => string;
		onChange: () => Promise<void>;
		onDraftState: (exists: boolean, undecided: boolean) => void;
	} = $props();

	let review = $state<TaskReview | null>(null);
	let draft = $derived(review?.drafts[0]);
	let decision = $derived(review?.decisions.find((d) => d.version === draft?.version));
	let error = $state('');
	let busy = $state(false);
	let editing = $state(false);
	let expectedVersion = $state(0);
	let body = $state('');
	let sources = $state('');
	let during = $state('');
	let approved = $state('');
	let changes = $state('');
	let validColumns = $derived(
		during && approved && changes && new Set([during, approved, changes]).size === 3,
	);

	$effect(() => onDraftState(Boolean(draft), Boolean(draft && !decision)));

	async function load() {
		busy = true;
		error = '';
		try {
			review = await gateway.getTaskReview(tenantId, taskId);
		} catch (e) {
			review = null;
			error = parseApiError(e);
		} finally {
			busy = false;
		}
	}
	onMount(() => {
		void load();
	});

	function edit() {
		if (editing) {
			editing = false;
			return;
		}
		expectedVersion = draft?.version ?? 0;
		body = draft?.body ?? '';
		sources = draft?.source_refs.join('\n') ?? '';
		during = draft?.review_column_id ?? '';
		approved = draft?.approved_column_id ?? '';
		changes = draft?.changes_column_id ?? '';
		editing = true;
	}

	async function save(action?: ReviewDecision) {
		if (busy || !review || (action && (!draft || !review.can_review || decision))) return;
		busy = true;
		error = '';
		try {
			if (action && draft) {
				review = await gateway.decideTaskReview(tenantId, taskId, draft.version, action);
			} else {
				review = await gateway.submitTaskDraft(tenantId, taskId, {
					expected_version: expectedVersion,
					body,
					source_refs: sources
						.split('\n')
						.map((ref) => ref.trim())
						.filter(Boolean),
					review_column_id: during,
					approved_column_id: approved,
					changes_column_id: changes,
				});
			}
			editing = false;
			await onChange();
		} catch (e) {
			if (e instanceof HttpError && [403, 404, 409].includes(e.status)) {
				review = null;
				editing = false;
			}
			error = parseApiError(e);
		} finally {
			busy = false;
		}
	}
</script>

<section aria-labelledby="draft-review-heading" class="grid gap-3">
	<h3 id="draft-review-heading" class="text-base font-semibold">{m.review_title()}</h3>
	{#if error}<ErrorAlert message={error} dismissible={false} />{/if}
	{#if !review}
		{#if busy}<p role="status">{m.review_loading()}</p>
		{:else}<Button variant="outline" onclick={load}>{m.review_reload()}</Button>{/if}
	{:else}
		{#if draft}
			<h4 class="font-semibold">{m.review_version({ version: draft.version })}</h4>
			<p class="break-words whitespace-pre-wrap">{draft.body}</p>
			{#if draft.source_refs.length}
				<h5 class="font-medium">{m.review_sources()}</h5>
				<ul class="list-disc ps-5">
					{#each draft.source_refs as ref}<li class="break-words">{ref}</li>{/each}
				</ul>
			{/if}
			{#if review.can_review && !decision && !editing}
				<div class="flex flex-wrap gap-2">
					<Button disabled={busy} onclick={() => save('approve')}
						>{m.review_approve({ version: draft.version })}</Button
					>
					<Button disabled={busy} variant="outline" onclick={() => save('request_changes')}
						>{m.review_changes()}</Button
					>
				</div>
			{/if}
		{:else}<p>{m.review_empty()}</p>{/if}
		{#if review.decisions.length}
			<h4 class="font-medium">{m.review_past()}</h4>
			<ol class="grid gap-1 text-sm">
				{#each review.decisions as entry (entry.version)}
					<li>
						{m.review_version({ version: entry.version })} · {entry.decision === 'approve'
							? m.review_approved()
							: m.review_requested()} · {labelFor(entry.reviewer_id)} ·
						<time datetime={entry.decided_at}>{new Date(entry.decided_at).toLocaleString()}</time>
					</li>
				{/each}
			</ol>
		{/if}
		{#if canEdit}
			<Button variant="outline" disabled={busy} aria-expanded={editing} onclick={edit}
				>{editing ? m.common_cancel() : draft ? m.review_revise() : m.review_new()}</Button
			>
			{#if editing}
				<form
					class="grid gap-3"
					onsubmit={(e) => {
						e.preventDefault();
						if (body.trim() && validColumns) void save();
					}}
				>
					<Field.Field
						><Field.Label for="review-body">{m.review_body()}</Field.Label><Textarea
							id="review-body"
							required
							bind:value={body}
							disabled={busy}
						/></Field.Field
					>
					<Field.Field
						><Field.Label for="review-sources">{m.review_source_input()}</Field.Label><Textarea
							id="review-sources"
							bind:value={sources}
							disabled={busy}
						/></Field.Field
					>
					{#snippet options()}
						<option value="">{m.review_choose()}</option>
						{#each columns as col (col.id)}<option value={col.id}>{col.name}</option>{/each}
					{/snippet}
					<Field.Field
						><Field.Label for="review-column">{m.review_lane()}</Field.Label><NativeSelect.Root
							id="review-column"
							bind:value={during}
							required
							disabled={busy}>{@render options()}</NativeSelect.Root
						></Field.Field
					>
					<Field.Field
						><Field.Label for="approved-column">{m.review_approved_lane()}</Field.Label><NativeSelect.Root
							id="approved-column"
							bind:value={approved}
							required
							disabled={busy}>{@render options()}</NativeSelect.Root
						></Field.Field
					>
					<Field.Field
						><Field.Label for="changes-column">{m.review_changes_lane()}</Field.Label><NativeSelect.Root
							id="changes-column"
							bind:value={changes}
							required
							disabled={busy}>{@render options()}</NativeSelect.Root
						></Field.Field
					>
					{#if during && approved && changes && !validColumns}<p>{m.review_different_columns()}</p>{/if}
					<Button type="submit" disabled={busy || !body.trim() || !validColumns}
						>{busy ? m.review_busy() : m.review_save()}</Button
					>
				</form>
			{/if}
		{/if}
	{/if}
</section>
