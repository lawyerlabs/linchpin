import { expect, test, type Page } from '@playwright/test';
import { ensureAuthenticated, navigateTo } from './utils';

// The demo seed has no matters or tasks, so the task and matter reads are mocked (as in
// workflow-boards.spec.ts). Everything else, including sign-in and tenants, is live.
const MATTER = {
	id: 'e2e-matter-1',
	name: 'Commercial lease review',
	client_name: 'Synthetic Holdings',
	contact_id: 'e2e-contact-1',
	reference: 'M-001',
	stage: null,
	responsible_lawyer_name: null,
	next_key_date: null,
	outstanding_reviews: 1
};
const task = (id: string, title: string, due_date: string | null) => ({
	id,
	title,
	due_date,
	matter_id: MATTER.id,
	contact_id: MATTER.contact_id,
	board_id: 'b-1',
	column_id: 'c-1',
	tenant_id: 't',
	description: '',
	assignee_user_id: null,
	created_by: 'u',
	created_at: '2026-11-01T00:00:00Z',
	updated_at: '2026-11-01T00:00:00Z'
});
const pageOf = (items: unknown[], total = items.length) => ({ items, total, limit: 5, offset: 0 });

async function mockPracticeData(page: Page) {
	await page.route(/\/api\/v1\/tenants\/[^/]+\/(deadlines|tasks|matters)(\/[^/?]+)?(\?.*)?$/, (route) => {
		const url = new URL(route.request().url());
		const json = (body: unknown) => route.fulfill({ contentType: 'application/json', body: JSON.stringify(body) });
		if (url.pathname.endsWith('/deadlines')) {
			return json(
				url.searchParams.get('period') === 'overdue'
					? pageOf([task('e2e-t-1', 'File statement of claim', '2026-01-05')], 2)
					: pageOf([task('e2e-t-2', 'Send closing agenda', '2099-01-05')], 4)
			);
		}
		if (url.pathname.endsWith('/tasks')) return json(pageOf([task('e2e-t-3', 'Review NDA draft', null)]));
		if (url.pathname.endsWith('/matters')) return json([MATTER]);
		return json(MATTER);
	});
}

test.beforeEach(async ({ page }, testInfo) => {
	await mockPracticeData(page);
	await ensureAuthenticated(page, testInfo);
});

test('Today shows due, review and recent-matter panels', async ({ page }, testInfo) => {
	await navigateTo(page, '/dashboard', testInfo);
	await expect(page.getByRole('heading', { level: 1, name: 'Today' })).toBeVisible();

	const due = page.getByRole('region', { name: 'Due & overdue' });
	await expect(due.getByRole('link', { name: /File statement of claim/ })).toContainText(/overdue/i);
	await expect(due.getByRole('link', { name: /Send closing agenda/ })).toBeVisible();
	await expect(due.getByTestId('today-due-counts')).toHaveText('2 overdue · 4 upcoming');
	await expect(due.getByRole('link', { name: 'All my deadlines' })).toHaveAttribute('href', /\/boards\/deadlines\?tenant=/);

	const waiting = page.getByRole('region', { name: 'Waiting on me' });
	await expect(waiting.getByRole('link', { name: /Review NDA draft/ })).toHaveAttribute(
		'href',
		new RegExp(`/boards\\?matter=${MATTER.id}&task=e2e-t-3&tenant=`)
	);

	const recent = page.getByRole('region', { name: 'Recent matters', exact: true });
	await expect(recent).toContainText('you open appear here');

	await navigateTo(page, `/matters/${MATTER.id}`, testInfo);
	await expect(page.getByRole('heading', { level: 1, name: MATTER.name })).toBeVisible();
	// Opening a matter records it for Today's Recent panel.
	await expect
		.poll(() => page.evaluate(() => Object.keys(localStorage).filter((key) => key.startsWith('recent-matters:')).map((key) => localStorage.getItem(key))))
		.toContainEqual(JSON.stringify([MATTER.id]));
	await navigateTo(page, '/dashboard', testInfo);
	await expect(recent.getByRole('link', { name: new RegExp(MATTER.name) })).toHaveAttribute(
		'href',
		new RegExp(`/matters/${MATTER.id}\\?tenant=`)
	);
});

test('Today fits 320px and 200% zoom without horizontal page scroll', async ({ page }, testInfo) => {
	await page.setViewportSize({ width: 320, height: 640 });
	await navigateTo(page, '/dashboard', testInfo);
	await expect(page.getByRole('region', { name: 'Due & overdue' })).toBeVisible();
	for (const zoom of ['1', '2']) {
		await page.evaluate((value) => (document.documentElement.style.zoom = value), zoom);
		const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
		expect(overflow, `zoom ${zoom}`).toBeLessThanOrEqual(1);
	}
});
