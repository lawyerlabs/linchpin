<script lang="ts">
	/** Create-organization dialog shared by the app shell and the Today empty state. */
	import { api, type Tenant } from '#lib/api.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as Dialog from '#lib/components/ui/dialog/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { Label } from '#lib/components/ui/label/index.ts';
	import { NativeSelect } from '#lib/components/ui/native-select/index.ts';
	import { Spinner } from '#lib/components/ui/spinner/index.ts';
	import * as m from '#lib/paraglide/messages.js';

	let { open = $bindable(false), oncreated }: { open?: boolean; oncreated: (tenant: Tenant) => void | Promise<void> } = $props();

	let name = $state('');
	let slug = $state('');
	let vertical = $state('');
	let error = $state('');
	let isCreating = $state(false);

	function close() {
		open = false;
		error = '';
		vertical = '';
	}

	function generateSlug() {
		slug = name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
	}

	async function create(e: Event) {
		e.preventDefault();
		error = '';
		isCreating = true;
		try {
			const tenant = await api.createTenant(name, slug, undefined, vertical || undefined);
			name = '';
			slug = '';
			vertical = '';
			open = false;
			await oncreated(tenant);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			isCreating = false;
		}
	}
</script>

<Dialog.Root bind:open onOpenChange={(isOpen) => { if (!isOpen) error = ''; }}>
	<Dialog.Content class="max-h-dvh overflow-y-auto sm:max-w-lg">
		<Dialog.Title>{m.modal_createOrganization()}</Dialog.Title>

		{#if error}
			<Alert.Root variant="destructive" role="alert" class="mb-3">
				<Alert.Description>{error}</Alert.Description>
			</Alert.Root>
		{/if}

		<form onsubmit={create}>
			<Field.Field class="mb-3">
				<Label for="create-org-name">{m.modal_organizationName()}</Label>
				<Input
					type="text"
					id="create-org-name"
					autofocus
					bind:value={name}
					oninput={generateSlug}
					required
					maxlength={120}
					placeholder="My Firm"
				/>
			</Field.Field>

			<Field.Field class="mb-3">
				<Label for="create-org-slug">{m.modal_urlIdentifier()}</Label>
				<Input
					type="text"
					id="create-org-slug"
					bind:value={slug}
					required
					pattern="[a-z0-9][a-z0-9-]*[a-z0-9]"
					placeholder="my-firm"
				/>
				<small>{m.onb_identifierHelp()}</small>
			</Field.Field>

			<Field.Field class="mb-3">
				<Label for="create-org-vertical">Industry (optional)</Label>
				<NativeSelect class="w-full" id="create-org-vertical" bind:value={vertical}>
					<option value="">General</option>
					<option value="professional-services">Professional Services</option>
					<option value="product-business">Product Business</option>
				</NativeSelect>
			</Field.Field>

			<div class="mt-4 flex flex-wrap justify-end gap-2 max-md:flex-col-reverse">
				<Button variant="outline" type="button" disabled={isCreating} onclick={close}>
					{m.common_cancel()}
				</Button>
				<Button type="submit" disabled={isCreating}>
					{#if isCreating}
						<Spinner class="mr-2 size-4" aria-hidden="true" />
						{m.onb_creating()}
					{:else}
						{m.modal_createOrganization()}
					{/if}
				</Button>
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>
