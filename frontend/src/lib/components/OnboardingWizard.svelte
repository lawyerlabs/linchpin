<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { api, type PracticeArea, type StarterTemplate, type Tenant } from '#lib/api.ts';
	import { parseApiError } from '#lib/utils/tenant.ts';
	import { shouldShowAssistantUnlock } from '#lib/assistant-unlock.ts';
	import AssistantUnlock from '#lib/components/AssistantUnlock.svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { starterTone } from '#lib/components/statusTones.ts';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { NativeSelect } from '#lib/components/ui/native-select/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';

	// Values mirror internal/tenant/practice.go and user_profile.go exactly. Codes are strings: "00" is not "0".
	const LICENSE_TYPES = ['none', 'lawyer', 'paralegal'] as const;
	const FIRM_TYPES = ['law', 'paralegal', 'consulting', 'other'] as const;
	// Full province names per §6; value = code, label = full name only (§10 override)
	const PROVINCES: { value: string; label: string }[] = [
		{ value: 'AB', label: 'Alberta' },
		{ value: 'BC', label: 'British Columbia' },
		{ value: 'MB', label: 'Manitoba' },
		{ value: 'NB', label: 'New Brunswick' },
		{ value: 'NL', label: 'Newfoundland and Labrador' },
		{ value: 'NS', label: 'Nova Scotia' },
		{ value: 'NT', label: 'Northwest Territories' },
		{ value: 'NU', label: 'Nunavut' },
		{ value: 'ON', label: 'Ontario' },
		{ value: 'PE', label: 'Prince Edward Island' },
		{ value: 'QC', label: 'Quebec' },
		{ value: 'SK', label: 'Saskatchewan' },
		{ value: 'YT', label: 'Yukon' }
	];
	const FIRM_SIZES = ['solo', '2-5', '6-15', '16+'] as const;
	const DEFAULT_AREAS: PracticeArea[] = [
		{ code: '00', name: 'Firm / Internal' },
		{ code: '10', name: 'Corporate & Commercial' },
		{ code: '15', name: 'Employment' },
		{ code: '20', name: 'Dispute Resolution' },
		{ code: '30', name: 'Criminal' },
		{ code: '40', name: 'Family' },
		{ code: '50', name: 'Wills, Estates & Elder Law' },
		{ code: '60', name: 'Administrative & Tribunals' },
		{ code: '70', name: 'Real Estate' }
	];
	const LICENSE_NUMBER = /^[0-9A-Z-]{1,20}$/;

	let {
		tenant,
		oncomplete,
		onlater
	}: {
		tenant: Tenant;
		/** sampleMatterId is set when setup finished with the sample path. */
		oncomplete: (updated: Tenant, notice?: string, sampleMatterId?: string) => void;
		/** Called with the refreshed tenant when the user leaves setup open to finish later; what they typed is saved. */
		onlater: (updated: Tenant) => void;
	} = $props();

	// §10: steps are you_firm | practice | (unlock) | sample
	type StepId = 'you_firm' | 'practice' | 'unlock' | 'sample';
	const STEP_LABELS: Record<StepId, () => string> = {
		you_firm: () => m.onb_youAndFirm(),
		practice: () => m.practiceOnboarding_practice(),
		unlock: () => m.practiceOnboarding_aiUnlock(),
		sample: () => m.practiceOnboarding_sample()
	};
	let unlockOffered = $state(false);
	let unlocked = $state(false);
	let unlockedNote = $state<HTMLElement>();
	const stepIds = $derived<StepId[]>(
		unlockOffered ? ['you_firm', 'practice', 'unlock', 'sample'] : ['you_firm', 'practice', 'sample']
	);
	const licenseLabel = {
		none: () => m.practiceOnboarding_license_none(),
		lawyer: () => m.practiceOnboarding_license_lawyer(),
		paralegal: () => m.practiceOnboarding_license_paralegal()
	};
	const firmTypeLabel = {
		law: () => m.practiceOnboarding_type_law(),
		paralegal: () => m.practiceOnboarding_type_paralegal(),
		consulting: () => m.practiceOnboarding_type_consulting(),
		other: () => m.practiceOnboarding_type_other()
	};
	const sizeLabel = {
		solo: () => m.practiceOnboarding_size_solo(),
		'2-5': () => m.practiceOnboarding_size_small(),
		'6-15': () => m.practiceOnboarding_size_medium(),
		'16+': () => m.practiceOnboarding_size_large()
	};

	// The wizard is keyed by tenant id, so reading the initial prop once is intended.
	// svelte-ignore state_referenced_locally
	const s = tenant.settings;
	let step = $state(0);
	const current = $derived(stepIds[step]);
	// Profile: loaded from /me. Fields stay hidden until settled so a late response never overwrites typing.
	let profile = $state<'loading' | 'loaded' | 'failed' | 'skipped'>('loading');
	const userLoaded = $derived(profile === 'loaded');
	let fullName = $state('');
	let phone = $state('');
	let jurisdiction = $state('ON');
	let licenseType = $state('none');
	let licenseNumber = $state('');
	// Your firm
	// svelte-ignore state_referenced_locally
	let workspaceName = $state(tenant.name);
	let firmType = $state(s?.firm_type || 'law');
	let province = $state(s?.province || 'ON');
	let firmSize = $state(s?.firm_size || 'solo');
	// Practice — areas + primary only (§10; description/clients moved to Settings)
	// Saved areas first, then any default not saved yet, so a resumed setup can still pick every listed area.
	let areas = $state<PracticeArea[]>(
		(s?.practice_areas?.length
			? [...s.practice_areas, ...DEFAULT_AREAS.filter((d) => !s.practice_areas!.some((a) => a.code === d.code))]
			: DEFAULT_AREAS
		).map((a) => ({ ...a }))
	);
	let primary = $state(s?.primary_practice_area || '10');
	// Other areas: seed from saved areas when available, else all defaults except primary
	let otherAreaCodes = $state<string[]>(
		(s?.practice_areas && s.practice_areas.length > 1 ? s.practice_areas : DEFAULT_AREAS)
			.filter((a) => a.code !== primary)
			.map((a) => a.code)
	);
	let starters = $state<StarterTemplate[]>([]);
	let starterKey = $state('');
	let starterTouched = false;
	let startersState = $state<'idle' | 'loading' | 'done'>('idle');
	let startersUnavailable = $state(false);

	let busy = $state(false);
	let error = $state('');
	let installedKey = $state('');
	let installedTemplateId = $state<string | null>(null);
	let sampleMatterId = $state<string | null>(null);
	let sampleHasStarter = $state(false);
	let stepHeading = $state<HTMLElement>();
	let starterFailed = $state(false);
	let sampleFailed = $state(false);
	let sampleTasksFailed = $state(false);
	const notice = $derived(
		[
			starterFailed && m.practiceOnboarding_starterFailed(),
			sampleFailed && m.practiceOnboarding_sampleFailed(),
			sampleTasksFailed && m.practiceOnboarding_sampleTasksFailed()
		]
			.filter(Boolean)
			.join(' ')
	);

	const licensed = $derived(licenseType !== 'none');
	const aboutValid = $derived(
		profile === 'skipped' ||
			(fullName.trim().length > 0 &&
				fullName.trim().length <= 255 &&
				(!licensed || !licenseNumber.trim() || LICENSE_NUMBER.test(licenseNumber.trim().toUpperCase())))
	);
	const workspaceValid = $derived(workspaceName.trim().length > 0 && workspaceName.trim().length <= 120);
	// Starters suited to the primary area come first; "Start blank" always offered.
	const starterOptions = $derived(
		[...starters].sort(
			(a, b) => Number(b.practice_areas.includes(primary)) - Number(a.practice_areas.includes(primary))
		)
	);

	// nextBlocked: Next is loading-blocked on you_firm (profile) or practice (starters)
	const nextBlocked = $derived(
		(current === 'you_firm' && (profile === 'loading' || profile === 'failed')) ||
			(current === 'practice' && startersState === 'loading')
	);
	const loadingLabel = $derived(
		current === 'you_firm' && (profile === 'loading' || profile === 'failed')
			? m.onb_loadingProfile()
			: m.onb_preparing()
	);

	async function loadProfile() {
		profile = 'loading';
		try {
			const user = await api.getCurrentUser();
			fullName = user.name ?? '';
			phone = user.phone ?? '';
			jurisdiction = user.jurisdiction || 'ON';
			licenseType = user.license_type || 'none';
			licenseNumber = user.license_number ?? '';
			profile = 'loaded';
		} catch {
			profile = 'failed';
		}
	}

	onMount(loadProfile);

	// §10: load starters on mount, not on step enter
	onMount(async () => {
		if (startersState !== 'idle') return;
		startersState = 'loading';
		try {
			starters = await api.listStarterTemplates(tenant.id);
			if (!starterTouched) starterKey = starters.find((x) => x.practice_areas.includes(primary))?.key ?? '';
		} catch {
			startersUnavailable = true;
		} finally {
			startersState = 'done';
		}
	});

	async function loadUnlock() {
		try {
			const assistant = (await api.listModules(tenant.id)).find((item) => item.id === 'assistant');
			if (step <= stepIds.indexOf('practice') && shouldShowAssistantUnlock(assistant, tenant.ai_enabled !== false)) {
				unlockOffered = true;
			}
		} catch {
			// left out silently
		}
	}

	onMount(loadUnlock);

	async function next() {
		error = '';
		if (current === 'you_firm' && nextBlocked) return;
		if (current === 'you_firm' && !aboutValid) {
			error = m.practiceOnboarding_invalidAbout();
			return;
		}
		if (current === 'you_firm' && !workspaceValid) {
			error = m.practiceOnboarding_workspaceRequired();
			return;
		}
		if (current === 'practice' && nextBlocked) return;
		if (current === 'you_firm') {
			// Save now so a reload or an interrupted setup does not lose this step.
			busy = true;
			try {
				await saveYouAndFirm();
			} catch (err) {
				error = parseApiError(err);
				return;
			} finally {
				busy = false;
			}
		}
		go(1);
	}

	async function saveYouAndFirm() {
		await saveProfile();
		await api.updateTenant(tenant.id, {
			name: workspaceName.trim(),
			settings: { firm_type: firmType, province, firm_size: firmSize }
		});
	}

	async function saveProfile() {
		if (userLoaded) {
			await api.updateCurrentUser({
				name: fullName.trim(),
				phone: phone.trim(),
				jurisdiction,
				license_type: licenseType,
				...(licensed ? { license_number: licenseNumber.trim().toUpperCase() } : {})
			});
		}
	}

	function practiceSettings() {
		return {
			practice_areas: areas
				.filter((a) => a.code === primary || otherAreaCodes.includes(a.code))
				.map((a) => ({ code: a.code, name: a.name.trim() })),
			primary_practice_area: primary
		};
	}

	// Leaves setup open: saves what is valid so far, never installs, creates or completes anything.
	async function later() {
		busy = true;
		error = '';
		try {
			if (aboutValid && workspaceValid) await saveYouAndFirm();
			if (step >= stepIds.indexOf('practice')) await api.updateTenant(tenant.id, { settings: practiceSettings() });
			onlater(await api.getTenant(tenant.id));
		} catch (err) {
			error = parseApiError(err);
		} finally {
			busy = false;
		}
	}

	// Move focus to the new step's heading so keyboard and screen-reader users land on it.
	function go(delta: number) {
		step += delta;
		void tick().then(() => stepHeading?.focus());
	}

	// Order: save profile → install starter → create sample → complete → refresh tenant.
	async function finish(mode: 'sample' | 'save') {
		busy = true;
		error = '';
		try {
			await saveProfile();
			await api.updateTenant(tenant.id, {
				name: workspaceName.trim(),
				settings: { firm_type: firmType, province, firm_size: firmSize, ...practiceSettings() }
			});
			if (installedKey || !starterKey) {
				starterFailed = false;
			} else {
				try {
					installedTemplateId = (await api.installStarterTemplate(tenant.id, starterKey)).template.id;
					installedKey = starterKey;
					starterFailed = false;
				} catch {
					starterFailed = true;
				}
			}
			if (mode !== 'sample') {
				sampleFailed = false;
			} else if (!sampleMatterId) {
				try {
					const sample = await api.createSampleMatter(tenant.id, installedTemplateId ?? undefined);
					sampleMatterId = sample.matter.id;
					sampleHasStarter = !!installedTemplateId;
					sampleFailed = false;
				} catch {
					sampleFailed = true;
				}
			}
			if (sampleMatterId && installedTemplateId && !sampleHasStarter) {
				sampleHasStarter = true;
				try {
					await api.applyTaskTemplate(tenant.id, sampleMatterId, installedTemplateId);
				} catch {
					sampleTasksFailed = true;
				}
			}
			await api.completeOnboarding(tenant.id);
			oncomplete(await api.getTenant(tenant.id), notice || undefined, sampleMatterId ?? undefined);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			busy = false;
		}
	}
</script>

<section class="mx-auto max-w-2xl rounded-lg border p-6" aria-labelledby="onboarding-title">
	<h2 id="onboarding-title" class="mb-1 text-2xl font-semibold">{m.practiceOnboarding_title()}</h2>
	<p class="mb-4 text-sm text-muted-foreground">{m.onb_framing()}</p>

	<ol class="mb-6 flex list-none flex-wrap gap-4" role="list" aria-label={m.practiceOnboarding_steps()}>
		{#each stepIds as id, i (id)}
			<li role="listitem" aria-current={step === i ? 'step' : undefined} class={step === i ? 'font-semibold' : 'text-muted-foreground'}>
				{i + 1}. {STEP_LABELS[id]()}
			</li>
		{/each}
	</ol>

	{#if error}
		<p role="alert" class="mb-4 text-destructive">{error}</p>
	{/if}

	<h3 tabindex="-1" bind:this={stepHeading} class="mb-4 text-lg font-semibold outline-none">{STEP_LABELS[current]()}</h3>

	{#if current === 'you_firm'}
		<div class="grid gap-6">
			<!-- About you fieldset -->
			<fieldset class="grid min-w-0 gap-4 border-0">
				<legend class="mb-1 text-sm font-semibold">{m.onb_youFieldset()}</legend>
				{#if profile === 'loading'}
					<div class="grid gap-2" role="status">
						<span class="sr-only">{m.practiceOnboarding_profileLoading()}</span>
						<div class="bg-muted h-9 animate-pulse rounded-md"></div>
						<div class="bg-muted h-9 animate-pulse rounded-md"></div>
						<div class="bg-muted h-9 animate-pulse rounded-md"></div>
					</div>
				{:else if profile === 'failed'}
					<div class="grid gap-2">
						<p role="alert" class="text-destructive">{m.practiceOnboarding_profileFailed()}</p>
						<div class="flex flex-wrap gap-2">
							<Button variant="outline" onclick={loadProfile}>{m.practiceOnboarding_profileRetry()}</Button>
							<Button variant="outline" onclick={() => ((profile = 'skipped'))}>{m.practiceOnboarding_profileSkip()}</Button>
						</div>
					</div>
				{:else if profile === 'skipped'}
					<p role="status" class="text-sm text-muted-foreground">{m.practiceOnboarding_profileSkipped()}</p>
				{:else}
					<div class="grid gap-2">
						<Label for="onboarding-full-name">{m.practiceOnboarding_fullName()}</Label>
						<Input id="onboarding-full-name" maxlength={255} autocomplete="name" required bind:value={fullName} />
					</div>
					<div class="grid gap-2">
						<Label for="onboarding-phone">{m.practiceOnboarding_phone()}</Label>
						<Input id="onboarding-phone" type="tel" maxlength={50} autocomplete="tel" bind:value={phone} />
						<p class="text-xs text-muted-foreground">Optional. Used for firm contact details.</p>
					</div>
					<div class="grid gap-2">
						<Label for="onboarding-jurisdiction">{m.onb_licenceProvince()}</Label>
						<NativeSelect id="onboarding-jurisdiction" bind:value={jurisdiction}>
							{#each PROVINCES as p (p.value)}
								<option value={p.value}>{p.label}</option>
							{/each}
						</NativeSelect>
						<p class="text-xs text-muted-foreground">{m.onb_licenceProvinceHelp()}</p>
					</div>
					<div class="grid gap-2">
						<Label for="onboarding-license-type">{m.practiceOnboarding_licenseType()}</Label>
						<NativeSelect id="onboarding-license-type" bind:value={licenseType}>
							{#each LICENSE_TYPES as value (value)}
								<option {value}>{licenseLabel[value]()}</option>
							{/each}
						</NativeSelect>
					</div>
					{#if licensed}
						<div class="grid gap-2">
							<Label for="onboarding-license-number">{m.practiceOnboarding_licenseNumber()}</Label>
							<Input id="onboarding-license-number" maxlength={20} placeholder={m.onb_licenceNumberPlaceholder()} bind:value={licenseNumber} />
						</div>
					{/if}
				{/if}
			</fieldset>

			<!-- Your firm fieldset -->
			<fieldset class="grid min-w-0 gap-4 border-0">
				<legend class="mb-1 text-sm font-semibold">{m.onb_firmFieldset()}</legend>
				<div class="grid gap-2">
					<Label for="onboarding-workspace-name">{m.practiceOnboarding_workspaceName()}</Label>
					<Input id="onboarding-workspace-name" maxlength={120} bind:value={workspaceName} />
				</div>
				<div class="grid gap-2">
					<Label for="onboarding-firm-type">{m.practiceOnboarding_firmType()}</Label>
					<NativeSelect id="onboarding-firm-type" bind:value={firmType}>
						{#each FIRM_TYPES as value (value)}
							<option {value}>{firmTypeLabel[value]()}</option>
						{/each}
					</NativeSelect>
				</div>
				<div class="grid gap-2">
					<Label for="onboarding-province">{m.onb_operatingProvince()}</Label>
					<NativeSelect id="onboarding-province" bind:value={province}>
						{#each PROVINCES as p (p.value)}
							<option value={p.value}>{p.label}</option>
						{/each}
					</NativeSelect>
					<p class="text-xs text-muted-foreground">{m.onb_operatingProvinceHelp()}</p>
				</div>
				<div class="grid gap-2">
					<Label for="onboarding-firm-size">{m.practiceOnboarding_firmSize()}</Label>
					<NativeSelect id="onboarding-firm-size" bind:value={firmSize}>
						{#each FIRM_SIZES as value (value)}
							<option {value}>{sizeLabel[value]()}</option>
						{/each}
					</NativeSelect>
				</div>
			</fieldset>
		</div>
	{:else if current === 'practice'}
		<div class="grid gap-6">
			<div class="grid gap-2">
				<Label for="onboarding-primary">{m.onb_primaryArea()}</Label>
				<NativeSelect id="onboarding-primary" bind:value={primary}>
					{#each DEFAULT_AREAS as area (area.code)}
						<option value={area.code}>{area.name}</option>
					{/each}
				</NativeSelect>
				<p class="text-xs text-muted-foreground">{m.onb_primaryAreaHelp()}</p>
			</div>
			<fieldset class="grid min-w-0 gap-2 border-0">
				<legend class="mb-1 text-sm font-medium">{m.onb_otherAreas()}</legend>
				{#each DEFAULT_AREAS.filter((a) => a.code !== primary) as area (area.code)}
					<label class="flex items-center gap-2 text-sm">
						<Checkbox
							checked={otherAreaCodes.includes(area.code)}
							onCheckedChange={(checked) => {
								if (checked) {
									otherAreaCodes = [...otherAreaCodes, area.code];
								} else {
									otherAreaCodes = otherAreaCodes.filter((c) => c !== area.code);
								}
							}}
						/>
						{area.name}
					</label>
				{/each}
			</fieldset>

			<fieldset class="grid min-w-0 gap-2 border-0">
				<legend class="mb-1 text-sm font-medium">{m.onb_starterHeading()}</legend>
				<p class="text-sm text-muted-foreground">{m.onb_starterBody()}</p>
				{#if startersState === 'loading'}
					<div class="flex items-center gap-2 py-2 text-sm text-muted-foreground">
						<Spinner class="size-4" />
						{m.onb_preparing()}
					</div>
				{:else if startersUnavailable}
					<p role="status" class="text-sm text-muted-foreground">{m.onb_startersUnavailable()}</p>
				{:else}
					{#each starterOptions as starter (starter.key)}
						<label class="flex items-start gap-2 rounded-lg border p-3 text-sm">
							<input type="radio" name="starter" value={starter.key} bind:group={starterKey} disabled={!!installedKey} onclick={() => (starterTouched = true)} />
							<span class="grid gap-1">
								<span class="font-medium">{starter.name}</span>
								<span class="text-muted-foreground">{starter.description}</span>
								{#if !starter.reviewed}
									<Badge variant={starterTone(false)} class="h-auto whitespace-normal">{m.practiceOnboarding_draftBadge()}</Badge>
								{/if}
							</span>
						</label>
					{/each}
				{/if}
				<!-- Start blank is always available so users can choose before starters finish loading -->
				<label class="flex items-center gap-2 rounded-lg border p-3 text-sm">
					<input type="radio" name="starter" value="" bind:group={starterKey} disabled={!!installedKey} onclick={() => (starterTouched = true)} />
					{m.practiceOnboarding_startBlank()}
				</label>
			</fieldset>
		</div>
	{:else if current === 'unlock'}
		<div class="grid gap-4">
			<p>{m.practiceOnboarding_aiUnlockBody()}</p>
			<p role="status" tabindex="-1" bind:this={unlockedNote}>{unlocked ? m.practiceOnboarding_aiUnlockDone() : ''}</p>
			{#if !unlocked}
				<AssistantUnlock
					tenantId={tenant.id}
					onUnlocked={async () => {
						unlocked = true;
						await tick();
						unlockedNote?.focus();
					}}
				/>
			{/if}
		</div>
	{:else}
		<!-- Sample step -->
		<p class="mb-6 text-muted-foreground">{m.onb_sampleBody()}</p>
	{/if}

	{#if notice}
		<p role="status" class="mt-4 text-sm text-muted-foreground">{notice}</p>
	{/if}

	<!-- Footer: ghost first (tab order), then back, then next/finish -->
	<div class="mt-6 flex flex-wrap items-center gap-2">
		<!-- ghost "I'll finish this later" — mr-auto floats it left; DOM-first so tab reaches it first -->
		<Button class="mr-auto" variant="ghost" disabled={busy} onclick={later}>{m.onb_skipLater()}</Button>

		{#if step > 0}
			<Button variant="outline" disabled={busy} onclick={() => ((error = ''), go(-1))}>{m.onboarding_back()}</Button>
		{/if}

		{#if current === 'sample'}
			<Button disabled={busy} onclick={() => finish('sample')}>
				{#if busy}
					<Spinner class="mr-2 size-4" aria-hidden="true" />
					{m.onb_creating()}
				{:else}
					{m.onb_openSample()}
				{/if}
			</Button>
			<Button variant="outline" disabled={busy} onclick={() => finish('save')}>{m.onb_finishWithoutSample()}</Button>
		{:else}
			<Button disabled={busy || nextBlocked} onclick={next}>
				{#if nextBlocked}
					<Spinner class="mr-2 size-4" aria-hidden="true" />
					{loadingLabel}
				{:else if current === 'unlock' && !unlocked}
					{m.practiceOnboarding_aiUnlockSkip()}
				{:else}
					{m.onboarding_continue()}
				{/if}
			</Button>
		{/if}
	</div>
</section>
