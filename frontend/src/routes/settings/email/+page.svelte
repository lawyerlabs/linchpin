<script lang="ts">
  import * as Alert from "#lib/components/ui/alert/index.js";
  import * as Card from "#lib/components/ui/card/index.js";
  import * as Field from "#lib/components/ui/field/index.js";
  import * as Table from "#lib/components/ui/table/index.js";
  import { Badge } from "#lib/components/ui/badge/index.js";
  import { Button } from "#lib/components/ui/button/index.js";
  import { Checkbox } from "#lib/components/ui/checkbox/index.js";
  import { Input } from "#lib/components/ui/input/index.js";
  import { Label } from "#lib/components/ui/label/index.js";
  import { Textarea } from "#lib/components/ui/textarea/index.js";
	import { onMount } from 'svelte';
	import {
		api,
		type SMTPConfig,
		type EmailLog,
		type EmailStatus,
		type TemplateType
	} from '#lib/api.ts';
	import * as m from '#lib/paraglide/messages.js';
	import SettingsPageFrame from '#lib/components/settings/SettingsPageFrame.svelte';
	import SettingsPageHeader from '#lib/components/settings/SettingsPageHeader.svelte';
	import StatusBadge, { type StatusConfig } from '#lib/components/StatusBadge.svelte';

	let selectedTenantId = $state('');
	let isLoading = $state(true);
	let error = $state('');
	let success = $state('');
	let activeTab = $state<'smtp' | 'log'>('smtp');

	// SMTP Config
	let smtpConfig = $state<SMTPConfig>({
		smtp_host: '',
		smtp_port: 587,
		smtp_username: '',
		smtp_password: '',
		smtp_from_email: '',
		smtp_from_name: '',
		smtp_use_tls: true
	});
	let isSavingSMTP = $state(false);
	let isTestingSMTP = $state(false);
	let testEmail = $state('');


	// Email Log
	let emailLog = $state<EmailLog[]>([]);

	// Status card derived state
	// is_default means the server env has SMTP; fields are blanked for security but email works.
	let emailConfigured = $derived(smtpConfig.is_default || (smtpConfig.smtp_host !== '' && smtpConfig.smtp_from_email !== ''));
	let lastSend = $derived(emailLog[0] ?? null);

	onMount(async () => {
		const urlParams = new URLSearchParams(window.location.search);
		selectedTenantId = urlParams.get('tenant') || '';

		if (!selectedTenantId) {
			const tenants = await api.getMyTenants();
			if (tenants.length > 0) {
				selectedTenantId = tenants.find((t) => t.is_default)?.tenant.id || tenants[0].tenant.id;
			}
		}

		if (selectedTenantId) {
			await loadData();
		}
		isLoading = false;
	});

	async function loadData() {
		try {
			const [config, log] = await Promise.all([
				api.getSMTPConfig(selectedTenantId),
				api.getEmailLog(selectedTenantId, 50)
			]);
			smtpConfig = config;
			emailLog = log;
		} catch (err) {
			error = err instanceof Error ? err.message : m.errors_loadFailed();
		}
	}

	async function saveSMTPConfig(e: Event) {
		e.preventDefault();
		error = '';
		success = '';
		isSavingSMTP = true;

		try {
			await api.updateSMTPConfig(selectedTenantId, smtpConfig);
			success = m.email_smtpSaved();
		} catch (err) {
			error = err instanceof Error ? err.message : m.errors_saveFailed();
		} finally {
			isSavingSMTP = false;
		}
	}

	async function testSMTPConfig() {
		if (!testEmail) {
			error = m.email_enterTestEmail();
			return;
		}

		error = '';
		success = '';
		isTestingSMTP = true;

		try {
			const result = await api.testSMTP(selectedTenantId, testEmail);
			if (result.success) {
				success = result.message;
			} else {
				error = result.message;
			}
		} catch (err) {
			error = err instanceof Error ? err.message : m.errors_saveFailed();
		} finally {
			isTestingSMTP = false;
		}
	}

	function templateTypeName(type: TemplateType): string {
		switch (type) {
			case 'invitation': return m.email_invitationEmail();
			default: return type;
		}
	}

	function formatDate(dateStr: string): string {
		return new Date(dateStr).toLocaleString('en-GB');
	}

	const statusConfig: Record<EmailStatus, StatusConfig> = {
		PENDING: { variant: 'secondary', label: 'PENDING' },
		SENT: { variant: 'success', label: 'SENT' },
		FAILED: { variant: 'destructive', label: 'FAILED' }
	};
</script>

<svelte:head>
	<title>{m.email_title()} - Linchpin</title>
</svelte:head>

<SettingsPageFrame width="section">
	<SettingsPageHeader
		scope="workspace"
		title={m.email_title()}
		description={m.email_smtpConfigDesc()}
		actions={[{ label: m.email_backToDashboard(), variant: 'secondary', href: `/dashboard?tenant=${selectedTenantId}` }]}
	/>

	{#if error}
		<Alert.Root variant="destructive">{error}</Alert.Root>
	{/if}

	{#if success}
		<Alert.Root variant="success">{success}</Alert.Root>
	{/if}

	{#if isLoading}
		<p>{m.common_loading()}</p>
	{:else}
		<!-- Email status card -->
		<Card.Root class="mb-6 p-4">
			<div class="flex flex-wrap items-start justify-between gap-4">
				<div class="flex flex-col gap-1">
					<div class="flex items-center gap-2">
						{#if emailConfigured}
							<span class="inline-flex items-center gap-1 rounded-full bg-green-100 px-2 py-0.5 text-xs font-medium text-green-800 dark:bg-green-900/30 dark:text-green-400">
								● {smtpConfig.is_default ? m.email_statusServerDefault() : m.email_statusFirmSettings()}
							</span>
						{:else}
							<span class="inline-flex items-center gap-1 rounded-full bg-yellow-100 px-2 py-0.5 text-xs font-medium text-yellow-800 dark:bg-yellow-900/30 dark:text-yellow-400">
								● {m.email_statusNotSetUp()}
							</span>
						{/if}
					</div>
					{#if smtpConfig.smtp_from_email}
						<p class="text-sm text-muted-foreground">
							{m.email_statusSendingFrom()} <span class="font-medium text-foreground">{smtpConfig.smtp_from_email}</span>
							{#if smtpConfig.smtp_from_name} ({smtpConfig.smtp_from_name}){/if}
						</p>
					{:else if smtpConfig.is_default}
						<p class="text-sm text-muted-foreground">{m.email_statusServerSender()}</p>
					{:else}
						<p class="text-sm text-muted-foreground">{m.email_statusConfigureSmtp()}</p>
					{/if}
					{#if lastSend}
						<p class="text-xs text-muted-foreground">
							{m.email_statusLastSend()} <StatusBadge status={lastSend.status} config={statusConfig} />
							· {templateTypeName(lastSend.email_type as TemplateType)} {m.email_statusTo()} {lastSend.recipient_email}
							· {formatDate(lastSend.created_at)}
							{#if lastSend.error_message} — {lastSend.error_message}{/if}
						</p>
					{/if}
				</div>
				{#if emailConfigured}
					<div class="flex items-center gap-2 flex-shrink-0">
						<Input
							type="email"
							placeholder="test@example.com"
							bind:value={testEmail}
							class="w-48"
							aria-label={m.email_statusTestRecipientLabel()}
						/>
						<Button
							variant="outline"
							size="sm"
							onclick={testSMTPConfig}
							disabled={isTestingSMTP || !testEmail}
						>
							{isTestingSMTP ? m.email_statusSendingTest() : m.email_statusSendTest()}
						</Button>
					</div>
				{/if}
			</div>
		</Card.Root>

		<div class="tabs flex gap-2 mb-6 border-b pb-2 max-[768px]:flex-wrap">
			<Button
				variant="ghost"
				aria-pressed={activeTab === 'smtp'}
				class="tab py-2 px-4 border-0 rounded-md text-muted-foreground aria-pressed:bg-primary aria-pressed:text-primary-foreground"
				onclick={() => (activeTab = 'smtp')}
			>
				{m.email_smtpConfig()}
			</Button>
			<Button
				variant="ghost"
				aria-pressed={activeTab === 'log'}
				class="tab py-2 px-4 border-0 rounded-md text-muted-foreground aria-pressed:bg-primary aria-pressed:text-primary-foreground"
				onclick={() => (activeTab = 'log')}
			>
				{m.email_log()}
			</Button>
		</div>

		{#if activeTab === 'smtp'}
			<Card.Root class="p-4 md:p-6">
				<h2>{m.email_smtpConfig()}</h2>
				<p class="text-muted text-muted-foreground">{m.email_smtpConfigDesc()}</p>
				{#if smtpConfig.is_default}
					<p class="text-muted text-muted-foreground">
						Server defaults are active. Enter values below to create a tenant-specific override.
					</p>
				{/if}

				<form onsubmit={saveSMTPConfig}>
					<div class="grid gap-4 md:grid-cols-2">
						<Field.Field class="mb-3">
							<Label for="smtp_host">{m.email_smtpHost()}</Label>
							<Input
								type="text"
								id="smtp_host"
								bind:value={smtpConfig.smtp_host}
								placeholder={smtpConfig.is_default ? '(server default)' : 'smtp.example.com'}
							/>
						</Field.Field>
						<Field.Field class="mb-3">
							<Label for="smtp_port">{m.email_port()}</Label>
							<Input
								type="number"
								id="smtp_port"
								bind:value={smtpConfig.smtp_port}
								placeholder={smtpConfig.is_default ? '(server default)' : '587'}
							/>
						</Field.Field>
					</div>

					<div class="grid gap-4 md:grid-cols-2">
						<Field.Field class="mb-3">
							<Label for="smtp_username">{m.email_username()}</Label>
							<Input
								type="text"
								id="smtp_username"
								bind:value={smtpConfig.smtp_username}
								placeholder={smtpConfig.is_default ? '(server default)' : 'user@example.com'}
							/>
						</Field.Field>
						<Field.Field class="mb-3">
							<Label for="smtp_password">{m.email_password()}</Label>
							<Input
								type="password"
								id="smtp_password"
								bind:value={smtpConfig.smtp_password}
								placeholder={smtpConfig.is_default ? '(server default)' : ''}
								aria-describedby="smtp_password_hint"
							/>
							<p id="smtp_password_hint" class="text-sm text-muted">{m.email_passwordStoredEncrypted()}</p>
						</Field.Field>
					</div>

					<div class="grid gap-4 md:grid-cols-2">
						<Field.Field class="mb-3">
							<Label for="smtp_from_email">{m.email_fromEmail()}</Label>
							<Input
								type="email"
								id="smtp_from_email"
								bind:value={smtpConfig.smtp_from_email}
								placeholder={smtpConfig.is_default ? '(server default)' : 'invoices@example.com'}
							/>
						</Field.Field>
						<Field.Field class="mb-3">
							<Label for="smtp_from_name">{m.email_fromName()}</Label>
							<Input
								type="text"
								id="smtp_from_name"
								bind:value={smtpConfig.smtp_from_name}
								placeholder={smtpConfig.is_default ? '(server default)' : 'My Company'}
							/>
						</Field.Field>
					</div>

					<Field.Field class="mb-3">
						<label class="flex items-center gap-2 checkbox-label">
							<Checkbox bind:checked={smtpConfig.smtp_use_tls} />
							{m.email_useTls()}
						</label>
					</Field.Field>

					<div class="form-actions mt-6">
						<Button type="submit" disabled={isSavingSMTP}>
							{isSavingSMTP ? m.settings_saving() : m.settings_saveSettings()}
						</Button>
					</div>
				</form>

				<hr />

				<h3>{m.email_testConfig()}</h3>
				<div class="test-form flex gap-4 items-end">
					<Field.Field class="mb-3">
						<Label for="test_email">{m.email_sendTestTo()}</Label>
						<Input
							type="email"
							id="test_email"
							bind:value={testEmail}
							placeholder="your@email.com"
						/>
					</Field.Field>
					<Button variant="outline" type="button" onclick={testSMTPConfig} disabled={isTestingSMTP}>
						{isTestingSMTP ? m.email_sending() : m.email_sendTest()}
					</Button>
				</div>
			</Card.Root>
		{/if}

		{#if activeTab === 'log'}
			<Card.Root class="p-4 md:p-6">
				<h2>{m.email_log()}</h2>
				{#if emailLog.length === 0}
					<p class="text-muted text-muted-foreground">{m.email_noEmailsSent()}</p>
				{:else}
					<div class="table-container">
						<Table.Root class="table-mobile-cards">
							<Table.Header>
								<Table.Row>
									<Table.Head>{m.common_date()}</Table.Head>
									<Table.Head>{m.email_type()}</Table.Head>
									<Table.Head>{m.email_recipient()}</Table.Head>
									<Table.Head>{m.email_subject()}</Table.Head>
									<Table.Head>{m.common_status()}</Table.Head>
								</Table.Row>
							</Table.Header>
							<Table.Body>
								{#each emailLog as log (log.id)}
									<Table.Row>
										<Table.Cell data-label={m.common_date()}
											>{formatDate(log.created_at)}</Table.Cell
										>
										<Table.Cell data-label={m.email_type()}
											>{templateTypeName(log.email_type as TemplateType)}</Table.Cell
										>
										<Table.Cell data-label={m.email_recipient()}>
											{log.recipient_name || log.recipient_email}
											{#if log.recipient_name}
												<br /><small class="text-muted text-muted-foreground"
													>{log.recipient_email}</small
												>
											{/if}
										</Table.Cell>
										<Table.Cell data-label={m.email_subject()}>{log.subject}</Table.Cell>
										<Table.Cell data-label={m.common_status()}>
											<StatusBadge status={log.status} config={statusConfig} />
											{#if log.error_message}
												<br /><small class="text-muted text-muted-foreground"
													>{log.error_message}</small
												>
											{/if}
										</Table.Cell>
									</Table.Row>
								{/each}
							</Table.Body>
						</Table.Root>
					</div>
				{/if}
			</Card.Root>
		{/if}
	{/if}
</SettingsPageFrame>
