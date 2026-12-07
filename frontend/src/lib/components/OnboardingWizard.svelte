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
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { NativeSelect } from '#lib/components/ui/native-select/index.js';

	// Values mirror internal/tenant/practice.go and user_profile.go exactly. Codes are strings: "00" is not "0".
	const LICENSE_TYPES = ['none', 'lawyer', 'paralegal'] as const;
	const FIRM_TYPES = ['law', 'paralegal', 'consulting', 'other'] as const;
	const PROVINCES = ['AB', 'BC', 'MB', 'NB', 'NL', 'NS', 'NT', 'NU', 'ON', 'PE', 'QC', 'SK', 'YT'];
	const FIRM_SIZES = ['solo', '2-5', '6-15', '16+'] as const;
	const CLIENT_GROUPS = ['individuals', 'businesses', 'nonprofits', 'government'] as const;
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
		oncomplete
	}: {
		tenant: Tenant;
		/** notice is set when setup finished but a starter board or sample matter could not be created. */
		oncomplete: (updated: Tenant, notice?: string) => void;
	} = $props();

	type StepId = 'about' | 'firm' | 'practice' | 'unlock' | 'sample';
	const STEP_LABELS: Record<StepId, () => string> = {
		about: () => m.practiceOnboarding_about(),
		firm: () => m.practiceOnboarding_firm(),
		practice: () => m.practiceOnboarding_practice(),
		unlock: () => m.practiceOnboarding_aiUnlock(),
		sample: () => m.practiceOnboarding_sample()
	};
	// The unlock step joins the list only when the install can unlock the assistant (see loadUnlock).
	let unlockOffered = $state(false);
	let unlocked = $state(false);
	let unlockedNote = $state<HTMLElement>();
	const stepIds = $derived<StepId[]>(
		unlockOffered ? ['about', 'firm', 'practice', 'unlock', 'sample'] : ['about', 'firm', 'practice', 'sample']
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
	const clientLabel = {
		individuals: () => m.practiceOnboarding_client_individuals(),
		businesses: () => m.practiceOnboarding_client_businesses(),
		nonprofits: () => m.practiceOnboarding_client_nonprofits(),
		government: () => m.practiceOnboarding_client_government()
	};

	// The wizard is keyed by tenant id, so reading the initial prop once is intended.
	// svelte-ignore state_referenced_locally
	const s = tenant.settings;
	let step = $state(0);
	const current = $derived(stepIds[step]);
	// About you: loaded from /me. Fields stay hidden until the load settles so a late response
	// never overwrites typing. On failure the user retries or explicitly skips the profile save.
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
	let matterLabel = $state(s?.matter_label || 'Matter');
	// Your practice
	let areas = $state<PracticeArea[]>(
		(s?.practice_areas?.length ? s.practice_areas : DEFAULT_AREAS).map((a) => ({ ...a }))
	);
	// Default to the first client-facing area; "00" is internal.
	let primary = $state(s?.primary_practice_area || '10');
	let clients = $state<string[]>(s?.clients_served ? [...s.clients_served] : []);
	let description = $state(s?.practice_description ?? '');
	let starters = $state<StarterTemplate[]>([]);
	let starterKey = $state('');
	let starterTouched = false;
	let startersState = $state<'idle' | 'loading' | 'done'>('idle');
	let startersUnavailable = $state(false);

	let busy = $state(false);
	let error = $state('');
	// Remember what already succeeded so a retry after a later failure never repeats it. At most one
	// starter is installed per wizard; a failed install created nothing, so a retry tries again.
	let installedKey = $state('');
	let installedTemplateId = $state<string | null>(null);
	// The sample is one per firm, so it is created once; if it was made before the starter
	// installed, the recovered starter's tasks are applied to it on a later retry.
	let sampleMatterId = $state<string | null>(null);
	let sampleHasStarter = $state(false);
	// Unresolved failures. Each clears only when its step later succeeds or is no longer wanted,
	// so a retry that fails elsewhere never hides them and completion passes them on.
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
	const areasValid = $derived(
		areas.length > 0 &&
			areas.every((a) => a.name.trim().length > 0 && a.name.trim().length <= 60) &&
			areas.some((a) => a.code === primary)
	);
	// Starters suited to the primary area come first; "Start blank" is always offered.
	const starterOptions = $derived(
		[...starters].sort(
			(a, b) => Number(b.practice_areas.includes(primary)) - Number(a.practice_areas.includes(primary))
		)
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

	// Optional step: any failure leaves it out, since AI must never block onboarding. It is added only
	// while the user is still before it, so the step list never shifts under them. The unlock itself
	// happens in AssistantUnlock when the code is confirmed, never in finish().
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

	async function loadStarters() {
		if (startersState !== 'idle') return;
		startersState = 'loading';
		try {
			starters = await api.listStarterTemplates(tenant.id);
			// Never override a choice the user made while the list was loading.
			if (!starterTouched) starterKey = starters.find((x) => x.practice_areas.includes(primary))?.key ?? '';
		} catch {
			startersUnavailable = true;
		} finally {
			startersState = 'done';
		}
	}

	function next() {
		error = '';
		if (current === 'about' && (profile === 'loading' || profile === 'failed')) return;
		if (current === 'about' && !aboutValid) {
			error = m.practiceOnboarding_invalidAbout();
			return;
		}
		if (current === 'firm' && !workspaceValid) {
			error = m.practiceOnboarding_workspaceRequired();
			return;
		}
		// Leaving before the list settles would let a late response pick a starter the user never saw.
		if (current === 'practice' && startersState === 'loading') return;
		if (current === 'practice' && !areasValid) {
			error = m.practiceOnboarding_invalidAreas();
			return;
		}
		step += 1;
		if (current === 'practice') void loadStarters();
	}

	// Order: save profile → install starter → create sample → complete → refresh tenant.
	// A failed save keeps the draft on screen; starter and sample failures never block completion.
	// Skip only completes, so wizard defaults never overwrite existing settings.
	async function finish(mode: 'sample' | 'save' | 'skip') {
		busy = true;
		error = '';
		try {
			if (mode !== 'skip') {
				if (userLoaded) {
					await api.updateCurrentUser({
						name: fullName.trim(),
						phone: phone.trim(),
						jurisdiction,
						license_type: licenseType,
						...(licensed ? { license_number: licenseNumber.trim().toUpperCase() } : {})
					});
				}
				// The server treats empty values as "unchanged", so they are omitted rather than sent
				// as if they cleared the saved answer; the form says so beside those fields.
				await api.updateTenant(tenant.id, {
					name: workspaceName.trim(),
					settings: {
						firm_type: firmType,
						province,
						firm_size: firmSize,
						practice_areas: areas.map((a) => ({ code: a.code, name: a.name.trim() })),
						primary_practice_area: primary,
						...(clients.length ? { clients_served: clients } : {}),
						...(description.trim() ? { practice_description: description.trim() } : {}),
						...(matterLabel.trim() ? { matter_label: matterLabel.trim() } : {})
					}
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
			// A sample that already exists gets the starter's tasks once the starter is installed.
			// Applying is not idempotent on the server (each call adds new tasks) and may commit even
			// if the response is lost, so it is attempted at most once; a failure is reported, not retried.
			if (sampleMatterId && installedTemplateId && !sampleHasStarter) {
				sampleHasStarter = true;
				try {
					await api.applyTaskTemplate(tenant.id, sampleMatterId, installedTemplateId);
				} catch {
					sampleTasksFailed = true;
				}
			}
			await api.completeOnboarding(tenant.id);
			oncomplete(await api.getTenant(tenant.id), notice || undefined);
		} catch (err) {
			error = parseApiError(err);
		} finally {
			busy = false;
		}
	}
</script>

<section class="mx-auto max-w-2xl rounded-lg border p-6" aria-labelledby="onboarding-title">
	<h2 id="onboarding-title" class="mb-4 text-2xl font-semibold">{m.practiceOnboarding_title()}</h2>
	<ol class="mb-6 flex flex-wrap gap-4" aria-label={m.practiceOnboarding_steps()}>
		{#each stepIds as id, i (id)}
			<li aria-current={step === i ? 'step' : undefined} class={step === i ? 'font-semibold' : 'text-muted-foreground'}>
				{i + 1}. {STEP_LABELS[id]()}
			</li>
		{/each}
	</ol>

	{#if error}
		<p role="alert" class="mb-4 text-destructive">{error}</p>
	{/if}

	{#if current === 'about' && profile === 'loading'}
		<p role="status">{m.practiceOnboarding_profileLoading()}</p>
	{:else if current === 'about' && profile === 'failed'}
		<div class="grid gap-2">
			<p role="alert" class="text-destructive">{m.practiceOnboarding_profileFailed()}</p>
			<div class="flex flex-wrap gap-2">
				<Button variant="outline" onclick={loadProfile}>{m.practiceOnboarding_profileRetry()}</Button>
				<Button variant="outline" onclick={() => ((profile = 'skipped'), (step = 1))}>{m.practiceOnboarding_profileSkip()}</Button>
			</div>
		</div>
	{:else if current === 'about' && profile === 'skipped'}
		<p role="status">{m.practiceOnboarding_profileSkipped()}</p>
	{:else if current === 'about'}
		<div class="grid gap-4">
			<div class="grid gap-2">
				<Label for="onboarding-full-name">{m.practiceOnboarding_fullName()}</Label>
				<Input id="onboarding-full-name" maxlength={255} autocomplete="name" bind:value={fullName} />
			</div>
			<div class="grid gap-2">
				<Label for="onboarding-phone">{m.practiceOnboarding_phone()}</Label>
				<Input id="onboarding-phone" type="tel" maxlength={50} autocomplete="tel" bind:value={phone} />
			</div>
			<div class="grid gap-2">
				<Label for="onboarding-jurisdiction">{m.practiceOnboarding_jurisdiction()}</Label>
				<NativeSelect id="onboarding-jurisdiction" bind:value={jurisdiction}>
					{#each PROVINCES as value (value)}
						<option {value}>{value}</option>
					{/each}
				</NativeSelect>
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
					<Input id="onboarding-license-number" maxlength={20} bind:value={licenseNumber} />
				</div>
			{/if}
		</div>
	{:else if current === 'firm'}
		<div class="grid gap-4">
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
				<Label for="onboarding-province">{m.practiceOnboarding_province()}</Label>
				<NativeSelect id="onboarding-province" bind:value={province}>
					{#each PROVINCES as value (value)}
						<option {value}>{value}</option>
					{/each}
				</NativeSelect>
			</div>
			<div class="grid gap-2">
				<Label for="onboarding-firm-size">{m.practiceOnboarding_firmSize()}</Label>
				<NativeSelect id="onboarding-firm-size" bind:value={firmSize}>
					{#each FIRM_SIZES as value (value)}
						<option {value}>{sizeLabel[value]()}</option>
					{/each}
				</NativeSelect>
			</div>
			<div class="grid gap-2">
				<Label for="onboarding-matter-label">{m.practiceOnboarding_matterLabel()}</Label>
				<Input id="onboarding-matter-label" maxlength={40} bind:value={matterLabel} />
			</div>
		</div>
	{:else if current === 'practice'}
		<div class="grid gap-4">
			<fieldset class="grid gap-2">
				<legend class="mb-1 text-sm font-medium">{m.practiceOnboarding_areas()}</legend>
				{#each areas as area, i (area.code)}
					<div class="flex items-center gap-2">
						<span class="w-8 text-sm text-muted-foreground">{area.code}</span>
						<Input
							aria-label={m.practiceOnboarding_areaName({ code: area.code })}
							maxlength={60}
							bind:value={areas[i].name}
						/>
					</div>
				{/each}
			</fieldset>
			<div class="grid gap-2">
				<Label for="onboarding-primary">{m.practiceOnboarding_primary()}</Label>
				<NativeSelect id="onboarding-primary" bind:value={primary}>
					{#each areas as area (area.code)}
						<option value={area.code}>{area.code} {area.name}</option>
					{/each}
				</NativeSelect>
			</div>
			<fieldset class="grid gap-2">
				<legend class="mb-1 text-sm font-medium">{m.practiceOnboarding_clients()}</legend>
				{#each CLIENT_GROUPS as value (value)}
					<label class="flex items-center gap-2 text-sm">
						<input type="checkbox" {value} bind:group={clients} />
						{clientLabel[value]()}
					</label>
				{/each}
				{#if s?.clients_served?.length}
					<p class="text-xs text-muted-foreground">{m.practiceOnboarding_emptyKeepsSaved()}</p>
				{/if}
			</fieldset>
			<div class="grid gap-2">
				<Label for="onboarding-description">{m.practiceOnboarding_description()}</Label>
				<textarea
					id="onboarding-description"
					class="min-h-20 rounded-lg border p-2 text-sm"
					maxlength={2000}
					bind:value={description}
				></textarea>
				{#if s?.practice_description}
					<p class="text-xs text-muted-foreground">{m.practiceOnboarding_emptyKeepsSaved()}</p>
				{/if}
			</div>
			<fieldset class="grid gap-2">
				<legend class="mb-1 text-sm font-medium">{m.practiceOnboarding_starter()}</legend>
				<p class="text-sm text-muted-foreground">{m.practiceOnboarding_starterBody()}</p>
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
				<label class="flex items-center gap-2 rounded-lg border p-3 text-sm">
					<input type="radio" name="starter" value="" bind:group={starterKey} disabled={!!installedKey} onclick={() => (starterTouched = true)} />
					{m.practiceOnboarding_startBlank()}
				</label>
			</fieldset>
		</div>
	{:else if current === 'unlock'}
		<div class="grid gap-4">
			<p>{m.practiceOnboarding_aiUnlockBody()}</p>
			<!-- Always mounted so the announcement is read; focus moves here because the form (and its focused button) unmounts. -->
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
		<p class="mb-4">{m.practiceOnboarding_sampleBody()}</p>
	{/if}

	{#if current === 'practice' && startersUnavailable}
		<p role="status" class="mt-4 text-sm text-muted-foreground">{m.practiceOnboarding_startersUnavailable()}</p>
	{/if}
	{#if notice}
		<p role="status" class="mt-4 text-sm text-muted-foreground">{notice}</p>
	{/if}

	<div class="mt-6 flex flex-wrap gap-2">
		{#if step > 0}
			<Button variant="outline" disabled={busy} onclick={() => ((error = ''), (step -= 1))}>{m.onboarding_back()}</Button>
		{/if}
		{#if step < stepIds.length - 1}
			<Button disabled={busy ||
					(current === 'about' && (profile === 'loading' || profile === 'failed')) ||
					(current === 'practice' && startersState === 'loading')}
				onclick={next}>{current === 'unlock' && !unlocked ? m.practiceOnboarding_aiUnlockSkip() : m.onboarding_continue()}</Button>
		{:else}
			<Button disabled={busy} onclick={() => finish('sample')}>{m.practiceOnboarding_createSample()}</Button>
			<Button variant="outline" disabled={busy} onclick={() => finish('save')}>{m.practiceOnboarding_finishWithoutSample()}</Button>
		{/if}
		<Button variant="ghost" disabled={busy} onclick={() => finish('skip')}>{m.practiceOnboarding_skip()}</Button>
	</div>
</section>
