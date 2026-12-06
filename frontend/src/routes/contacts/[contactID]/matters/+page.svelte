<script lang="ts">
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { canWrite } from '#lib/stores/role.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import * as m from '#lib/paraglide/messages.js';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Card from '#lib/components/ui/card/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
	let name = $state('');
	let failure = $state('');
	let saving = $state(false);
	let base = $derived(
		`/contacts/${data.contact.id}/matters?tenant=${data.tenantId}`,
	);

	async function create(event: SubmitEvent) {
		event.preventDefault();
		if (saving || !name.trim()) return;
		const from = base;
		saving = true;
		failure = '';
		try {
			const matter = await api.createMatter(
				data.tenantId,
				data.contact.id,
				name.trim(),
			);
			if (from !== base) return;
			name = '';
			await goto(`${base}&matter=${matter.id}`, { refreshAll: true });
		} catch (e) {
			if (from === base) failure = parseApiError(e);
		} finally {
			saving = false;
		}
	}
</script>

<svelte:head
	><title>{data.matter?.name || m.matters_title()} · {data.contact.name}</title
	></svelte:head
>
<div class="container flex flex-col gap-4">
	<nav aria-label="Breadcrumb" class="text-muted-foreground text-sm">
		<a class="hover:text-primary" href={`/contacts?tenant=${data.tenantId}`}>{m.contacts_title()}</a> /
		<a class="hover:text-primary" href={base}>{data.contact.name}</a>
	</nav>
	{#if data.matter}
		<h1><a class="hover:text-primary" href={`/matters/${data.matter.id}?tenant=${data.tenantId}`}>{data.matter.name}</a></h1>
	{:else}
		<h1>{m.matters_title()} · {data.contact.name}</h1>
		<Card.Root>
			<Card.Content class="flex flex-col gap-3">
				{#each data.matters as matter (matter.id)}
					<p><a href={`${base}&matter=${matter.id}`}>{matter.name}</a></p>
				{:else}<p class="text-muted-foreground">{m.matters_empty()}</p>{/each}
				{#if $canWrite('contacts') && data.contact.is_active && data.contact.contact_type !== 'SUPPLIER'}
					<form onsubmit={create} class="flex flex-col gap-3">
						<Field.Field>
							<Field.Label for="matter-name">{m.matters_name()}</Field.Label>
							<Input id="matter-name" maxlength={255} required bind:value={name} />
						</Field.Field>
						<div>
							<Button type="submit" disabled={saving || !name.trim()}>{m.matters_create()}</Button>
						</div>
					</form>
				{/if}
				{#if failure}
					<Alert.Root variant="destructive">
						<Alert.Description>{failure}</Alert.Description>
					</Alert.Root>
				{/if}
			</Card.Content>
		</Card.Root>
	{/if}
</div>
