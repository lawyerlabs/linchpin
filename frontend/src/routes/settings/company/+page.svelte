<script lang="ts">
	  import * as Alert from "#lib/components/ui/alert/index.js";
  import * as Card from "#lib/components/ui/card/index.js";
  import * as Field from "#lib/components/ui/field/index.js";
  import { Button } from "#lib/components/ui/button/index.js";
  import { Input } from "#lib/components/ui/input/index.js";
  import { Label } from "#lib/components/ui/label/index.js";
  import { NativeSelect } from "#lib/components/ui/native-select/index.js";
  import { Textarea } from "#lib/components/ui/textarea/index.js";
		import { parseApiError } from '#lib/utils/tenant.ts';
		import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, type Tenant, type TenantSettings } from '#lib/api.ts';
	import type { WorkflowHeroAction } from '#lib/components/WorkflowHero.svelte';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';
		import * as m from '#lib/paraglide/messages.js';

	let tenantId = $derived(page.url.searchParams.get('tenant') || '');
	let tenant = $state<Tenant | null>(null);
	let isLoading = $state(true);
	let isSaving = $state(false);
	let error = $state('');
	let success = $state('');

	// Form state - will be populated from tenant
	let companyName = $state('');
	let companyVertical = $state('');
	let regCode = $state('');
	let address = $state('');
	let email = $state('');
	let phone = $state('');
	let logo = $state('');
	let timezone = $state('');
	let dateFormat = $state('');
	let matterLabel = $state('');
	let matterLabelPlural = $state('');
	let practiceDescription = $state('');

	onMount(async () => {
		if (!tenantId) {
			error = m.settings_noTenantSelected();
			isLoading = false;
			return;
		}

		try {
			await loadTenantWorkspace();
		} catch (err) {
			error = parseApiError(err);
		} finally {
			isLoading = false;
		}
	});

	async function loadTenantWorkspace() {
		if (!tenantId) {
			return;
		}

		const loadedTenant = await api.getTenant(tenantId);
		tenant = loadedTenant;
		populateForm(loadedTenant);
	}

	function populateForm(t: Tenant) {
		companyName = t.name || '';
		companyVertical = t.vertical || '';
		regCode = t.settings?.reg_code || '';
		address = t.settings?.address || '';
		email = t.settings?.email || '';
		phone = t.settings?.phone || '';
		logo = t.settings?.logo || '';
		timezone = t.settings?.timezone || 'America/Toronto';
		dateFormat = t.settings?.date_format || 'YYYY-MM-DD';
		matterLabel = t.settings?.matter_label || '';
		matterLabelPlural = t.settings?.matter_label_plural || '';
		practiceDescription = t.settings?.practice_description || '';
	}

	async function saveSettings(e: Event) {
		e.preventDefault();
		isSaving = true;
		error = '';
		success = '';

		try {
			const settings: Partial<TenantSettings> = {
				reg_code: regCode,
				address, email, phone, logo, timezone,
				date_format: dateFormat,
				...(matterLabel.trim() ? { matter_label: matterLabel.trim() } : {}),
				...(matterLabelPlural.trim() ? { matter_label_plural: matterLabelPlural.trim() } : {}),
				...(practiceDescription.trim() ? { practice_description: practiceDescription.trim() } : {})
			};

			tenant = await api.updateTenant(tenantId, {
				name: companyName,
				settings,
				vertical: companyVertical || null
			});
			if (tenant) {
				populateForm(tenant);
			}
			success = m.settings_settingsSaved();
		} catch (err) {
			error = parseApiError(err);
		} finally {
			isSaving = false;
		}
	}

	function handleLogoUpload(e: Event) {
		const input = e.target as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return;

		if (file.size > 500 * 1024) {
			error = m.settings_logoTooLarge();
			return;
		}

		const reader = new FileReader();
		reader.onload = () => {
			logo = reader.result as string;
		};
		reader.readAsDataURL(file);
	}

	function removeLogo() {
		logo = '';
	}

	const timezones = [
		'America/St_Johns',
		'America/Halifax',
		'America/Toronto',
		'America/Winnipeg',
		'America/Regina',
		'America/Edmonton',
		'America/Vancouver',
		'Europe/London',
		'Europe/Paris',
		'Europe/Berlin',
		'America/New_York',
		'America/Los_Angeles',
		'Asia/Tokyo',
		'Asia/Singapore',
		'UTC'
	];

	const dateFormats = [
		{ value: 'DD.MM.YYYY', label: '31.12.2024' },
		{ value: 'MM/DD/YYYY', label: '12/31/2024' },
		{ value: 'YYYY-MM-DD', label: '2024-12-31' },
		{ value: 'DD/MM/YYYY', label: '31/12/2024' }
	];

	const heroActions = $derived.by<WorkflowHeroAction[]>(() => [
		{
			label: isSaving ? m.settings_saving() : m.settings_saveSettings(),
			type: 'submit',
			form: 'company-settings-form',
			disabled: isSaving
		}
	]);
</script>

<svelte:head>
	<title>{m.settings_companySettings()} - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="section">
	<SettingsPageHeader
		scope="workspace"
		title={tenant?.name || m.settings_companySettings()}
		description={m.settings_heroDesc()}
		actions={heroActions}
	/>

	{#if error}
		<Alert.Root variant="destructive">{error}</Alert.Root>
	{/if}

	{#if success}
		<Alert.Root variant="success">{success}</Alert.Root>
	{/if}

	{#if isLoading}
		<p>{m.common_loading()}</p>
	{:else if !tenantId}
		<Card.Root class="empty-state text-center p-12 p-4">
			<p>{m.settings_selectTenantDashboard()} <a href="/dashboard">{m.dashboard_title()}</a>.</p>
		</Card.Root>
	{:else}
		<form id="company-settings-form" onsubmit={saveSettings}>
			<!-- Company Information -->
			<Card.Root class="settings-section mb-6 p-4">
				<h2>{m.settings_companyInfo()}</h2>
				<div class="form-grid grid grid-cols-[repeat(2,_1fr)] gap-4 max-[640px]:grid-cols-1">
					<Field.Field class="mb-3">
						<Label for="companyName">{m.settings_companyName()}</Label>
						<Input type="text" id="companyName" bind:value={companyName} required />
					</Field.Field>
					<Field.Field class="mb-3">
						<Label for="companyVertical">Industry</Label>
						<NativeSelect class="w-full" id="companyVertical" bind:value={companyVertical}>
							<option value="">General</option>
							<option value="professional-services">Professional Services</option>
							<option value="product-business">Product Business</option>
						</NativeSelect>
					</Field.Field>
					<Field.Field class="mb-3">
						<Label for="regCode">{m.settings_regCode()}</Label>
						<Input type="text" id="regCode" bind:value={regCode} placeholder="e.g. 12345678" />
					</Field.Field>
					<Field.Field class="full-width mb-3">
						<Label for="address">{m.settings_address()}</Label>
						<Textarea
							id="address"
							bind:value={address}
							rows={3}
							placeholder={m.settings_addressPlaceholder()}
						></Textarea>
					</Field.Field>
				</div>
			</Card.Root>

			<!-- Contact Information -->
			<Card.Root class="settings-section mb-6 p-4">
				<h2>{m.settings_contactInfo()}</h2>
				<div class="form-grid grid grid-cols-[repeat(2,_1fr)] gap-4 max-[640px]:grid-cols-1">
					<Field.Field class="mb-3">
						<Label for="email">{m.settings_email()}</Label>
						<Input type="email" id="email" bind:value={email} placeholder="info@company.com" />
					</Field.Field>
					<Field.Field class="mb-3">
						<Label for="phone">{m.settings_phone()}</Label>
						<Input type="tel" id="phone" bind:value={phone} placeholder="+1 416-555-0123" />
					</Field.Field>
				</div>
			</Card.Root>

			<!-- Branding -->
			<Card.Root class="settings-section mb-6 p-4">
				<h2>{m.settings_logo()}</h2>
				<div class="form-grid grid grid-cols-[repeat(2,_1fr)] gap-4 max-[640px]:grid-cols-1">
					<Field.Field class="mb-3">
						<span class="label">{m.settings_logo()}</span>
						<div class="logo-upload flex flex-col gap-2">
							{#if logo}
								<div class="logo-preview flex items-center gap-4">
									<img src={logo} alt={m.settings_companyLogoAlt()} />
									<Button variant="destructive" size="sm" type="button" onclick={removeLogo}>
										{m.settings_removeLogo()}
									</Button>
								</div>
							{:else}
								<div class="logo-placeholder flex flex-col gap-2">
									<Input
										type="file"
										accept="image/png,image/jpeg,image/svg+xml"
										onchange={handleLogoUpload}
										id="logoUpload"
									/>
									<Label
										for="logoUpload"
										class="cursor-pointer rounded-lg border px-3 py-2 text-sm font-medium"
										>{m.settings_uploadLogo()}</Label
									>
									<span class="help-text block mt-1 text-xs text-muted-foreground"
										>{m.settings_logoMaxSize()}</span
									>
								</div>
							{/if}
						</div>
					</Field.Field>
				</div>
			</Card.Root>

			<!-- Regional Settings -->
			<Card.Root class="settings-section mb-6 p-4">
				<h2>{m.settings_regionalSettings()}</h2>
				<div class="form-grid grid grid-cols-[repeat(2,_1fr)] gap-4 max-[640px]:grid-cols-1">
					<Field.Field class="mb-3">
						<Label for="timezone">{m.settings_timezone()}</Label>
						<NativeSelect class="w-full" id="timezone" bind:value={timezone}>
							{#each timezones as tz (tz)}
								<option value={tz}>{tz}</option>
							{/each}
						</NativeSelect>
					</Field.Field>
					<Field.Field class="mb-3">
						<Label for="dateFormat">{m.settings_dateFormat()}</Label>
						<NativeSelect class="w-full" id="dateFormat" bind:value={dateFormat}>
							{#each dateFormats as fmt (fmt.value)}
								<option value={fmt.value}>{fmt.label}</option>
							{/each}
						</NativeSelect>
					</Field.Field>
				</div>
			</Card.Root>

			<!-- Practice profile -->
			<Card.Root class="settings-section mb-6 p-4">
				<h2>{m.today_practiceProfileSection()}</h2>
				<p class="text-muted-foreground text-sm mb-4">{m.today_practiceProfileDesc()}</p>
				<div class="form-grid grid grid-cols-2 gap-4 max-sm:grid-cols-1">
					<Field.Field class="mb-3">
						<Label for="matterLabel">{m.today_matterLabelSingular()}</Label>
						<Input
							type="text"
							id="matterLabel"
							bind:value={matterLabel}
							placeholder={m.today_matterLabelHelp()}
						/>
					</Field.Field>
					<Field.Field class="mb-3">
						<Label for="matterLabelPlural">{m.today_matterLabelPlural()}</Label>
						<Input
							type="text"
							id="matterLabelPlural"
							bind:value={matterLabelPlural}
							placeholder={m.today_matterLabelHelp()}
						/>
					</Field.Field>
					<Field.Field class="mb-3">
						<Label for="practiceDescription">{m.today_practiceDescription()}</Label>
						<Textarea
							id="practiceDescription"
							bind:value={practiceDescription}
							rows={3}
							placeholder={m.today_practiceDescriptionHelp()}
						/>
					</Field.Field>
				</div>
			</Card.Root>
		</form>
	{/if}
</SettingsPageFrame>
