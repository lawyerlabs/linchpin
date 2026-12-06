import { expect, test } from '@playwright/test';
import { ensureAuthenticated, getDemoCredentials, navigateTo } from './utils';

test.beforeEach(async ({ page }, testInfo) => {
	await ensureAuthenticated(page, testInfo);
	await navigateTo(page, '/contacts', testInfo);
});

test('search navigates from unrelated screens and restores keyboard focus', async ({
	page
}, testInfo) => {
	const trigger = page.getByRole('button', { name: 'Search workspace' });
	const input = page.getByRole('combobox', { name: 'Search pages' });
	await trigger.click();
	await expect(input).toBeFocused();
	const results = page.getByRole('listbox', { name: 'Search pages' });
	await expect(input).toHaveAttribute('aria-controls', (await results.getAttribute('id'))!);
	await input.fill('no such page');
	await expect(page.getByText('No matching pages')).toBeVisible();
	await input.press('Escape');
	await expect(trigger).toBeFocused();

	const pageFilter = page.locator('.search-input');
	await pageFilter.fill('example');
	await pageFilter.press('Control+k');
	await expect(input).toBeFocused();
	await input.press('Escape');
	await expect(pageFilter).toBeFocused();
	await expect(pageFilter).toHaveValue('example');

	await page.getByRole('button', { name: 'Hide sidebar' }).click();
	await trigger.click();
	await input.fill('files');
	await input.press('Enter');
	const tenant = getDemoCredentials(testInfo).tenantId;
	await expect(page).toHaveURL(new RegExp('/files\\?tenant=' + tenant + '$'));
	await page.keyboard.press('Control+k');
	await expect(input).toBeFocused();
	await expect(page.getByRole('dialog').getByRole('option', { selected: true })).toHaveText(/Today/);
	await input.press('ArrowDown');
	await expect(page.getByRole('dialog').getByRole('option', { selected: true })).toHaveText(/Matters/);
	await input.press('ArrowUp');
	await input.press('Enter');
	await expect(page).toHaveURL(new RegExp('/dashboard\\?tenant=' + tenant + '$'));
});

test('320px mobile header opens a centered, contained search dialog', async ({ page }, testInfo) => {
	await page.setViewportSize({ width: 320, height: 568 });
	const header = page.getByRole('navigation', { name: 'Mobile navigation' });
	const trigger = header.getByRole('button', { name: 'Search workspace' });
	await trigger.click();
	const dialog = page.getByRole('dialog', { name: 'Search workspace' });
	await expect(dialog).toBeVisible();
	await expect
		.poll(async () => {
			const box = await dialog.boundingBox();
			return (
				!!box &&
				box.x >= 0 &&
				box.y >= 0 &&
				Math.abs(box.x * 2 + box.width - 320) < 2 &&
				Math.abs(box.y * 2 + box.height - 568) < 2
			);
		})
		.toBe(true);
	await dialog.getByRole('combobox').fill('contacts');
	await dialog.getByRole('option', { name: /Contacts.*Page/ }).click();
	await expect(page).toHaveURL(new RegExp('/contacts\\?tenant=' + getDemoCredentials(testInfo).tenantId));
	await page.getByRole('button', { name: 'Open navigation' }).click();
	await page.keyboard.press('Meta+k');
	await expect(dialog).toHaveCount(0);
});

test('tenant switch replaces plugin destinations and preserves the new tenant in plugin URLs', async ({
	page
}, testInfo) => {
	const first = getDemoCredentials(testInfo);
	const second = 'b0000000-0000-0000-0002-000000001250';
	await page.route('**/api/v1/me/tenants', (route) =>
		route.fulfill({
			json: [first.tenantId, second].map((id, index) => ({
				tenant: { id, name: 'Search company ' + (index + 1) },
				role: 'owner'
			}))
		})
	);
	await page.route('**/api/v1/tenants/*/plugins', (route) => {
		const label = route.request().url().includes(second) ? 'Second extension' : 'First extension';
		const plugin = (label: string, enabled: boolean) => ({
			is_enabled: enabled,
			plugin: {
				id: label,
				name: label,
				manifest: {
					frontend: {
						navigation: [{ label, path: '/contacts?tab=active&tenant=stale#records' }]
					}
				}
			}
		});
		return route.fulfill({ json: [plugin(label, true), plugin('Disabled extension', false)] });
	});
	await navigateTo(page, '/files', testInfo);
	const input = page.getByRole('combobox', { name: 'Search pages' });
	await page.keyboard.press('Meta+k');
	await input.fill('extension');
	await expect(page.getByRole('option', { name: /First extension/ })).toBeVisible();
	await expect(page.getByRole('option', { name: /Disabled extension/ })).toHaveCount(0);
	await input.press('Escape');
	await page.getByRole('button', { name: 'Search company 1' }).click();
	await page.getByRole('menuitem', { name: /Search company 2/ }).click();
	await expect(page).toHaveURL(new RegExp('tenant=' + second));
	await page.keyboard.press('Control+k');
	await input.fill('extension');
	await expect(page.getByRole('option', { name: /Second extension/ })).toBeVisible();
	await expect(page.getByRole('option', { name: /First extension/ })).toHaveCount(0);
	await input.press('Enter');
	await expect(page).toHaveURL(new RegExp('/contacts\\?tab=active&tenant=' + second + '#records$'));
});
