<script lang="ts">
	import { onDestroy, tick, untrack } from 'svelte';
	import { page } from '$app/state';
	import { HttpError } from '#lib/errors.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { saveBlob } from '#lib/utils/saveBlob.ts';
	import { tenantRole } from '#lib/stores/role.ts';
	import { writableModules } from '#lib/stores/moduleWrite.ts';
	import { canWriteFinance } from '../access.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { Textarea } from '#lib/components/ui/textarea/index.ts';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import * as Table from '#lib/components/ui/table/index.ts';
	import { hstApi, type Adjustment, type Disposition, type Workpaper, type WorkpaperSource, type WorkpaperSummary } from './api.ts';

	const adjustmentLines = ['104', '107', '110', '111', '205', '405'];
	const returnLines = ['101', '103', '104', '105', '106', '107', '108', '109', '110', '111', '112', '113A', '205', '405', '113B', '113C', '114', '115'];
	type ReviewInput = Disposition & { kind: 'non-tax' | 'settlement'; number: string };
	type AdjustmentInput = Adjustment & { key: number };

	let tenantId = $derived(page.url.searchParams.get('tenant') ?? '');
	let canPrepare = $derived(canWriteFinance($tenantRole, $writableModules));
	let canManage = $derived($tenantRole === 'owner' || $tenantRole === 'admin');
	let actor = $state('');
	let summaries = $state<WorkpaperSummary[]>([]);
	let selected = $state<Workpaper>();
	let reviewId = '';
	let error = $state('');
	let loadingList = $state(false);
	let loadingReview = $state(false);
	let pending = $state<'' | 'prepare' | 'approve' | 'export'>('');
	let start = $state('');
	let end = $state('');
	let note = $state('');
	let adjustments = $state<AdjustmentInput[]>([]);
	let reviews = $state<ReviewInput[]>([]);
	let prepareHeading: HTMLHeadingElement | undefined = $state();
	let nextAdjustmentKey = 0;
	let tenantVersion = 0;
	let reviewVersion = 0;
	let listVersion = 0;

	let isPreparer = $derived(!!actor && selected?.prepared_by === actor);
	let isLatest = $derived(!!selected && !summaries.some((row) =>
		row.period_start === selected?.period_start && row.period_end === selected.period_end && row.version > selected.version));
	let mayApprove = $derived(canPrepare && canManage && !!actor && !isPreparer && isLatest &&
		selected?.status === 'draft' && selected.flags.length === 0);
	let reviewableEntries = $derived(Array.from(new Map((selected?.sources ?? [])
		.filter((line) => line.non_tax_review_digest || line.settlement_review_digest)
		.map((line) => [line.journal_entry_id, line])).values()));

	function resetPreparation() {
		start = '';
		end = '';
		adjustments = [];
		reviews = [];
	}

	function discardReview() {
		reviewVersion++;
		reviewId = '';
		loadingReview = false;
		selected = undefined;
		note = '';
	}

	$effect(() => {
		const firm = tenantId;
		untrack(() => {
			const version = ++tenantVersion;
			summaries = [];
			actor = '';
			error = '';
			pending = '';
			loadingList = false;
			discardReview();
			resetPreparation();
			if (firm) {
				void loadList(firm, version);
				void hstApi.actor().then((user) => {
					if (current(firm, version)) actor = user.id;
				}, () => {});
			}
		});
	});

	onDestroy(() => {
		tenantVersion++;
	});

	function refreshOnFocus() {
		if (tenantId && !loadingList && !pending) void loadList(tenantId, tenantVersion);
	}

	function current(firm: string, version: number) {
		return tenantId === firm && tenantVersion === version;
	}

	function accessRefused(err: unknown) {
		return err instanceof HttpError && [401, 403, 404].includes(err.status);
	}

	function clearPrivateState() {
		summaries = [];
		discardReview();
		resetPreparation();
	}

	async function loadList(firm: string, version: number) {
		const request = ++listVersion;
		loadingList = true;
		try {
			const list = await hstApi.list(firm);
			if (!current(firm, version) || request !== listVersion) return;
			summaries = list;
			if (reviewId && !list.some((row) => row.id === reviewId)) {
				discardReview();
				resetPreparation();
			}
		} catch (err) {
			if (!current(firm, version) || request !== listVersion) return;
			if (accessRefused(err)) clearPrivateState();
			error = parseApiError(err);
		} finally {
			if (current(firm, version) && request === listVersion) loadingList = false;
		}
	}

	async function openReview(id: string) {
		if (pending || !tenantId) return;
		discardReview();
		reviewId = id;
		const firm = tenantId;
		const version = tenantVersion;
		const request = reviewVersion;
		loadingReview = true;
		error = '';
		try {
			const result = await hstApi.get(firm, id);
			if (current(firm, version) && request === reviewVersion) selected = result;
		} catch (err) {
			if (!current(firm, version) || request !== reviewVersion) return;
			if (accessRefused(err)) {
				clearPrivateState();
				void loadList(firm, version);
			}
			error = parseApiError(err);
		} finally {
			if (current(firm, version) && request === reviewVersion) loadingReview = false;
		}
	}

	function revise(wp: Workpaper) {
		if (!canPrepare || pending) return;
		start = wp.period_start;
		end = wp.period_end;
		adjustments = wp.adjustments.map((item) => ({ ...item, amount: String(item.amount), key: nextAdjustmentKey++ }));
		reviews = [
			...(wp.non_tax_reviews ?? []).map((item) => dispositionInput(wp, item, 'non-tax')),
			...(wp.settlement_reviews ?? []).map((item) => dispositionInput(wp, item, 'settlement'))
		];
		void tick().then(() => prepareHeading?.focus());
	}

	function dispositionInput(wp: Workpaper, item: Disposition, kind: ReviewInput['kind']): ReviewInput {
		return { ...item, kind, number: wp.sources.find((source) => source.journal_entry_id === item.journal_entry_id)?.entry_number ?? item.journal_entry_id };
	}

	function addDisposition(wp: Workpaper, line: WorkpaperSource) {
		if (!canPrepare || pending) return;
		if (start !== wp.period_start || end !== wp.period_end) revise(wp);
		const source_digest = line.settlement_review_digest ?? line.non_tax_review_digest;
		if (!source_digest || reviews.some((item) => item.journal_entry_id === line.journal_entry_id)) return;
		reviews.push({
			kind: line.settlement_review_digest ? 'settlement' : 'non-tax',
			journal_entry_id: line.journal_entry_id,
			number: line.entry_number,
			source_digest,
			reason: '',
			evidence_reference: ''
		});
		void tick().then(() => prepareHeading?.focus());
	}

	function changePeriod() {
		// Journal digests are only valid for the version whose period they came from.
		reviews = [];
	}

	async function prepare(event: SubmitEvent) {
		event.preventDefault();
		if (!canPrepare || pending || !tenantId || !start || !end) return;
		const firm = tenantId;
		const version = tenantVersion;
		discardReview();
		error = '';
		pending = 'prepare';
		const disposition = ({ journal_entry_id, source_digest, reason, evidence_reference }: ReviewInput) =>
			({ journal_entry_id, source_digest, reason: reason.trim(), evidence_reference: evidence_reference.trim() });
		try {
			const result = await hstApi.prepare(firm, {
				period_start: start,
				period_end: end,
				method: 'regular',
				adjustments: adjustments.map(({ line, amount, reason, evidence_reference }) =>
					({ line, amount, reason: reason.trim(), evidence_reference: evidence_reference.trim() })),
				non_tax_reviews: reviews.filter((item) => item.kind === 'non-tax').map(disposition),
				settlement_reviews: reviews.filter((item) => item.kind === 'settlement').map(disposition)
			});
			if (!current(firm, version)) return;
			selected = result;
			reviewId = result.id;
			await loadList(firm, version);
		} catch (err) {
			if (!current(firm, version)) return;
			if (accessRefused(err)) clearPrivateState();
			error = parseApiError(err);
		} finally {
			if (current(firm, version)) pending = '';
		}
	}

	async function reviewAction(action: 'approve' | 'export', event?: SubmitEvent) {
		event?.preventDefault();
		const wp = selected;
		const firm = tenantId;
		const version = tenantVersion;
		const request = reviewVersion;
		if (!wp || !firm || pending || (action === 'approve' && (!mayApprove || !note.trim()))) return;
		error = '';
		pending = action;
		const stillViewing = () => current(firm, version) && request === reviewVersion && selected?.id === wp.id;
		try {
			if (action === 'export') {
				const file = await hstApi.export(firm, wp.id);
				if (stillViewing()) saveBlob(file, `hst-${wp.period_start}-${wp.period_end}-v${wp.version}.csv`);
			} else {
				const approved = await hstApi.approve(firm, wp.id, note.trim());
				if (!stillViewing()) return;
				selected = approved;
				note = '';
				await loadList(firm, version);
			}
		} catch (err) {
			if (!stillViewing()) return;
			if (accessRefused(err)) {
				clearPrivateState();
				void loadList(firm, version);
			}
			error = parseApiError(err);
		} finally {
			if (current(firm, version)) pending = '';
		}
	}
</script>

<svelte:window onfocus={refreshOnFocus} />

<section class="mx-auto max-w-6xl space-y-6 px-4 py-6">
	<header class="space-y-1">
		<h1 class="text-2xl font-semibold">GST/HST workpapers</h1>
		<p class="text-sm text-muted-foreground">Prepare and review Canadian regular-method workpapers before filing.</p>
	</header>

	{#if error}
		<Alert.Root variant="destructive"><Alert.Description>{error}</Alert.Description></Alert.Root>
	{/if}

	{#if canPrepare}
		<form class="space-y-4 rounded-lg border p-4" aria-labelledby="hst-prepare-heading" onsubmit={prepare}>
			<h2 id="hst-prepare-heading" bind:this={prepareHeading} tabindex="-1" class="text-lg font-semibold">Prepare a workpaper</h2>
			<fieldset disabled={!!pending} class="space-y-4">
				<div class="grid gap-3 sm:grid-cols-2">
					<label class="grid gap-1 text-sm">Period start <Input type="date" required bind:value={start} onchange={changePeriod} /></label>
					<label class="grid gap-1 text-sm">Period end <Input type="date" required min={start || undefined} bind:value={end} onchange={changePeriod} /></label>
				</div>
				{#each adjustments as item, i (item.key)}
					<fieldset class="grid gap-3 rounded border p-3 sm:grid-cols-2">
						<legend class="px-1 text-sm font-medium">Adjustment {i + 1}</legend>
						<label class="grid gap-1 text-sm">
							Return line
							<NativeSelect.Root bind:value={item.line}>
								{#each adjustmentLines as line (line)}<NativeSelect.Option value={line}>{line}</NativeSelect.Option>{/each}
							</NativeSelect.Root>
						</label>
						<label class="grid gap-1 text-sm">Amount <Input type="text" inputmode="decimal" pattern="[0-9]+([.][0-9][0-9]?)?" required bind:value={item.amount} /></label>
						<label class="grid gap-1 text-sm">Reason <Input required bind:value={item.reason} /></label>
						<label class="grid gap-1 text-sm">Evidence reference <Input required bind:value={item.evidence_reference} /></label>
						<Button type="button" variant="outline" class="w-fit" onclick={() => (adjustments = adjustments.filter((row) => row.key !== item.key))}>Remove adjustment</Button>
					</fieldset>
				{/each}
				{#each reviews as item (item.journal_entry_id)}
					<fieldset class="grid gap-3 rounded border p-3 sm:grid-cols-2">
						<legend class="px-1 text-sm font-medium">{item.number} · {item.kind === 'settlement' ? 'Settlement review' : 'Non-tax journal review'}</legend>
						<label class="grid gap-1 text-sm">Reason <Input required bind:value={item.reason} /></label>
						<label class="grid gap-1 text-sm">Evidence reference <Input required bind:value={item.evidence_reference} /></label>
						<Button type="button" variant="outline" class="w-fit" onclick={() => (reviews = reviews.filter((row) => row.journal_entry_id !== item.journal_entry_id))}>Remove journal review</Button>
					</fieldset>
				{/each}
				<div class="flex flex-wrap gap-2">
					<Button type="button" variant="outline" onclick={() => adjustments.push({ key: nextAdjustmentKey++, line: '104', amount: '', reason: '', evidence_reference: '' })}>Add adjustment</Button>
					<Button type="submit" disabled={!start || !end || end < start || !!pending}>Prepare workpaper</Button>
				</div>
			</fieldset>
		</form>
	{/if}

	<section aria-labelledby="hst-workpapers-heading" class="space-y-2">
		<h2 id="hst-workpapers-heading" class="text-lg font-semibold">Workpapers</h2>
		{#if loadingList}
			<p role="status">Loading workpapers…</p>
		{:else if summaries.length === 0 && !error}
			<p class="text-sm text-muted-foreground">No workpapers yet.</p>
		{:else if summaries.length}
			<Table.Root>
				<Table.Header><Table.Row>
					<Table.Head>Period</Table.Head><Table.Head>Version</Table.Head><Table.Head>Status</Table.Head><Table.Head>Review</Table.Head>
				</Table.Row></Table.Header>
				<Table.Body>
					{#each summaries as row (row.id)}
						<Table.Row>
							<Table.Cell>{row.period_start} to {row.period_end}</Table.Cell>
							<Table.Cell>{row.version}</Table.Cell>
							<Table.Cell>{row.status === 'approved' ? 'Approved' : 'Draft'}</Table.Cell>
							<Table.Cell><Button variant="outline" size="sm" disabled={!!pending} onclick={() => openReview(row.id)} aria-label={`Review ${row.period_end}, version ${row.version}`}>Review</Button></Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		{/if}
	</section>

	{#if loadingReview}<p role="status">Loading workpaper…</p>{/if}
	{#if selected}
		{@const wp = selected}
		<section aria-labelledby="hst-review-heading" class="space-y-4 rounded-lg border p-4">
			<header class="space-y-2">
				<h2 id="hst-review-heading" class="text-lg font-semibold">{wp.period_start} to {wp.period_end} · Version {wp.version}</h2>
				<p class="text-sm text-muted-foreground">{wp.status === 'approved' ? 'Approved' : 'Draft'} · {wp.method === 'regular' ? 'Regular method' : wp.method}</p>
				{#if wp.review_note}<p class="text-sm"><strong>Review note</strong> {wp.review_note}</p>{/if}
				<div class="flex flex-wrap gap-2">
					<Button variant="outline" disabled={!!pending} onclick={() => reviewAction('export')}>{wp.status === 'approved' ? 'Export CSV' : 'Export draft CSV'}</Button>
					{#if canPrepare && wp.status === 'draft'}
						<Button variant="outline" disabled={!!pending} onclick={() => revise(wp)}>Use details for new version</Button>
					{/if}
				</div>
			</header>

			{#if wp.flags.length}
				<Alert.Root>
					<Alert.Title>Items to resolve before approval</Alert.Title>
					<Alert.Description>
						<ul class="list-disc space-y-1 pl-4">
							{#each wp.flags as flag (flag)}<li>{flag}</li>{/each}
						</ul>
						{#if wp.flagged_invoice_ids?.length}
							<ul class="mt-2 space-y-1">
								{#each wp.flagged_invoice_ids as id (id)}
									<li><a class="underline" href={`/finance/invoices/${encodeURIComponent(id)}?tenant=${encodeURIComponent(tenantId)}`}>Open invoice {id}</a></li>
								{/each}
							</ul>
						{/if}
					</Alert.Description>
				</Alert.Root>
			{/if}

			{#if canPrepare && wp.status === 'draft' && reviewableEntries.length}
				<section class="space-y-2" aria-labelledby="hst-journal-review-heading">
					<h3 id="hst-journal-review-heading" class="font-semibold">Journal reviews for the next version</h3>
					<div class="flex flex-wrap gap-2">
						{#each reviewableEntries as source (source.journal_entry_id)}
							<Button size="sm" variant="outline" disabled={!!pending || (start === wp.period_start && end === wp.period_end && reviews.some((item) => item.journal_entry_id === source.journal_entry_id))}
								onclick={() => addDisposition(wp, source)}>Review journal {source.entry_number}</Button>
						{/each}
					</div>
				</section>
			{/if}

			<div class="grid gap-4 lg:grid-cols-[minmax(11rem,1fr)_minmax(0,3fr)]">
				<section aria-labelledby="hst-lines-heading">
					<h3 id="hst-lines-heading" class="mb-2 font-semibold">Return lines</h3>
					<Table.Root>
						<Table.Header><Table.Row><Table.Head>Line</Table.Head><Table.Head class="text-right">Amount</Table.Head></Table.Row></Table.Header>
						<Table.Body>
							{#each returnLines as line (line)}
								{#if wp.lines[line] !== undefined}
									<Table.Row><Table.Cell>{line}</Table.Cell><Table.Cell class="text-right tabular-nums">{String(wp.lines[line])}</Table.Cell></Table.Row>
								{/if}
							{/each}
						</Table.Body>
					</Table.Root>
				</section>
				<section class="min-w-0" aria-labelledby="hst-sources-heading">
					<h3 id="hst-sources-heading" class="mb-2 font-semibold">Journal and statement sources</h3>
					{#if wp.sources.length === 0}
						<p class="text-sm text-muted-foreground">No ledger sources in this workpaper.</p>
					{:else}
						<Table.Root>
							<Table.Header><Table.Row>
								<Table.Head>Entry</Table.Head><Table.Head>Date</Table.Head><Table.Head>Account</Table.Head>
								<Table.Head>Tax code</Table.Head><Table.Head>Source currency</Table.Head><Table.Head>Amount basis</Table.Head><Table.Head class="text-right">Debit</Table.Head><Table.Head class="text-right">Credit</Table.Head>
								<Table.Head>Return line</Table.Head><Table.Head class="text-right">Base contribution</Table.Head>
							</Table.Row></Table.Header>
							<Table.Body>
								{#each wp.sources as row (`${row.source_type}:${row.source_id}:${row.journal_line_id}`)}
									<Table.Row>
										<Table.Cell>{row.entry_number || 'Statement row'}</Table.Cell><Table.Cell>{row.entry_date}</Table.Cell>
										<Table.Cell>{row.account_code}</Table.Cell><Table.Cell>{row.tax_code || '—'}</Table.Cell><Table.Cell>{row.currency || '—'}</Table.Cell><Table.Cell>{row.source_type === 'UNRESOLVED_BANK' ? 'Statement currency' : 'Base currency'}</Table.Cell>
										<Table.Cell class="text-right tabular-nums">{String(row.debit)}</Table.Cell>
										<Table.Cell class="text-right tabular-nums">{String(row.credit)}</Table.Cell>
										<Table.Cell>{row.return_line || '—'}</Table.Cell>
										<Table.Cell class="text-right tabular-nums">{row.return_line ? String(row.contribution) : '—'}</Table.Cell>
									</Table.Row>
								{/each}
							</Table.Body>
						</Table.Root>
					{/if}
					{#if wp.adjustments.length}
						<h4 class="mt-4 font-medium">Manual adjustments</h4>
						<ul class="list-disc space-y-1 pl-4 text-sm">
							{#each wp.adjustments as item (`${item.line}:${item.evidence_reference}`)}
								<li>Line {item.line} · {String(item.amount)} · {item.reason} · Evidence {item.evidence_reference}</li>
							{/each}
						</ul>
					{/if}
					{#if wp.non_tax_reviews?.length || wp.settlement_reviews?.length}
						<h4 class="mt-4 font-medium">Documented journal reviews</h4>
						<ul class="list-disc space-y-1 pl-4 text-sm">
							{#each [...(wp.non_tax_reviews ?? []), ...(wp.settlement_reviews ?? [])] as item (item.journal_entry_id)}
								<li>{wp.sources.find((source) => source.journal_entry_id === item.journal_entry_id)?.entry_number ?? 'Journal'} · {item.reason} · Evidence {item.evidence_reference}</li>
							{/each}
						</ul>
					{/if}
				</section>
			</div>

			{#if mayApprove}
				<form class="space-y-2 border-t pt-4" onsubmit={(event) => reviewAction('approve', event)}>
					<label class="grid gap-1 text-sm">
						Approval note
						<Textarea required rows={3} bind:value={note} disabled={!!pending} />
					</label>
					<Button type="submit" disabled={!!pending || !note.trim()}>Approve workpaper</Button>
				</form>
			{:else if canManage && wp.status === 'draft' && isPreparer}
				<p class="text-sm text-muted-foreground">Another owner or administrator must approve this workpaper.</p>
			{:else if canManage && wp.status === 'draft' && !isLatest}
				<p class="text-sm text-muted-foreground">Review the latest version for this reporting period.</p>
			{/if}
		</section>
	{/if}
</section>
