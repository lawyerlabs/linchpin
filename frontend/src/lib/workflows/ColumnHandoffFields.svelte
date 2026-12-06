<script lang="ts">
	import type { TaskColumn, TaskColumnHandoffInput } from '#lib/api.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import { Textarea } from '#lib/components/ui/textarea/index.ts';
	import * as m from '#lib/paraglide/messages.js';
	import type { AssignableMember } from './gateway';

	let { handoff, members, columns, columnId, disabled, onChange }: {
		handoff?: TaskColumn['handoff'];
		members: AssignableMember[];
		columns: TaskColumn[];
		columnId?: string;
		disabled: boolean;
		onChange: (input: TaskColumnHandoffInput) => void;
	} = $props();
	const id = $props.id();
	let member = $derived(members.find((item) => item.user_id === handoff?.handler_id));
	let original = $derived(columns.find((c) => c.id === columnId)?.handoff);
	let stored = $derived(original?.handler_id === handoff?.handler_id ? original : undefined);
	let isAgent = $derived((member?.role ?? stored?.handler_role) === 'agent');
	const routes = [
		{ key: 'review_column_id', label: m.review_lane },
		{ key: 'next_column_id', label: m.review_approved_lane },
		{ key: 'back_column_id', label: m.review_changes_lane }
	] as const;

	function update(field: keyof TaskColumnHandoffInput, value: string) {
		const { handler_id, instructions, review_column_id, next_column_id, back_column_id } = handoff ?? {};
		onChange({ handler_id, instructions, review_column_id, next_column_id, back_column_id, [field]: value });
	}
</script>

<fieldset {disabled} class="grid w-full min-w-0 gap-2">
	<legend class="mb-1 text-sm font-medium">{m.handoff_title()}</legend>
	<Field.Field>
		<Field.Label for={id + '-handler'}>{m.handoff_handler()}</Field.Label>
		<NativeSelect.Root id={id + '-handler'} class="w-full" value={handoff?.handler_id ?? ''}
			onchange={(e) => onChange(e.currentTarget.value ? { handler_id: e.currentTarget.value } : {})}>
			<option value="">{m.workspace_none()}</option>
			{#if handoff?.handler_id && !member}
				<option value={handoff.handler_id}>{stored?.handler_name || handoff.handler_id}</option>
			{/if}
			{#each members as option (option.user_id)}
				<option value={option.user_id}>{option.role === 'agent' ? m.handoff_agentOption({ name: option.label }) : option.label}</option>
			{/each}
		</NativeSelect.Root>
	</Field.Field>
	{#if handoff?.handler_id}
		<Field.Field>
			<Field.Label for={id + '-instructions'}>{m.handoff_instructions()}</Field.Label>
			<Textarea id={id + '-instructions'} rows={2} value={handoff?.instructions ?? ''} oninput={(e) => update('instructions', e.currentTarget.value)} />
		</Field.Field>
		{#each routes as route (route.key)}
			<Field.Field>
				<Field.Label for={id + route.key}>{route.label()}</Field.Label>
				<NativeSelect.Root id={id + route.key} class="w-full" required={isAgent} value={handoff?.[route.key] ?? ''}
					onchange={(e) => update(route.key, e.currentTarget.value)}>
					<option value="">{m.review_choose()}</option>
					{#each columns as col (col.id)}
						<option value={col.id} disabled={isAgent && (
							(route.key === 'review_column_id' && col.id === columnId) ||
							routes.some((other) => other.key !== route.key && handoff?.[other.key] === col.id)
						)}>{col.name}</option>
					{/each}
				</NativeSelect.Root>
			</Field.Field>
		{/each}
	{/if}
</fieldset>
