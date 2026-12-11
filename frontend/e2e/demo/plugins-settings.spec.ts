import { test, expect, type Page, type TestInfo } from '@playwright/test';
import { ensureAuthenticated, navigateTo, ensureDemoTenant, waitForRouteReady } from './utils';

interface TenantPluginPayload {
	plugin_id: string;
	is_enabled: boolean;
	plugin?: {
		name: string;
		display_name: string;
	};
}

interface PluginPayload {
	id: string;
	name: string;
	display_name: string;
	repository_url: string;
	state: string;
	manifest?: {
		permissions?: string[];
	};
}

const demoPluginName = 'Demo Contacts Sync';
const demoPluginSlug = 'demo-contacts-sync';
const demoInstallPluginName = 'Demo Admin Install';
const demoInstallPluginSlug = 'demo-admin-install';
const demoInstallRepositoryUrl = 'https://github.com/lawyerlabs/linchpin-demo-admin-plugin';
const expectInstanceOperator = process.env.EXPECT_INSTANCE_OPERATOR === 'true';
const operatorDeniedMessage = 'Instance operator access required';

function responsePath(responseUrl: string) {
	return new URL(responseUrl).pathname;
}

async function openPluginsPage(page: Page, testInfo: TestInfo): Promise<TenantPluginPayload[]> {
	const tenantPluginsLoaded = page.waitForResponse((response) => {
		const url = new URL(response.url());
		return (
			response.request().method() === 'GET' &&
			url.pathname.match(/\/api\/v1\/tenants\/[^/]+\/plugins$/) !== null &&
			response.status() === 200
		);
	});
	const permissionsLoaded = page.waitForResponse(
		(response) =>
			response.request().method() === 'GET' &&
			new URL(response.url()).pathname === '/api/v1/admin/plugins/permissions' &&
			response.status() === 200
	);

	await navigateTo(page, '/settings/plugins', testInfo, { waitForNetworkIdle: false });
	const [tenantPluginsResponse] = await Promise.all([tenantPluginsLoaded, permissionsLoaded]);
	await waitForRouteReady(page, 'main h1, main .plugins-list, main .empty-state, main [data-slot=alert][data-variant=destructive]');
	return (await tenantPluginsResponse.json()) as TenantPluginPayload[];
}

async function openAdminPluginsPage(page: Page, testInfo: TestInfo) {
	const pluginsLoaded = page.waitForResponse(
		(response) =>
			response.request().method() === 'GET' &&
			new URL(response.url()).pathname === '/api/v1/admin/plugins'
	);
	const registriesLoaded = page.waitForResponse(
		(response) =>
			response.request().method() === 'GET' &&
			new URL(response.url()).pathname === '/api/v1/admin/plugin-registries'
	);
	const permissionsLoaded = page.waitForResponse(
		(response) =>
			response.request().method() === 'GET' &&
			new URL(response.url()).pathname === '/api/v1/admin/plugins/permissions'
	);

	await navigateTo(page, '/admin/plugins', testInfo, { waitForNetworkIdle: false });
	const [plugins, registries, permissions] = await Promise.all([pluginsLoaded, registriesLoaded, permissionsLoaded]);
	await waitForRouteReady(page, 'main h1, main .plugins-grid, main .plugin-card, main .empty-state, main [data-slot=alert][data-variant=destructive]');
	return { plugins, registries, permissions };
}

test.describe('Plugins Settings View', () => {
	test('toggles a tenant plugin and loads the admin plugins route', async ({ page }, testInfo) => {
		await ensureAuthenticated(page, testInfo);
		await ensureDemoTenant(page, testInfo);

		const tenantPlugins = await openPluginsPage(page, testInfo);

		await expect(page.getByRole('heading', { name: /plugin|extension|integration/i }).first()).toBeVisible();
		await expect(page.locator('.plugins-list, .empty-state, [data-slot=alert][data-variant=destructive]').first()).toBeVisible();

		const demoPlugin = tenantPlugins.find((plugin) => plugin.plugin?.name === demoPluginSlug);
		expect(demoPlugin, `${demoPluginSlug} should be seeded for demo plugin workflow coverage`).toBeTruthy();
		expect(demoPlugin?.is_enabled).toBe(false);

		const pluginCard = page.locator('.plugin-card').filter({ hasText: demoPluginName }).first();
		await expect(pluginCard).toBeVisible();
		await expect(pluginCard.locator('.plugin-info')).toContainText(demoPluginName);
		await expect(pluginCard.locator('[data-slot=badge]')).toContainText(/disabled|keelatud/i);
		await expect(pluginCard.locator('.permission-badge')).toContainText('storage:read');

		const enableResponsePromise = page.waitForResponse((response) => {
			return (
				response.request().method() === 'POST' &&
				new RegExp(`/api/v1/tenants/[^/]+/plugins/${demoPlugin!.plugin_id}/enable$`).test(
					responsePath(response.url())
				)
			);
		});
		await pluginCard.getByRole('button', { name: /enable|aktiveeri|luba/i }).click();
		const enableResponse = await enableResponsePromise;
		expect(enableResponse.ok()).toBeTruthy();
		const enabledPlugin = (await enableResponse.json()) as TenantPluginPayload;
		expect(enabledPlugin.plugin_id).toBe(demoPlugin?.plugin_id);
		expect(enabledPlugin.is_enabled).toBe(true);
		await expect(pluginCard.locator('[data-slot=badge]')).toContainText(/enabled|lubatud/i);

		const disableResponsePromise = page.waitForResponse((response) => {
			return (
				response.request().method() === 'POST' &&
				new RegExp(`/api/v1/tenants/[^/]+/plugins/${demoPlugin!.plugin_id}/disable$`).test(
					responsePath(response.url())
				)
			);
		});
		await pluginCard.getByRole('button', { name: /disable|keela/i }).click();
		await page.getByRole('alertdialog').getByRole('button', { name: /disable|keela/i }).click();
		const disableResponse = await disableResponsePromise;
		expect(disableResponse.ok()).toBeTruthy();
		const disabledPlugin = (await disableResponse.json()) as { status: string };
		expect(disabledPlugin.status).toBe('disabled');
		await expect(pluginCard.locator('[data-slot=badge]')).toContainText(/disabled|keelatud/i);

		const responses = await openAdminPluginsPage(page, testInfo);
		expect(responses.permissions.status()).toBe(200);
		if (!expectInstanceOperator) {
			expect(responses.plugins.status()).toBe(403);
			expect(responses.registries.status()).toBe(403);
			expect(await responses.plugins.text()).toContain(operatorDeniedMessage);
			expect(await responses.registries.text()).toContain(operatorDeniedMessage);
			await expect(page.locator('main [data-slot=alert][data-variant=destructive]'))
				.toContainText(operatorDeniedMessage);
			return;
		}

		expect(responses.plugins.status()).toBe(200);
		expect(responses.registries.status()).toBe(200);
		const adminPlugins = (await responses.plugins.json()) as PluginPayload[];
		expect(
			adminPlugins.find((plugin) => plugin.repository_url === demoInstallRepositoryUrl),
			`${demoInstallPluginSlug} should be cleaned by demo reset before install workflow`
		).toBeFalsy();

		await expect(page.getByRole('heading', { name: /plugin|admin/i }).first()).toBeVisible();
		await expect(page.locator('main .plugins-grid, main .plugin-card, main .empty-state').first()).toBeVisible();
		await expect(page.locator('main .plugin-card').filter({ hasText: demoPluginName })).toBeVisible();
		await expect(page.getByRole('button', { name: /search plugins|install from url/i }).first()).toBeVisible();

		await page.getByRole('button', { name: /install from url/i }).click();
		const installModal = page.getByRole('dialog').filter({ hasText: /install plugin/i }).first();
		await expect(installModal).toBeVisible();
		await installModal.locator('#installUrl').fill(demoInstallRepositoryUrl);

		const installResponsePromise = page.waitForResponse(
			(response) =>
				response.request().method() === 'POST' &&
				new URL(response.url()).pathname === '/api/v1/admin/plugins/install'
		);
		await installModal.getByRole('button', { name: /install plugin/i }).click();
		const installResponse = await installResponsePromise;
		expect(installResponse.status()).toBe(201);
		const installedPlugin = (await installResponse.json()) as PluginPayload;
		expect(installedPlugin.name).toBe(demoInstallPluginSlug);
		expect(installedPlugin.display_name).toBe(demoInstallPluginName);
		expect(installedPlugin.repository_url).toBe(demoInstallRepositoryUrl);
		expect(installedPlugin.state).toBe('installed');

		const installedCard = page.locator('main .plugin-card').filter({ hasText: demoInstallPluginName });
		await expect(installedCard).toBeVisible();
		await expect(installedCard.locator('[data-slot=badge]')).toContainText(/installed|paigaldatud/i);
		await expect(installedCard.locator('.permission-badge')).not.toBeVisible();
		await expect(page.locator('[data-slot=alert][data-variant=success]')).toContainText(demoInstallPluginName);

		const uninstallResponsePromise = page.waitForResponse(
			(response) =>
				response.request().method() === 'DELETE' &&
				new URL(response.url()).pathname === `/api/v1/admin/plugins/${installedPlugin.id}`
		);
		await installedCard.getByRole('button', { name: /uninstall|eemalda/i }).click();
		await page.getByRole('alertdialog').getByRole('button', { name: /uninstall|eemalda/i }).click();
		const uninstallResponse = await uninstallResponsePromise;
		expect(uninstallResponse.status()).toBe(204);
		await expect(installedCard).toHaveCount(0);
	});
});
