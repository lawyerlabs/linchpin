<script lang="ts">
	import { Checkbox } from "#lib/components/ui/checkbox/index.js";
  import * as AlertDialog from "#lib/components/ui/alert-dialog/index.js";
  import * as Card from "#lib/components/ui/card/index.js";
  import * as Dialog from "#lib/components/ui/dialog/index.js";
  import * as Field from "#lib/components/ui/field/index.js";
  import { Badge } from "#lib/components/ui/badge/index.js";
  import { Button } from "#lib/components/ui/button/index.js";
  import { Input } from "#lib/components/ui/input/index.js";
  import { Label } from "#lib/components/ui/label/index.js";
	import { page } from '$app/state';
	import {
		api,
		type TenantPlugin,
		type Plugin,
		type PluginPermission,
		type PermissionRisk
	} from '#lib/api.ts';
	import * as m from '#lib/paraglide/messages.js';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';
	import ErrorAlert from '#lib/components/ErrorAlert.svelte';
	import { requireTenantId, parseApiError } from '#lib/utils/tenant.ts';

	let tenantPlugins = $state<TenantPlugin[]>([]);
	let allPermissions = $state<Record<string, PluginPermission>>({});

	let isLoading = $state(true);
	let error = $state('');
	let successMessage = $state('');
	let actionLoading = $state(false);

	// Modal states
	let showSettings = $state(false);
	let selectedPlugin = $state<TenantPlugin | null>(null);
	let editedSettings = $state<Record<string, unknown>>({});
	let pendingDisableId = $state<string | null>(null);

	$effect(() => {
		const tenantId = page.url.searchParams.get('tenant');
		if (tenantId) {
			loadData(tenantId);
		}
	});

	async function loadData(tenantId: string) {
		isLoading = true;
		error = '';

		try {
			const [pluginsData, permissionsData] = await Promise.all([
				api.listTenantPlugins(tenantId),
				api.getPluginPermissions()
			]);
			tenantPlugins = pluginsData;
			allPermissions = permissionsData;
		} catch (err) {
			error = err instanceof Error ? err.message : m.errors_loadFailed();
		} finally {
			isLoading = false;
		}
	}

	async function enablePlugin(pluginId: string) {
		const tenantId = requireTenantId(page, (err) => (error = err));
		if (!tenantId) return;

		actionLoading = true;
		error = '';
		try {
			const updated = await api.enableTenantPlugin(tenantId, pluginId);
			tenantPlugins = tenantPlugins.map((p) => (p.plugin_id === updated.plugin_id ? updated : p));
			successMessage = m.plugins_enabledSuccess();
			setTimeout(() => (successMessage = ''), 3000);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionLoading = false;
		}
	}

	function requestDisable(pluginId: string) {
		if (!requireTenantId(page, (err) => (error = err))) return;
		pendingDisableId = pluginId;
	}

	async function disablePlugin(pluginId: string) {
		const tenantId = requireTenantId(page, (err) => (error = err));
		if (!tenantId) return;

		actionLoading = true;
		error = '';
		try {
			await api.disableTenantPlugin(tenantId, pluginId);
			tenantPlugins = tenantPlugins.map((p) =>
				p.plugin_id === pluginId ? { ...p, is_enabled: false, enabled_at: undefined } : p
			);
			successMessage = m.plugins_disabledSuccess();
			setTimeout(() => (successMessage = ''), 3000);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionLoading = false;
		}
	}

	async function openSettingsModal(plugin: TenantPlugin) {
		const tenantId = requireTenantId(page, (err) => (error = err));
		if (!tenantId) return;

		actionLoading = true;
		error = '';
		try {
			const settingsData = await api.getTenantPluginSettings(tenantId, plugin.plugin_id);
			selectedPlugin = plugin;
			editedSettings = { ...settingsData.settings };
			showSettings = true;
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionLoading = false;
		}
	}

	async function saveSettings() {
		const tenantId = requireTenantId(page, (err) => (error = err));
		if (!tenantId || !selectedPlugin) return;

		actionLoading = true;
		error = '';
		try {
			await api.updateTenantPluginSettings(tenantId, selectedPlugin.plugin_id, editedSettings);
			tenantPlugins = tenantPlugins.map((p) =>
				p.plugin_id === selectedPlugin!.plugin_id ? { ...p, settings: editedSettings } : p
			);
			showSettings = false;
			selectedPlugin = null;
			successMessage = m.plugins_settingsSaved();
			setTimeout(() => (successMessage = ''), 3000);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			actionLoading = false;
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

	function formatDate(dateStr: string | undefined): string {
		if (!dateStr) return '-';
		return new Date(dateStr).toLocaleDateString('en-US', {
			year: 'numeric',
			month: 'short',
			day: 'numeric'
		});
	}

	function hasSettings(plugin: TenantPlugin): boolean {
		return (
			plugin.plugin?.manifest?.settings !== undefined &&
			Object.keys(plugin.plugin?.manifest?.settings || {}).length > 0
		);
	}
</script>

<svelte:head>
	<title>{m.plugins_pluginSettings()} - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="section">
	<SettingsPageHeader
		scope="workspace"
		title={m.plugins_pluginSettings()}
		description={m.plugins_managePlugins()}
	/>

	{#if successMessage}
		<ErrorAlert message={successMessage} type="success" onDismiss={() => (successMessage = '')} />
	{/if}

	{#if error}
		<ErrorAlert message={error} type="error" onDismiss={() => (error = '')} />
	{/if}

	{#if isLoading}
		<div class="loading text-center p-12 text-muted-foreground">{m.plugins_loadingPlugins()}</div>
	{:else if tenantPlugins.length === 0}
		<Card.Root class="empty-state text-center p-12 p-4 md:p-6">
			<h3>{m.plugins_noPlugins()}</h3>
			<p>{m.plugins_noPluginsDesc()}</p>
		</Card.Root>
	{:else}
		<div class="plugins-list flex flex-col gap-4">
			{#each tenantPlugins as tenantPlugin}
				{@const plugin = tenantPlugin.plugin}
				{#if plugin}
					<Card.Root
						class={[
							'plugin-card min-w-0 flex flex-col p-4 md:p-6',
							{ 'border-success/40': tenantPlugin.is_enabled },
						]}
					>
						<div class="plugin-header flex justify-between items-start mb-2">
							<div class="plugin-info flex items-center gap-3">
								<h3>{plugin.display_name}</h3>
								<span class="version text-muted-foreground text-sm">v{plugin.version}</span>
							</div>
							<Badge variant={tenantPlugin.is_enabled ? 'success' : 'secondary'}>
								{tenantPlugin.is_enabled ? m.plugins_enabled() : m.plugins_disabled()}
							</Badge>
						</div>

						{#if plugin.description}
							<p class="description text-muted-foreground text-sm mb-3">{plugin.description}</p>
						{/if}

						{#if plugin.granted_permissions.length > 0}
							<div class="permissions-section mb-3">
								<span class="section-label text-xs text-muted-foreground block mb-1"
									>{m.plugins_grantedPermissions()}</span
								>
								<div class="permission-badges flex flex-wrap gap-1">
									{#each plugin.granted_permissions as perm}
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
								</div>
							</div>
						{/if}

						{#if tenantPlugin.is_enabled && tenantPlugin.enabled_at}
							<div class="plugin-meta text-xs text-muted-foreground mb-3">
								<span>{m.plugins_enabledOn()} {formatDate(tenantPlugin.enabled_at)}</span>
							</div>
						{/if}

						<div class="plugin-actions flex gap-2 mt-auto pt-4 border-t">
							{#if tenantPlugin.is_enabled}
								{#if hasSettings(tenantPlugin)}
									<Button
										variant="outline"
										size="sm"
										onclick={() => openSettingsModal(tenantPlugin)}
									>
										{m.plugins_settings()}
									</Button>
								{/if}
								<Button
									variant="destructive"
									size="sm"
									onclick={() => requestDisable(tenantPlugin.plugin_id)}
								>
									{m.plugins_disable()}
								</Button>
							{:else}
								<Button size="sm" onclick={() => enablePlugin(tenantPlugin.plugin_id)}>
									{m.plugins_enable()}
								</Button>
							{/if}
						</div>
					</Card.Root>
				{/if}
			{/each}
		</div>
	{/if}
</SettingsPageFrame>

<!-- Destructive confirmation (disable plugin) -->
{#if pendingDisableId}
	<AlertDialog.Root
		open
		onOpenChange={(open) => {
			if (!open) pendingDisableId = null;
		}}
	>
		<AlertDialog.Content>
			<AlertDialog.Header>
				<AlertDialog.Title>{m.plugins_confirmDisable()}</AlertDialog.Title>
			</AlertDialog.Header>
			<AlertDialog.Footer>
				<AlertDialog.Cancel>{m.common_cancel()}</AlertDialog.Cancel>
				<AlertDialog.Action
					variant="destructive"
					onclick={() => {
						const id = pendingDisableId;
						pendingDisableId = null;
						if (id) disablePlugin(id);
					}}
				>
					{m.plugins_disable()}
				</AlertDialog.Action>
			</AlertDialog.Footer>
		</AlertDialog.Content>
	</AlertDialog.Root>
{/if}

<!-- Settings Modal -->
{#if showSettings && selectedPlugin}
	<Dialog.Root
		open
		onOpenChange={(open) => {
			if (!open) showSettings = false;
		}}
	>
		<Dialog.Content
			showCloseButton={false}
			class="max-h-[90dvh] overflow-y-auto sm:max-w-3xl [&>form]:min-w-0"
		>
			<Dialog.Title>{selectedPlugin.plugin?.display_name} Settings</Dialog.Title>

			<div class="settings-form mb-4">
				{#if selectedPlugin.plugin?.manifest?.settings}
					{@const schema = selectedPlugin.plugin.manifest.settings as Record<string, unknown>}
					{@const properties = (schema.properties || {}) as Record<
						string,
						{ type?: string; default?: unknown; description?: string }
					>}

					{#each Object.entries(properties) as [key, prop]}
						<Field.Field class="mb-3">
							<Label for={key}>{key}</Label>

							{#if prop.type === 'boolean'}
								<label class="flex items-center gap-2 checkbox-label">
									<Checkbox
										id={key}
										checked={(editedSettings[key] as boolean) ?? (prop.default as boolean) ?? false}
										aria-label={prop.description || key}
										onCheckedChange={(checked) => (editedSettings[key] = checked)}
									/>
									{prop.description || ''}
								</label>
							{:else if prop.type === 'number'}
								<Input
									type="number"
									id={key}
									value={(editedSettings[key] as number) ?? (prop.default as number) ?? 0}
									oninput={(e) => (editedSettings[key] = Number(e.currentTarget.value))}
								/>
								{#if prop.description}
									<small class="help-text block text-xs text-muted-foreground mt-1"
										>{prop.description}</small
									>
								{/if}
							{:else}
								<Input
									type="text"
									id={key}
									value={(editedSettings[key] as string) ?? (prop.default as string) ?? ''}
									oninput={(e) => (editedSettings[key] = e.currentTarget.value)}
								/>
								{#if prop.description}
									<small class="help-text block text-xs text-muted-foreground mt-1"
										>{prop.description}</small
									>
								{/if}
							{/if}
						</Field.Field>
					{/each}
				{:else}
					<p class="no-settings text-muted-foreground text-center p-4">{m.plugins_noSettings()}</p>
				{/if}
			</div>

			<div class="mt-4 flex flex-wrap justify-end gap-2 max-md:flex-col-reverse">
				<Button variant="outline" type="button" onclick={() => (showSettings = false)}>
					{m.common_cancel()}
				</Button>
				<Button type="button" onclick={saveSettings}>{m.plugins_saveSettings()}</Button>
			</div>
		</Dialog.Content>
	</Dialog.Root>
{/if}
