<script lang="ts">
	import { Badge } from '#lib/components/ui/badge/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as Card from '#lib/components/ui/card/index.ts';
	import * as Dialog from '#lib/components/ui/dialog/index.ts';
	import * as Field from '#lib/components/ui/field/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as Select from '#lib/components/ui/select/index.ts';
	import { Separator } from '#lib/components/ui/separator/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import * as Tabs from '#lib/components/ui/tabs/index.ts';
	import { Toaster } from '#lib/components/ui/sonner/index.ts';
	import { toast } from 'svelte-sonner';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import SkeletonRows from '#lib/components/SkeletonRows.svelte';
	import FileQuestion from '@lucide/svelte/icons/file-question';

	type Status = 'paid' | 'sent' | 'overdue' | 'draft' | 'pending';
	const invoices: { no: string; client: string; due: string; amount: string; status: Status }[] = [
		{ no: 'INV-2026-0141', client: 'Northwind Holdings', due: '2026-12-15', amount: '4 250.00', status: 'sent' },
		{ no: 'INV-2026-0140', client: 'Acme Legal Services', due: '2026-11-30', amount: '1 980.00', status: 'paid' },
		{ no: 'INV-2026-0139', client: 'Globex Ltd', due: '2026-11-10', amount: '7 600.00', status: 'overdue' },
		{ no: 'INV-2026-0138', client: 'Initech Inc', due: '2026-12-20', amount: '320.00', status: 'pending' },
		{ no: 'INV-2026-0137', client: 'Umbrella Corp', due: '—', amount: '12 400.00', status: 'draft' }
	];
	const badgeVariant = {
		paid: 'success',
		sent: 'info',
		overdue: 'destructive',
		draft: 'secondary',
		pending: 'pending'
	} as const;

	let currency = $state('EUR');
	let dialogOpen = $state(false);
</script>

<svelte:head><title>UI sample (dev)</title></svelte:head>

<div class="ui-root mx-auto flex max-w-5xl flex-col gap-8 p-6">
	<header class="flex flex-col gap-1">
		<h1 class="text-2xl font-semibold">shadcn-svelte sample</h1>
		<p class="text-muted-foreground text-sm">
			Dev-only page (/dev/ui). Linchpin tokens on shadcn components, next to the legacy styles.
		</p>
	</header>

	<section class="flex flex-col gap-3">
		<h2 class="text-lg font-semibold">Buttons</h2>
		<div class="flex flex-wrap items-center gap-2">
			<Button>Create invoice</Button>
			<Button variant="secondary">Secondary</Button>
			<Button variant="outline">Outline</Button>
			<Button variant="ghost">Ghost</Button>
			<Button variant="destructive">Void</Button>
			<Button variant="link">Link</Button>
			<Button disabled>Disabled</Button>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			<span class="text-muted-foreground w-20 text-xs">Legacy</span>
			<button class="btn btn-primary">Create invoice</button>
			<button class="btn btn-secondary">Secondary</button>
		</div>
	</section>

	<section class="flex flex-col gap-3">
		<h2 class="text-lg font-semibold">Status badges</h2>
		<div class="flex flex-wrap gap-2">
			<Badge variant="success">Paid</Badge>
			<Badge variant="info">Sent</Badge>
			<Badge variant="warning">Partially paid</Badge>
			<Badge variant="pending">Pending approval</Badge>
			<Badge variant="destructive">Overdue</Badge>
			<Badge variant="secondary">Draft</Badge>
			<Badge variant="outline">Outline</Badge>
		</div>
	</section>

	<Tabs.Root value="list">
		<Tabs.List>
			<Tabs.Trigger value="list">Invoice list</Tabs.Trigger>
			<Tabs.Trigger value="form">Invoice form</Tabs.Trigger>
		</Tabs.List>

		<Tabs.Content value="list">
			<Card.Root>
				<Card.Header>
					<Card.Title>Invoices</Card.Title>
					<Card.Description>Sample data. Read-only.</Card.Description>
				</Card.Header>
				<Card.Content>
					<Table.Root>
						<Table.Header>
							<Table.Row>
								<Table.Head>Number</Table.Head>
								<Table.Head>Client</Table.Head>
								<Table.Head>Due</Table.Head>
								<Table.Head>Status</Table.Head>
								<Table.Head class="text-right">Amount (EUR)</Table.Head>
							</Table.Row>
						</Table.Header>
						<Table.Body>
							{#each invoices as inv (inv.no)}
								<Table.Row>
									<Table.Cell class="font-mono">{inv.no}</Table.Cell>
									<Table.Cell>{inv.client}</Table.Cell>
									<Table.Cell>{inv.due}</Table.Cell>
									<Table.Cell>
										<Badge variant={badgeVariant[inv.status]} class="capitalize">{inv.status}</Badge>
									</Table.Cell>
									<Table.Cell class="text-right font-mono tabular-nums">{inv.amount}</Table.Cell>
								</Table.Row>
							{/each}
						</Table.Body>
					</Table.Root>
				</Card.Content>
			</Card.Root>
		</Tabs.Content>

		<Tabs.Content value="form">
			<Card.Root>
				<Card.Header>
					<Card.Title>New invoice</Card.Title>
					<Card.Description>Nothing is saved from this page.</Card.Description>
				</Card.Header>
				<Card.Content>
					<form class="flex flex-col gap-4" onsubmit={(e) => e.preventDefault()}>
						<Field.Group>
							<Field.Field>
								<Field.Label for="client">Client</Field.Label>
								<Input id="client" placeholder="Northwind Holdings" />
							</Field.Field>
							<div class="grid grid-cols-2 gap-4">
								<Field.Field>
									<Field.Label for="due">Due date</Field.Label>
									<Input id="due" type="date" />
								</Field.Field>
								<Field.Field>
									<Field.Label for="currency">Currency</Field.Label>
									<Select.Root type="single" bind:value={currency}>
										<Select.Trigger id="currency" class="w-full">{currency}</Select.Trigger>
										<Select.Content>
											<Select.Item value="EUR">EUR</Select.Item>
											<Select.Item value="USD">USD</Select.Item>
											<Select.Item value="CAD">CAD</Select.Item>
										</Select.Content>
									</Select.Root>
								</Field.Field>
							</div>
							<Field.Field data-invalid="true">
								<Field.Label for="amount">Amount</Field.Label>
								<Input id="amount" value="-5" aria-invalid="true" />
								<Field.Error>Amount must be greater than zero.</Field.Error>
							</Field.Field>
						</Field.Group>
						<Separator />
						<div class="flex justify-end gap-2">
							<Button variant="outline" type="button" onclick={() => (dialogOpen = true)}>Discard</Button>
							<Button type="submit" onclick={() => toast.success('Invoice saved (sample only)')}>Save</Button>
						</div>
					</form>
				</Card.Content>
			</Card.Root>
		</Tabs.Content>
	</Tabs.Root>

	<!-- ── Shared page patterns ───────────────────────────────────────────── -->
	<section class="flex flex-col gap-3">
		<h2 class="text-lg font-semibold">PageHeader</h2>
		<PageHeader
			title="Invoices"
			description="Review billing activity and send documents from one place."
			backHref="/dashboard"
			backLabel="Back to dashboard"
		>
			{#snippet actions()}
				<Button variant="outline">Import</Button>
				<Button>New invoice</Button>
			{/snippet}
		</PageHeader>
	</section>

	<section class="flex flex-col gap-3">
		<h2 class="text-lg font-semibold">EmptyState</h2>
		<EmptyState
			icon={FileQuestion}
			title="No invoices yet"
			description="Create your first invoice to start billing clients."
			action={{ label: 'New invoice', onclick: () => toast.info('New invoice (sample)') }}
		/>
		<Card.Root>
			<Card.Header><Card.Title>Compact (in-card)</Card.Title></Card.Header>
			<Card.Content>
				<EmptyState compact icon={FileQuestion} title="No results" description="Adjust your filters to see invoices." />
			</Card.Content>
		</Card.Root>
	</section>

	<section class="flex flex-col gap-3">
		<h2 class="text-lg font-semibold">SkeletonRows</h2>
		<SkeletonRows rows={4} columns={3} />
	</section>

	<section class="flex flex-col gap-3">
		<h2 class="text-lg font-semibold">Legacy form controls (unchanged)</h2>
		<div class="card flex flex-col gap-3">
			<div class="form-group">
				<label class="label" for="legacy-client">Client</label>
				<input class="input" id="legacy-client" placeholder="Northwind Holdings" />
			</div>
		</div>
	</section>

	<Dialog.Root bind:open={dialogOpen}>
		<Dialog.Content>
			<Dialog.Header>
				<Dialog.Title>Discard this invoice?</Dialog.Title>
				<Dialog.Description>Unsaved changes will be lost.</Dialog.Description>
			</Dialog.Header>
			<Dialog.Footer>
				<Button variant="outline" onclick={() => (dialogOpen = false)}>Keep editing</Button>
				<Button variant="destructive" onclick={() => (dialogOpen = false)}>Discard</Button>
			</Dialog.Footer>
		</Dialog.Content>
	</Dialog.Root>

	<Toaster />
</div>
