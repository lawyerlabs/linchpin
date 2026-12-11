<script lang="ts">
	import { Checkbox } from "#lib/components/ui/checkbox/index.js";
  import * as Alert from "#lib/components/ui/alert/index.js";
  import * as AlertDialog from "#lib/components/ui/alert-dialog/index.js";
  import * as Card from "#lib/components/ui/card/index.js";
  import * as Dialog from "#lib/components/ui/dialog/index.js";
  import * as Field from "#lib/components/ui/field/index.js";
  import { Badge } from "#lib/components/ui/badge/index.js";
  import { Button } from "#lib/components/ui/button/index.js";
  import { Input } from "#lib/components/ui/input/index.js";
  import { Label } from "#lib/components/ui/label/index.js";
  import { Textarea } from "#lib/components/ui/textarea/index.js";
	import {
		api,
		type Plugin,
		type PluginRegistry,
		type PluginSearchResult,
		type PluginPermission,
		type PermissionRisk
	} from '#lib/api.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { instanceOperator, loadInstanceOperator } from '#lib/stores/instanceOperator.ts';
	import { get } from 'svelte/store';
	import SkeletonRows from '#lib/components/SkeletonRows.svelte';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';
	import { useFlash } from '#lib/composables/useFlash.svelte.ts';

	let plugins = $state<Plugin[]>([]);
	let registries = $state<PluginRegistry[]>([]);
	let searchResults = $state<PluginSearchResult[]>([]);
	let allPermissions = $state<Record<string, PluginPermission>>({});

	let isLoading = $state(true);
	let error = $state('');
	const flashMsg = useFlash();
	const flash = flashMsg.flash;

	// Modal states
	let showAddRegistry = $state(false);
	let showInstallPlugin = $state(false);
	let showEnablePlugin = $state(false);
	let showSearch = $state(false);
	type PendingConfirm =
		| { kind: 'removeRegistry'; registryId: string }
		| { kind: 'uninstall'; pluginId: string; pluginName: string };
	let pendingConfirm = $state<PendingConfirm | null>(null);

	// Form states
	let newRegistryName = $state('');
	let newRegistryUrl = $state('');
	let newRegistryDescription = $state('');
	let installUrl = $state('');
	let searchQuery = $state('');
	let selectedPlugin = $state<Plugin | null>(null);
	let selectedPermissions = $state<string[]>([]);

	// Tab state
	let activeTab = $state<'installed' | 'registries'>('installed');

	// Losing operator status (another sign-in) closes anything already open.
	$effect(() => {
		if ($instanceOperator) return;
		showAddRegistry = showInstallPlugin = showEnablePlugin = showSearch = false;
		pendingConfirm = null;
	});

	$effect(() => {
		// Hidden nav is not a guard: check before any admin request.
		loadInstanceOperator().then(() => {
			if (get(instanceOperator)) return loadData();
			error = m.plugins_operatorRequired();
			isLoading = false;
		});
	});

	async function loadData() {
		isLoading = true;
		error = '';

		try {
			const [pluginsData, registriesData, permissionsData] = await Promise.all([
				api.listPlugins(),
				api.listPluginRegistries(),
				api.getPluginPermissions()
			]);
			plugins = pluginsData;
			registries = registriesData;
			allPermissions = permissionsData;
		} catch (err) {
			error = err instanceof Error ? err.message : m.plugins_failedToLoad();
		} finally {
			isLoading = false;
		}
	}

	async function addRegistry(e: Event) {
		e.preventDefault();
		error = '';

		try {
			const registry = await api.addPluginRegistry(
				newRegistryName,
				newRegistryUrl,
				newRegistryDescription || undefined
			);
			registries = [...registries, registry];
			showAddRegistry = false;
			resetRegistryForm();
			flash(m.plugins_registryAdded());
		} catch (err) {
			error = err instanceof Error ? err.message : m.plugins_failedToAddRegistry();
		}
	}

	function resetRegistryForm() {
		newRegistryName = '';
		newRegistryUrl = '';
		newRegistryDescription = '';
	}

	async function confirmPending() {
		const pending = pendingConfirm;
		pendingConfirm = null;
		if (!pending) return;
		if (pending.kind === 'removeRegistry') await removeRegistry(pending.registryId);
		else await uninstallPlugin(pending.pluginId, pending.pluginName);
	}

	async function removeRegistry(registryId: string) {
		try {
			await api.removePluginRegistry(registryId);
			registries = registries.filter((r) => r.id !== registryId);
			flash(m.plugins_registryRemoved());
		} catch (err) {
			error = err instanceof Error ? err.message : m.plugins_failedToRemoveRegistry();
		}
	}

	async function syncRegistry(registryId: string) {
		try {
			await api.syncPluginRegistry(registryId);
			flash(m.plugins_registrySynced());
		} catch (err) {
			error = err instanceof Error ? err.message : m.plugins_failedToSyncRegistry();
		}
	}

	async function installPlugin(e: Event) {
		e.preventDefault();
		error = '';

		try {
			const plugin = await api.installPlugin(installUrl);
			plugins = [...plugins, plugin];
			showInstallPlugin = false;
			installUrl = '';
			flash(m.plugins_pluginInstalled({ name: plugin.display_name }));
		} catch (err) {
			error = err instanceof Error ? err.message : m.plugins_failedToInstall();
		}
	}

	async function uninstallPlugin(pluginId: string, pluginName: string) {
		try {
			await api.uninstallPlugin(pluginId);
			plugins = plugins.filter((p) => p.id !== pluginId);
			flash(m.plugins_pluginUninstalled({ name: pluginName }));
		} catch (err) {
			error = err instanceof Error ? err.message : m.plugins_failedToUninstall();
		}
	}

	function openEnableModal(plugin: Plugin) {
		selectedPlugin = plugin;
		selectedPermissions = [...plugin.manifest.permissions];
		showEnablePlugin = true;
	}

	async function enablePlugin() {
		if (!selectedPlugin) return;

		try {
			const updated = await api.enablePlugin(selectedPlugin.id, selectedPermissions);
			plugins = plugins.map((p) => (p.id === updated.id ? updated : p));
			showEnablePlugin = false;
			selectedPlugin = null;
			flash(m.plugins_pluginEnabled({ name: updated.display_name }));
		} catch (err) {
			error = err instanceof Error ? err.message : m.plugins_failedToEnable();
		}
	}

	async function disablePlugin(pluginId: string) {
		try {
			const updated = await api.disablePlugin(pluginId);
			plugins = plugins.map((p) => (p.id === updated.id ? updated : p));
			flash(m.plugins_pluginDisabled({ name: updated.display_name }));
		} catch (err) {
			error = err instanceof Error ? err.message : m.plugins_failedToDisable();
		}
	}

	async function searchPlugins() {
		if (!searchQuery.trim()) return;

		try {
			searchResults = await api.searchPlugins(searchQuery);
		} catch (err) {
			error = err instanceof Error ? err.message : m.plugins_searchFailed();
		}
	}

	async function installFromSearch(result: PluginSearchResult) {
		try {
			const plugin = await api.installPlugin(result.plugin.repository);
			plugins = [...plugins, plugin];
			searchResults = searchResults.filter((r) => r.plugin.repository !== result.plugin.repository);
			flash(m.plugins_pluginInstalled({ name: plugin.display_name }));
		} catch (err) {
			error = err instanceof Error ? err.message : m.plugins_failedToInstall();
		}
	}

	function getPermissionRiskClass(risk: PermissionRisk): string {
		switch (risk) {
			case 'low':
				return 'text-success bg-success/10';
			case 'medium':
				return 'text-warning bg-warning/10';
			case 'high':
				return 'text-destructive bg-destructive/10';
			case 'critical':
				return 'text-destructive bg-destructive/10';
			default:
				return '';
		}
	}

	function getStateClass(state: string): string {
		switch (state) {
			case 'enabled':
				return 'text-success bg-success/10';
			case 'disabled':
				return 'text-muted-foreground bg-muted';
			case 'installed':
				return 'text-info bg-info/10';
			case 'failed':
				return 'text-destructive bg-destructive/10';
			default:
				return '';
		}
	}

	function formatDate(dateStr: string): string {
		return new Date(dateStr).toLocaleDateString('en-US', {
			year: 'numeric',
			month: 'short',
			day: 'numeric'
		});
	}

	function isPluginInstalled(repository: string): boolean {
		return plugins.some((p) => p.repository_url === repository);
	}
</script>

<svelte:head>
	<title>{m.plugins_title()} - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="wide">
	<SettingsPageHeader
		scope="workspace"
		title={m.plugins_title()}
		description={m.plugins_subtitle()}
		actions={$instanceOperator ? [
			{ label: m.plugins_searchPlugins(), variant: 'secondary', onclick: () => (showSearch = true) },
			{ label: m.plugins_installFromUrl(), onclick: () => (showInstallPlugin = true) }
		] : []}
	/>

	{#if flashMsg.message}
		<Alert.Root variant="success">{flashMsg.message}</Alert.Root>
	{/if}

	{#if error}
		<Alert.Root variant="destructive">{error}</Alert.Root>
	{/if}

	{#if $instanceOperator}
	<div class="tabs mb-6 flex flex-wrap gap-2">
		<Button
			variant="ghost"
			aria-pressed={activeTab === 'installed'}
			class="tab-btn py-3 px-6 border-0 font-medium text-muted-foreground -mb-px aria-pressed:bg-primary aria-pressed:text-primary-foreground"
			onclick={() => (activeTab = 'installed')}
		>
			{m.plugins_installedPlugins()} ({plugins.length})
		</Button>
		<Button
			variant="ghost"
			aria-pressed={activeTab === 'registries'}
			class="tab-btn py-3 px-6 border-0 font-medium text-muted-foreground -mb-px aria-pressed:bg-primary aria-pressed:text-primary-foreground"
			onclick={() => (activeTab = 'registries')}
		>
			{m.plugins_registries()} ({registries.length})
		</Button>
	</div>

	{#if isLoading}
		<SkeletonRows rows={4} columns={3} />
	{:else if activeTab === 'installed'}
		{#if plugins.length === 0}
			<Card.Root class="empty-state text-center p-12 p-4">
				<h3>{m.plugins_noPluginsInstalled()}</h3>
				<p>{m.plugins_noPluginsInstalledDesc()}</p>
				<Button onclick={() => (showInstallPlugin = true)}>
					{m.plugins_installFirstPlugin()}
				</Button>
			</Card.Root>
		{:else}
			<div
				class="plugins-grid grid grid-cols-[repeat(auto-fill,_minmax(min(100%,350px),_1fr))] gap-4"
			>
				{#each plugins as plugin}
					<Card.Root class="plugin-card min-w-0 flex flex-col p-4">
						<div class="plugin-header flex justify-between items-start mb-3">
							<div class="plugin-info flex items-center gap-2">
								<h3>{plugin.display_name}</h3>
								<Badge variant="secondary" class={getStateClass(plugin.state)}>{plugin.state}</Badge
								>
							</div>
							<span class="version text-muted-foreground text-sm"
								>{m.plugins_version({ version: plugin.version })}</span
							>
						</div>

						{#if plugin.description}
							<p class="description text-muted-foreground text-sm mb-3">{plugin.description}</p>
						{/if}

						<div class="plugin-meta flex gap-4 text-xs text-muted-foreground mb-3">
							{#if plugin.author}
								<span class="meta-item">{m.plugins_byAuthor({ author: plugin.author })}</span>
							{/if}
							{#if plugin.license}
								<span class="meta-item">{plugin.license}</span>
							{/if}
							<span class="meta-item"
								>{m.plugins_installedOn({ date: formatDate(plugin.installed_at) })}</span
							>
						</div>

						{#if plugin.granted_permissions.length > 0}
							<div class="permissions-summary mb-4">
								<span class="permissions-label text-xs text-muted-foreground block mb-1"
									>{m.plugins_permissions()}</span
								>
								<div class="permission-badges flex flex-wrap gap-1">
									{#each plugin.granted_permissions.slice(0, 3) as perm}
										{@const permInfo = allPermissions[perm]}
										<span
											class="permission-badge {permInfo
												? getPermissionRiskClass(permInfo.risk)
												: ''}"
											title={permInfo?.description || perm}
										>
											{perm}
										</span>
									{/each}
									{#if plugin.granted_permissions.length > 3}
										<span class="permission-badge text-xs py-0.5 px-2 bg-muted border more">
											{m.plugins_morePermissions({
												count: (plugin.granted_permissions.length - 3).toString(),
											})}
										</span>
									{/if}
								</div>
							</div>
						{/if}

						<div class="plugin-actions flex gap-2 mt-auto pt-3 border-t">
							{#if plugin.state === 'enabled'}
								<Button variant="outline" size="sm" onclick={() => disablePlugin(plugin.id)}>
									{m.plugins_disable()}
								</Button>
							{:else if plugin.state === 'installed' || plugin.state === 'disabled'}
								<Button size="sm" onclick={() => openEnableModal(plugin)}>
									{m.plugins_enable()}
								</Button>
							{/if}
							<Button
								variant="destructive"
								size="sm"
								onclick={() =>
									(pendingConfirm = {
										kind: 'uninstall',
										pluginId: plugin.id,
										pluginName: plugin.display_name
									})}
							>
								{m.plugins_uninstall()}
							</Button>
						</div>
					</Card.Root>
				{/each}
			</div>
		{/if}
	{:else}
		<div class="registries-header mb-4">
			<Button onclick={() => (showAddRegistry = true)}>
				{m.plugins_addRegistry()}
			</Button>
		</div>

		{#if registries.length === 0}
			<Card.Root class="empty-state text-center p-12 p-4">
				<h3>{m.plugins_noRegistries()}</h3>
				<p>{m.plugins_noRegistriesDesc()}</p>
			</Card.Root>
		{:else}
			<div class="registries-list flex flex-col gap-4">
				{#each registries as registry}
					<Card.Root class="registry-card flex flex-col p-4">
						<div class="registry-header flex justify-between items-start mb-2">
							<div class="registry-info">
								<h3>
									{registry.name}
									{#if registry.is_official}
										<Badge variant="secondary">{m.plugins_official()}</Badge>
									{/if}
								</h3>
								<a
									href={registry.url}
									target="_blank"
									rel="noopener"
									class="registry-url text-sm text-primary"
								>
									{registry.url}
								</a>
							</div>
							<Badge variant={registry.is_active ? 'success' : 'secondary'}>
								{registry.is_active ? m.plugins_active() : m.plugins_inactive()}
							</Badge>
						</div>

						{#if registry.description}
							<p class="description text-muted-foreground text-sm mb-3">{registry.description}</p>
						{/if}

						<div class="registry-meta text-xs text-muted-foreground mb-3">
							{#if registry.last_synced_at}
								<span>{m.plugins_lastSynced({ date: formatDate(registry.last_synced_at) })}</span>
							{:else}
								<span>{m.plugins_neverSynced()}</span>
							{/if}
						</div>

						<div class="registry-actions flex gap-2">
							<Button variant="outline" size="sm" onclick={() => syncRegistry(registry.id)}>
								{m.plugins_syncNow()}
							</Button>
							{#if !registry.is_official}
								<Button
									variant="destructive"
									size="sm"
									onclick={() => (pendingConfirm = { kind: 'removeRegistry', registryId: registry.id })}
								>
									{m.plugins_remove()}
								</Button>
							{/if}
						</div>
					</Card.Root>
				{/each}
			</div>
		{/if}
	{/if}
	{/if}
</SettingsPageFrame>

<!-- Destructive confirmation (remove registry / uninstall plugin) -->
{#if pendingConfirm}
	<AlertDialog.Root
		open
		onOpenChange={(open) => {
			if (!open) pendingConfirm = null;
		}}
	>
		<AlertDialog.Content>
			<AlertDialog.Header>
				<AlertDialog.Title>
					{pendingConfirm.kind === 'uninstall'
						? m.plugins_confirmUninstall({ name: pendingConfirm.pluginName })
						: m.plugins_confirmRemoveRegistry()}
				</AlertDialog.Title>
			</AlertDialog.Header>
			<AlertDialog.Footer>
				<AlertDialog.Cancel>{m.common_cancel()}</AlertDialog.Cancel>
				<AlertDialog.Action variant="destructive" onclick={confirmPending}>
					{pendingConfirm.kind === 'uninstall' ? m.plugins_uninstall() : m.plugins_remove()}
				</AlertDialog.Action>
			</AlertDialog.Footer>
		</AlertDialog.Content>
	</AlertDialog.Root>
{/if}

<!-- Add Registry Modal -->
{#if showAddRegistry}
	<Dialog.Root
		open
		onOpenChange={(open) => {
			if (!open) showAddRegistry = false;
		}}
	>
		<Dialog.Content
			showCloseButton={false}
			class="max-h-[90dvh] overflow-y-auto sm:max-w-3xl [&>form]:min-w-0"
		>
			<Dialog.Title>{m.plugins_addRegistryTitle()}</Dialog.Title>
			<form onsubmit={addRegistry}>
				<Field.Field class="mb-3">
					<Label for="registryName">{m.plugins_registryNameRequired()}</Label>
					<Input
						type="text"
						id="registryName"
						bind:value={newRegistryName}
						required
						placeholder={m.plugins_registryNamePlaceholder()}
					/>
				</Field.Field>

				<Field.Field class="mb-3">
					<Label for="registryUrl">{m.plugins_repositoryUrlRequired()}</Label>
					<Input
						type="url"
						id="registryUrl"
						bind:value={newRegistryUrl}
						required
						placeholder={m.plugins_repositoryUrlPlaceholder()}
					/>
					<small class="help-text block text-xs text-muted-foreground mt-1"
						>{m.plugins_repositoryUrlHelp()}</small
					>
				</Field.Field>

				<Field.Field class="mb-3">
					<Label for="registryDescription">{m.plugins_description()}</Label>
					<Textarea
						id="registryDescription"
						bind:value={newRegistryDescription}
						placeholder={m.plugins_descriptionPlaceholder()}
						rows={2}
					></Textarea>
				</Field.Field>

				<div class="mt-4 flex flex-wrap justify-end gap-2 max-md:flex-col-reverse">
					<Button variant="outline" type="button" onclick={() => (showAddRegistry = false)}>
						{m.common_cancel()}
					</Button>
					<Button type="submit">{m.plugins_addRegistryBtn()}</Button>
				</div>
			</form>
		</Dialog.Content>
	</Dialog.Root>
{/if}

<!-- Install Plugin Modal -->
{#if showInstallPlugin}
	<Dialog.Root
		open
		onOpenChange={(open) => {
			if (!open) showInstallPlugin = false;
		}}
	>
		<Dialog.Content
			showCloseButton={false}
			class="max-h-[90dvh] overflow-y-auto sm:max-w-3xl [&>form]:min-w-0"
		>
			<Dialog.Title>{m.plugins_installPluginTitle()}</Dialog.Title>
			<form onsubmit={installPlugin}>
				<Field.Field class="mb-3">
					<Label for="installUrl">{m.plugins_installUrlRequired()}</Label>
					<Input
						type="url"
						id="installUrl"
						bind:value={installUrl}
						required
						placeholder={m.plugins_installUrlPlaceholder()}
					/>
					<small class="help-text block text-xs text-muted-foreground mt-1">
						{m.plugins_installUrlHelp()}
					</small>
				</Field.Field>

				<div class="mt-4 flex flex-wrap justify-end gap-2 max-md:flex-col-reverse">
					<Button variant="outline" type="button" onclick={() => (showInstallPlugin = false)}>
						{m.common_cancel()}
					</Button>
					<Button type="submit">{m.plugins_installPluginBtn()}</Button>
				</div>
			</form>
		</Dialog.Content>
	</Dialog.Root>
{/if}

<!-- Enable Plugin Modal -->
{#if showEnablePlugin && selectedPlugin}
	<Dialog.Root
		open
		onOpenChange={(open) => {
			if (!open) showEnablePlugin = false;
		}}
	>
		<Dialog.Content
			showCloseButton={false}
			class="max-h-[90dvh] overflow-y-auto sm:max-w-3xl [&>form]:min-w-0"
		>
			<Dialog.Title
				>{m.plugins_enablePluginTitle({ name: selectedPlugin.display_name })}</Dialog.Title
			>

			<div class="permission-review">
				<h3>{m.plugins_reviewPermissions()}</h3>
				<p class="permission-notice text-muted-foreground mb-4">
					{m.plugins_reviewPermissionsNotice()}
				</p>

				<div class="permissions-list border rounded overflow-hidden">
					{#each selectedPlugin.manifest.permissions as perm}
						{@const permInfo = allPermissions[perm]}
						<div class="permission-item py-3 px-4 border-b">
							<label class="checkbox-label">
								<Checkbox
									checked={selectedPermissions.includes(perm)}
									aria-label={perm}
									onCheckedChange={(checked) => {
										if (checked) {
											selectedPermissions = [...selectedPermissions, perm];
										} else {
											selectedPermissions = selectedPermissions.filter((p) => p !== perm);
										}
									}}
								/>
								<div class="permission-details flex-1">
									<div class="permission-name font-medium flex items-center gap-2">
										{perm}
										{#if permInfo}
											<span class="risk-badge {getPermissionRiskClass(permInfo.risk)}">
												{permInfo.risk}
											</span>
										{/if}
									</div>
									{#if permInfo}
										<div class="permission-desc text-muted-foreground mt-1">
											{permInfo.description}
										</div>
									{/if}
								</div>
							</label>
						</div>
					{/each}
				</div>

				{#if selectedPlugin.manifest.permissions.some((p) => {
					const info = allPermissions[p];
					return info && (info.risk === 'high' || info.risk === 'critical');
				})}
					<div class="warning-box mt-4 py-3 px-4 bg-warning/10 rounded text-warning text-sm">
						<strong>{m.common_warning()}:</strong>
						{m.plugins_permissionWarning()}
					</div>
				{/if}
			</div>

			<div class="mt-4 flex flex-wrap justify-end gap-2 max-md:flex-col-reverse">
				<Button variant="outline" type="button" onclick={() => (showEnablePlugin = false)}>
					{m.common_cancel()}
				</Button>
				<Button type="button" onclick={enablePlugin} disabled={selectedPermissions.length === 0}>
					{m.plugins_enableWithPermissions({ count: selectedPermissions.length.toString() })}
				</Button>
			</div>
		</Dialog.Content>
	</Dialog.Root>
{/if}

<!-- Search Modal -->
{#if showSearch}
	<Dialog.Root
		open
		onOpenChange={(open) => {
			if (!open) showSearch = false;
		}}
	>
		<Dialog.Content
			showCloseButton={false}
			class="max-h-[90dvh] overflow-y-auto sm:max-w-3xl [&>form]:min-w-0"
		>
			<Dialog.Title>{m.plugins_searchTitle()}</Dialog.Title>

			<div class="search-form mb-6">
				<div class="search-row flex gap-2">
					<Input
						type="text"
						bind:value={searchQuery}
						placeholder={m.plugins_searchPlaceholder()}
						onkeydown={(e) => e.key === 'Enter' && searchPlugins()}
					/>
					<Button onclick={searchPlugins}>{m.plugins_search()}</Button>
				</div>
			</div>

			{#if searchResults.length > 0}
				<div class="search-results max-h-96 overflow-y-auto">
					{#each searchResults as result}
						<div
							class="search-result-item flex justify-between items-start p-4 border rounded mb-2"
						>
							<div class="result-info">
								<h4>{result.plugin.display_name}</h4>
								<span class="result-registry text-xs text-muted-foreground"
									>{m.plugins_searchFrom({ registry: result.registry })}</span
								>
								{#if result.plugin.description}
									<p class="result-desc text-sm text-muted-foreground my-2 mx-0">
										{result.plugin.description}
									</p>
								{/if}
								<div class="result-meta flex gap-4 text-xs text-muted-foreground">
									{#if result.plugin.author}
										<span>{m.plugins_byAuthor({ author: result.plugin.author })}</span>
									{/if}
									<span>{m.plugins_version({ version: result.plugin.version })}</span>
									{#if result.plugin.license}
										<span>{result.plugin.license}</span>
									{/if}
								</div>
								{#if result.plugin.tags && result.plugin.tags.length > 0}
									<div class="result-tags flex gap-1 mt-2">
										{#each result.plugin.tags as tag}
											<span class="tag text-xs py-0.5 px-2 bg-muted">{tag}</span>
										{/each}
									</div>
								{/if}
							</div>
							<div class="result-actions">
								{#if isPluginInstalled(result.plugin.repository)}
									<span class="installed-badge text-muted-foreground text-sm"
										>{m.plugins_installed()}</span
									>
								{:else}
									<Button size="sm" onclick={() => installFromSearch(result)}>
										{m.plugins_install()}
									</Button>
								{/if}
							</div>
						</div>
					{/each}
				</div>
			{:else if searchQuery}
				<div class="no-results text-center p-8 text-muted-foreground">
					<p>{m.plugins_noResults({ query: searchQuery })}</p>
				</div>
			{:else}
				<div class="search-hint text-center p-8 text-muted-foreground">
					<p>{m.plugins_searchHint()}</p>
				</div>
			{/if}

			<div class="mt-4 flex flex-wrap justify-end gap-2 max-md:flex-col-reverse">
				<Button variant="outline" type="button" onclick={() => (showSearch = false)}>
					{m.plugins_close()}
				</Button>
			</div>
		</Dialog.Content>
	</Dialog.Root>
{/if}
