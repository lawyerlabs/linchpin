<!--
	Edit sheet for a matter's reference, responsible lawyer and next key date. Used by the matters
	list and the matter page. Call edit(row) to open it; refresh() reloads and returns the current row.
-->
<script lang="ts">
	import { api, type MatterWorkspaceRow, type TenantUser } from '#lib/api.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { NativeSelect } from '#lib/components/ui/native-select/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import * as Sheet from '#lib/components/ui/sheet/index.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { HttpError } from '#lib/errors.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';

	let { tenantId, refresh }: { tenantId: string; refresh: (id: string) => Promise<MatterWorkspaceRow | undefined> } =
		$props();

	let editing = $state.raw<MatterWorkspaceRow | null>(null);
	let sheetOpen = $state(false);
	let members = $state<TenantUser[]>([]);
	let membersReady = $state(false);
	let saving = $state(false);
	let failure = $state('');
	let reference = $state('');
	let date = $state('');
	let lawyer = $state('');

	// Close when the tenant changes under an open sheet.
	$effect(() => {
		if (editing && editing.tenant_id !== tenantId) {
			sheetOpen = false;
			editing = null;
		}
	});

	function editingCurrent(row: MatterWorkspaceRow) {
		return editing === row && row.tenant_id === tenantId;
	}

	export async function edit(row: MatterWorkspaceRow) {
		editing = row;
		reference = row.reference;
		date = row.next_key_date ?? '';
		lawyer = row.responsible_lawyer_id ?? '';
		failure = '';
		membersReady = false;
		members = [];
		sheetOpen = true;
		try {
			const [users, access] = await Promise.all([
				api.listTenantUsers(row.tenant_id),
				api.getMatterAccess(row.tenant_id, row.id),
			]);
			if (!editingCurrent(row)) return;
			members = users.filter(
				(u) =>
					u.is_active &&
					u.role !== 'viewer' &&
					u.role !== 'agent' &&
					(!access.restricted || u.role === 'owner' || access.user_ids.includes(u.user_id)),
			);
			membersReady = true;
		} catch (err) {
			if (editingCurrent(row)) failure = parseApiError(err);
		}
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (!editing || !membersReady || editing.tenant_id !== tenantId || saving) return;
		const row = editing;
		saving = true;
		failure = '';
		try {
			await api.setMatterMetadata(row.tenant_id, row.id, {
				reference,
				next_key_date: date || null,
				responsible_lawyer_id: lawyer || null,
				practice_area: row.practice_area,
				expected: {
					reference: row.reference,
					next_key_date: row.next_key_date,
					responsible_lawyer_id: row.responsible_lawyer_id,
					practice_area: row.practice_area,
				},
			});
			if (!editingCurrent(row)) return;
			await refresh(row.id);
			if (editingCurrent(row)) sheetOpen = false;
			// editing cleared after close animation via onOpenChangeComplete
		} catch (err) {
			if (!editingCurrent(row)) return;
			if (err instanceof HttpError && err.status === 409) {
				try {
					const fresh = await refresh(row.id);
					if (!editingCurrent(row)) return;
					if (!fresh) {
						sheetOpen = false;
						return;
					}
					if (
						fresh.reference !== row.reference ||
						fresh.responsible_lawyer_id !== row.responsible_lawyer_id ||
						fresh.next_key_date !== row.next_key_date ||
						fresh.practice_area !== row.practice_area
					) {
						await edit(fresh);
						if (editingCurrent(fresh) && membersReady) failure = parseApiError(err);
						return;
					}
				} catch (refreshError) {
					membersReady = false;
					failure = parseApiError(refreshError);
					return;
				}
			}
			if (editingCurrent(row)) failure = parseApiError(err);
		} finally {
			saving = false;
		}
	}

	// ignore close requests (Esc/overlay) while saving
	function setSheetOpen(open: boolean) {
		if (!open && saving) return;
		sheetOpen = open;
	}
</script>

{#if editing?.tenant_id === tenantId}
	<Sheet.Root
		bind:open={() => sheetOpen, setSheetOpen}
		onOpenChangeComplete={(open) => { if (!open) editing = null; }}
	>
		<Sheet.Content side="right">
			<Sheet.Header>
				<Sheet.Title>{m.workspace_editRow({ matter: editing.name })}</Sheet.Title>
				<Sheet.Description>{editing.reference} · {editing.client_name ?? ''}</Sheet.Description>
			</Sheet.Header>
			<form class="flex flex-col gap-4 p-4" onsubmit={save}>
				<Field.Field>
					<Field.Label for="matter-reference">{m.workspace_reference()}</Field.Label>
					<Input id="matter-reference" required maxlength={64} bind:value={reference} />
				</Field.Field>
				<Field.Field>
					<Field.Label for="matter-lawyer">{m.workspace_lawyer()}</Field.Label>
					<NativeSelect id="matter-lawyer" bind:value={lawyer} disabled={!membersReady}>
						<option value="">{m.workspace_unassigned()}</option>
						{#each members as member (member.user_id)}
							<option value={member.user_id}>{member.name || member.user_id}</option>
						{/each}
					</NativeSelect>
				</Field.Field>
				<Field.Field>
					<Field.Label for="matter-date">{m.workspace_keyDate()}</Field.Label>
					<Input id="matter-date" type="date" bind:value={date} />
				</Field.Field>
				{#if failure}<p role="alert" class="text-sm text-destructive">{failure}</p>{/if}
				<Sheet.Footer>
					<Button type="submit" disabled={saving || !membersReady}>{m.common_save()}</Button>
					<Button type="button" variant="outline" disabled={saving} onclick={() => { sheetOpen = false; }}>
						{m.common_cancel()}
					</Button>
				</Sheet.Footer>
			</form>
		</Sheet.Content>
	</Sheet.Root>
{/if}
