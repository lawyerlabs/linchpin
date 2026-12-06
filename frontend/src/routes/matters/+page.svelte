<script lang="ts">
	import { invalidate } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type MatterWorkspaceRow, type TenantUser } from '#lib/api.ts';
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { NativeSelect } from '#lib/components/ui/native-select/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { HttpError } from '#lib/errors.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
	let editing = $state.raw<MatterWorkspaceRow | null>(null);
	let members = $state<TenantUser[]>([]);
	let membersReady = $state(false);
	let saving = $state(false);
	let failure = $state('');
	let reference = $state('');
	let date = $state('');
	let lawyer = $state('');

	function editingCurrent(row: MatterWorkspaceRow) {
		return editing === row && row.tenant_id === data.tenantId;
	}

	async function edit(row: MatterWorkspaceRow) {
		editing = row;
		reference = row.reference;
		date = row.next_key_date ?? '';
		lawyer = row.responsible_lawyer_id ?? '';
		failure = '';
		membersReady = false;
		members = [];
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
		if (!editing || !membersReady || editing.tenant_id !== data.tenantId || saving) return;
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
			await invalidate('workspace:matters');
			if (editingCurrent(row)) editing = null;
		} catch (err) {
			if (!editingCurrent(row)) return;
			if (err instanceof HttpError && err.status === 409) {
				try {
					await invalidate('workspace:matters');
					if (!editingCurrent(row)) return;
					const fresh = data.matters.find((m) => m.id === row.id);
					if (!fresh) {
						editing = null;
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

	function board(row: MatterWorkspaceRow, pending = false) {
		const query = new URLSearchParams({ tenant: row.tenant_id, matter: row.id });
		if (pending) query.set('pending_review', 'true');
		return '/boards?' + query;
	}
</script>

<svelte:head><title>{data.labels.plural}</title></svelte:head>
{#if data.tenantId === page.url.searchParams.get('tenant')}
	<div class="container flex flex-col gap-4">
		<h1>{data.labels.plural}</h1>
		<div class="max-w-full overflow-x-auto rounded-md border">
			<table class="w-full text-left">
				<caption class="sr-only">{data.labels.plural}</caption>
				<thead>
					<tr>
						<th>{data.labels.singular}</th>
						<th>{m.workspace_reference()}</th>
						<th>{m.workspace_client()}</th>
						<th>{m.workspace_stage()}</th>
						<th>{m.workspace_lawyer()}</th>
						<th>{m.workspace_keyDate()}</th>
						<th>{m.nav_workflows()}</th>
						<th>{m.workspace_reviews()}</th>
						{#if data.canManage}<th><span class="sr-only">{m.common_edit()}</span></th>{/if}
					</tr>
				</thead>
				<tbody>
					{#each data.matters as row (row.id)}
						<tr>
							<th scope="row"><a href={`/matters/${row.id}?tenant=${data.tenantId}`}>{row.name}</a>{#if row.tags?.includes('sample')} <Badge variant="secondary">{m.workspace_sample()}</Badge>{/if}</th>
							<td>{row.reference}</td>
							<td>{row.client_name}</td>
							<td>{row.stage ?? m.workspace_none()}</td>
							<td>{row.responsible_lawyer_name ?? m.workspace_unassigned()}</td>
							<td>{row.next_key_date ?? m.workspace_none()}</td>
							<td>
								<a href={board(row)} aria-label={m.workspace_tasksFor({ matter: row.name })}>
									{m.workspace_tasks()}
								</a>
							</td>
							<td>
								<a
									href={board(row, true)}
									aria-label={m.workspace_reviewLink({ count: row.outstanding_reviews, matter: row.name })}
								>
									{row.outstanding_reviews}
								</a>
							</td>
							{#if data.canManage}<td>
									<Button
										variant="outline"
										size="sm"
										aria-label={m.workspace_editRow({ matter: row.name })}
										onclick={() => edit(row)}
									>
										{m.common_edit()}
									</Button>
								</td>{/if}
						</tr>
					{:else}
						<tr>
							<td colspan={data.canManage ? 9 : 8}>
								{m.workspace_empty({ matters: data.labels.plural.toLowerCase() })}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		{#if data.canManage && editing?.tenant_id === data.tenantId && editing}
			<form class="grid max-w-xl gap-3 rounded-md border p-4" onsubmit={save}>
				<h2>{m.workspace_editRow({ matter: editing.name })}</h2>
				<Field.Field>
					<Field.Label for="matter-reference">{m.workspace_reference()}</Field.Label><Input
						id="matter-reference"
						required
						maxlength={64}
						bind:value={reference}
					/>
				</Field.Field>

				<Field.Field>
					<Field.Label for="matter-lawyer">{m.workspace_lawyer()}</Field.Label><NativeSelect
						id="matter-lawyer"
						bind:value={lawyer}
						disabled={!membersReady}
					>
						<option value="">{m.workspace_unassigned()}</option>
						{#each members as member (member.user_id)}<option value={member.user_id}>
								{member.name || member.user_id}
							</option>{/each}
					</NativeSelect>
				</Field.Field>
				<Field.Field>
					<Field.Label for="matter-date">{m.workspace_keyDate()}</Field.Label><Input
						id="matter-date"
						type="date"
						bind:value={date}
					/>
				</Field.Field>
				{#if failure}<p role="alert">{failure}</p>{/if}
				<div class="flex gap-2">
					<Button type="submit" disabled={saving || !membersReady}>{m.common_save()}</Button><Button
						type="button"
						variant="outline"
						disabled={saving}
						onclick={() => (editing = null)}
					>
						{m.common_cancel()}
					</Button>
				</div>
			</form>
		{/if}
	</div>
{/if}

<style>
	th,
	td {
		padding: 0.65rem 0.8rem;
		border-bottom: 1px solid var(--border);
	}
	a {
		text-decoration: underline;
		text-underline-offset: 0.15em;
	}
</style>
