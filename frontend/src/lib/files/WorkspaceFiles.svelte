<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import FileStack from '@lucide/svelte/icons/file-stack';
	import FileText from '@lucide/svelte/icons/file-text';
	import Upload from '@lucide/svelte/icons/upload';
	import { api, type FileScope, type WorkspaceFile } from '#lib/api.ts';
	import { MAX_DOCUMENT_SIZE_BYTES } from '#lib/documents/limits.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import * as AlertDialog from '#lib/components/ui/alert-dialog/index.ts';
	import * as Dialog from '#lib/components/ui/dialog/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import { tenantRole, canWrite } from '#lib/stores/role.ts';
	import * as m from '#lib/paraglide/messages.js';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import SkeletonRows from '#lib/components/SkeletonRows.svelte';
	import FileDestination from './FileDestination.svelte';

	let { tenantId, scope }: { tenantId: string; scope?: FileScope } = $props();
	let files = $state<WorkspaceFile[]>([]);
	let loading = $state(true);
	let loadError = $state('');
	let actionError = $state('');
	let query = $state('');
	let selected = $state<FileScope | null>(null);
	let sharing = $state<WorkspaceFile | null>(null);
	let shareTo = $state<FileScope | null>(null);
	let shareError = $state('');
	let busy = $state(false);
	let notice = $state('');
	// Pending unshare kept after close: bits-ui closes the dialog before the Action handler reads it.
	let removing = $state<{ file: WorkspaceFile; destination: FileScope } | null>(null);
	type UploadResult = { file: File; message: string; failed: boolean };
	let outcomes = $state<UploadResult[]>([]);
	let mounted = true;
	let requestNumber = 0;
	let target = $derived(scope ?? selected);
	let canUpload = $derived(Boolean($tenantRole) && $canWrite('tasks'));
	let ready = $derived(canUpload && target);
	let existing = $derived(sharing?.scopes.some(s => shareTo?.type === s.type && shareTo.id === s.id));
	let shown = $derived(files.filter(file => [file.file_name, ...file.scopes.map(s => s.name)]
		.some(name => name.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase()))));
	const labels = { matter: m.files_matter, task: m.files_task };
	const audiences = { matter: m.files_matterAudience, task: m.files_taskAudience };

	onMount(() => {
		void loadFiles();
		window.addEventListener('focus', loadFiles);
		return () => window.removeEventListener('focus', loadFiles);
	});
	onDestroy(() => { mounted = false; });
	async function loadFiles() {
		const request = ++requestNumber;
		loadError = '';
		try {
			const rows = await api.listFiles(tenantId, scope);
			if (request === requestNumber && mounted) files = rows;
		} catch (err) {
			if (request !== requestNumber || !mounted) return;
			files = [];
			loadError = err instanceof Error ? err.message : m.files_loadingError();
		} finally {
			if (request === requestNumber && mounted) loading = false;
		}
	}

	async function upload(entries: File[], destination: FileScope) {
		if (busy || !entries.length || !ready) return;
		busy = true;
		notice = actionError = '';
		outcomes = entries.map(file => ({ file, message: m.files_uploading(), failed: false }));
		try {
			for (const item of outcomes) {
				if (!mounted) break;
				try {
					if (!item.file.size || item.file.size > MAX_DOCUMENT_SIZE_BYTES) throw new Error(m.documents_invalidUploadSize());
					await api.uploadFile(tenantId, destination, item.file);
					item.message = m.files_uploaded();
				} catch (err) {
					item.failed = true;
					item.message = err instanceof Error ? err.message : m.files_transferError();
				}
			}
			if (mounted) await loadFiles();
		} finally {
			busy = false;
		}
	}

	async function download(file: WorkspaceFile) {
		actionError = '';
		try {
			await api.downloadWorkspaceFile(tenantId, file);
		} catch (err) {
			actionError = err instanceof Error ? err.message : m.documents_downloadError();
		}
	}

	async function share() {
		if (!sharing || !shareTo || existing || busy || !canUpload) return;
		const destination = shareTo;
		busy = true;
		shareError = '';
		try {
			await api.shareFile(tenantId, sharing.id, destination);
			sharing = null;
			notice = m.files_shared({name: destination.name});
			await loadFiles();
		} catch (err) {
			shareError = err instanceof Error ? err.message : m.files_transferError();
		} finally {
			busy = false;
		}
	}

	async function removeShare(file: WorkspaceFile, destination: FileScope) {
		if (busy) return;
		busy = true;
		actionError = notice = '';
		try {
			await api.removeFileShare(tenantId, file.id, destination);
			notice = m.files_removed({name: destination.name});
			await loadFiles();
		} catch (err) {
			actionError = err instanceof Error ? err.message : m.files_transferError();
		} finally {
			busy = false;
			removing = null;
		}
	}
</script>

<section aria-label={scope ? m.files_attachments() : m.files_title()} class="grid min-w-0 gap-4">
	{#if scope}<h2 class="text-lg font-semibold">{m.files_attachments()}</h2>{/if}
	{#if canUpload}
		<div class="grid gap-3 rounded-lg border p-4" class:max-w-2xl={!scope}>
			{#if !scope}
				<h2 class="text-lg font-semibold">{m.files_upload()}</h2>
				<FileDestination {tenantId} bind:selected disabled={busy} />
			{/if}
			{#if ready && target}
				<label class="relative grid min-h-20 cursor-pointer place-content-center justify-items-center gap-1 rounded-lg border border-dashed p-3 text-center hover:bg-muted/50 focus-within:ring-2 focus-within:ring-ring">
					<Upload size={18} aria-hidden="true"/>
					<span class="text-sm font-medium">{m.files_drop()}</span>
					<span class="text-xs text-muted-foreground">{m.files_dropLimit()}</span>
					<Input type="file" multiple aria-label={m.files_choose()} disabled={busy} class="absolute inset-0 h-full w-full cursor-pointer opacity-0"
						ondragover={event => event.preventDefault()}
						ondrop={event => {
							event.preventDefault();
							if (target && event.dataTransfer) void upload(Array.from(event.dataTransfer.files), target);
						}}
						onchange={event => {
							const input = event.currentTarget as HTMLInputElement;
							if (input.files && target) void upload(Array.from(input.files), target);
							input.value = '';
						}}/>
				</label>
			{/if}
			{#if outcomes.length}
				<ul aria-live="polite" class="grid gap-1 text-sm">
					{#each outcomes as item, index (index)}
						<li class="wrap-anywhere" class:text-destructive={item.failed}>{item.file.name} · {item.message}</li>
					{/each}
				</ul>
			{/if}
		</div>
	{/if}

	{#if actionError}<p class="text-sm text-destructive" role="alert">{actionError}</p>{/if}
	{#if notice}<p class="text-sm" role="status">{notice}</p>{/if}
	{#if !scope && files.length}
		<Input type="search" aria-label={m.files_search()} placeholder={m.files_search()} bind:value={query}/>
	{/if}
	{#if loadError}
		<div role="alert" class="flex flex-wrap items-center gap-2"><span class="text-destructive">{loadError}</span>
			<Button size="sm" variant="outline" onclick={loadFiles}>{m.files_retry()}</Button></div>
	{:else if loading}<SkeletonRows rows={4} columns={2} />
	{:else if !shown.length}
		{#if query}
			<p class="text-muted-foreground">{m.files_noMatch()}</p>
		{:else}
			<EmptyState icon={FileStack} title={m.files_emptyTitle()} description={scope || !canUpload ? m.files_emptyScopedDesc() : m.files_emptyDesc()} compact />
		{/if}
	{:else}
		<ul class="divide-y rounded-lg border">
			{#each shown as file (file.id)}
				<li class="flex flex-wrap items-start justify-between gap-2 p-3">
					<div class="flex min-w-0 flex-1 items-start gap-2">
						<FileText aria-hidden="true" size={18} class="mt-1 shrink-0 text-muted-foreground"/>
						<div class="min-w-0">
							<button type="button" class="text-left font-medium underline-offset-2 hover:underline wrap-anywhere"
								aria-label={m.files_download({name: file.file_name})} onclick={() => download(file)}>{file.file_name}</button>
							<ul class="grid gap-1 text-xs text-muted-foreground" aria-label={m.files_currentDestinations()}>
								{#each file.scopes as placement (placement.type + placement.id)}
									<li class="wrap-anywhere">{labels[placement.type]()} · {placement.name}
										{#if placement.can_unshare && canUpload}
											<button type="button" class="ml-1 underline" disabled={busy} onclick={() => removing = { file, destination: placement }}>{m.files_removeShare()}</button>
										{/if}
									</li>
								{/each}
							</ul>
						</div>
					</div>
					{#if canUpload && file.can_share}
						<Button variant="outline" size="sm" disabled={busy} onclick={() => { shareTo = null; shareError = ''; sharing = file; }}>{m.files_share()}</Button>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}

	<Dialog.Root open={Boolean(sharing)} onOpenChange={open => { if (!open && !busy) sharing = null; }}>
		{#if sharing}
			<Dialog.Content class="max-h-[90dvh] overflow-y-auto">
				<Dialog.Header><Dialog.Title class="wrap-anywhere">{m.files_shareTitle({name: sharing.file_name})}</Dialog.Title></Dialog.Header>
				<FileDestination {tenantId} bind:selected={shareTo} disabled={busy}/>
				{#if shareTo}
					<Dialog.Description>{existing ? m.files_alreadyShared() : audiences[shareTo.type]()}</Dialog.Description>
				{/if}
				{#if shareError}<p role="alert" class="text-destructive">{shareError}</p>{/if}
				<Dialog.Footer>
					<Button variant="outline" disabled={busy} onclick={() => sharing = null}>{m.common_cancel()}</Button>
					<Button disabled={!shareTo || existing || busy} onclick={share}>{m.files_confirm()}</Button>
				</Dialog.Footer>
			</Dialog.Content>
		{/if}
	</Dialog.Root>

	<AlertDialog.Root open={Boolean(removing)} onOpenChange={open => { if (!open && !busy) removing = null; }}>
		<AlertDialog.Content>
			<AlertDialog.Header>
				<AlertDialog.Title class="wrap-anywhere">{removing ? m.files_removeConfirm({file: removing.file.file_name, destination: removing.destination.name}) : ''}</AlertDialog.Title>
			</AlertDialog.Header>
			<AlertDialog.Footer>
				<AlertDialog.Cancel disabled={busy}>{m.common_cancel()}</AlertDialog.Cancel>
				<AlertDialog.Action variant="destructive" disabled={busy} onclick={() => removing && removeShare(removing.file, removing.destination)}>{m.files_removeShare()}</AlertDialog.Action>
			</AlertDialog.Footer>
		</AlertDialog.Content>
	</AlertDialog.Root>
</section>
