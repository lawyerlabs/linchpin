<script lang="ts">
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { canWrite, tenantMatterLabels } from '#lib/stores/role.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import * as m from '#lib/paraglide/messages.js';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Card from '#lib/components/ui/card/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { buttonVariants } from '#lib/components/ui/button/button.svelte';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
	let name = $state('');
	let failure = $state('');
	let saving = $state(false);
	let base = $derived(
		`/contacts/${data.contact.id}/matters?tenant=${data.tenantId}`,
	);
	// Lowercase for mid-sentence use, as QuickAddSheet does.
	// The layout loads the firm's labels into this store for the ?tenant= in the URL.
	let labels = $derived($tenantMatterLabels);
	let singular = $derived(labels.singular.toLocaleLowerCase());
	let plural = $derived(labels.plural.toLocaleLowerCase());
	let canCreate = $derived(
		$canWrite('contacts') && data.contact.is_active && data.contact.contact_type !== 'SUPPLIER',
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
			await goto(`/matters/${matter.id}?tenant=${data.tenantId}`, { refreshAll: true });
		} catch (e) {
			if (from === base) failure = parseApiError(e);
		} finally {
			saving = false;
		}
	}
</script>

<svelte:head
	><title>{data.matter?.name || labels.plural} · {data.contact.name}</title
	></svelte:head
>

<div class="container flex flex-col gap-6">
	{#if data.matter}
		<PageHeader
			eyebrow={data.contact.name}
			title={data.matter.name}
			backHref={base}
			backLabel={labels.plural}
		/>
		<p>
			<a
				class="text-primary underline-offset-2 hover:underline"
				href={`/matters/${data.matter.id}?tenant=${data.tenantId}`}
			>{m.contacts_mattersViewLink({ singular })}</a>
		</p>
	{:else}
		<PageHeader
			eyebrow={data.contact.name}
			title={labels.plural}
			description={m.contacts_mattersPageDesc({ plural: labels.plural })}
			backHref={`/contacts?tenant=${data.tenantId}`}
			backLabel={m.contacts_title()}
		/>

		<Card.Root class="p-0">
			{#if data.matters.length === 0}
				<div class="p-4 text-muted-foreground text-sm">{m.contacts_mattersEmpty({ matters: plural })}</div>
			{:else}
				<Table.Root class="table-mobile-cards">
					<Table.Header>
						<Table.Row>
							<Table.Head>{m.common_name()}</Table.Head>
							<Table.Head class="w-24 text-right">{m.common_actions()}</Table.Head>
						</Table.Row>
					</Table.Header>
					<Table.Body>
						{#each data.matters as matter (matter.id)}
							<Table.Row>
								<Table.Head scope="row" data-label={m.common_name()}>{matter.name}</Table.Head>
								<Table.Cell data-label={m.common_actions()} class="actions-cell text-right">
									<a
										class={buttonVariants({ variant: 'outline', size: 'sm' })}
										href={`/matters/${matter.id}?tenant=${data.tenantId}`}
										aria-label={m.contacts_mattersOpen({ name: matter.name })}
									>{m.contacts_mattersOpen({ name: matter.name })}</a>
								</Table.Cell>
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
			{/if}
		</Card.Root>

		{#if canCreate}
			<Card.Root>
				<Card.Header>
					<Card.Title>{m.contacts_mattersCreate({ singular })}</Card.Title>
				</Card.Header>
				<Card.Content>
					<form onsubmit={create} class="flex flex-col gap-3">
						<Field.Field>
							<Field.Label for="matter-name">{m.contacts_mattersName({ singular: labels.singular })}</Field.Label>
							<Input id="matter-name" maxlength={255} required bind:value={name} />
						</Field.Field>
						<div>
							<Button type="submit" disabled={saving || !name.trim()}>{saving ? m.common_loading() : m.contacts_mattersCreate({ singular })}</Button>
						</div>
						{#if failure}
							<Alert.Root variant="destructive">
								<Alert.Description>{failure}</Alert.Description>
							</Alert.Root>
						{/if}
					</form>
				</Card.Content>
			</Card.Root>
		{/if}
	{/if}
</div>
