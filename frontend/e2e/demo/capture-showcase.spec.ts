import { expect, test, type Page, type Locator } from '@playwright/test';
import { randomUUID, createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { mkdirSync, writeFileSync } from 'node:fs';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';

// Local-only capture of real branch-API-backed UI for frontend/static/showcase.
// Writes ONLY when SHOWCASE_DISPOSABLE_STACK=true is set by an operator who started an
// isolated API + Postgres for this run (see frontend/scripts/capture-showcase.md).
// Provisions a throwaway user + tenant with synthetic sample records. No route mocks,
// no DOM mutation, no auth-setup dependency (see playwright.showcase.config.ts).
const here = path.dirname(fileURLToPath(import.meta.url));
const SAMPLE_DATE = '2027-03-02';
const OUT_DIR = process.env.SHOWCASE_OUT_DIR ?? path.join(here, '..', '..', 'static', 'showcase');
const DISPOSABLE = process.env.SHOWCASE_DISPOSABLE_STACK === 'true';
const sha256 = (buf: Buffer) => createHash('sha256').update(buf).digest('hex');

// Records the capture source state so the publish step can reject stale or dirty-tree mixes.
const gitState = () => {
	const repo = path.join(here, '..', '..', '..');
	const head = execFileSync('git', ['rev-parse', 'HEAD'], { cwd: repo, encoding: 'utf8' }).trim();
	const branch = execFileSync('git', ['rev-parse', '--abbrev-ref', 'HEAD'], { cwd: repo, encoding: 'utf8' }).trim();
	const dirty = execFileSync('git', ['status', '--porcelain'], { cwd: repo, encoding: 'utf8' }).trim() !== '';
	return { head, branch, dirty };
};

const loopback = (url: string) => ['localhost', '127.0.0.1', '[::1]'].includes(new URL(url).hostname);

test.describe.configure({ mode: 'serial' });

// Ready = visible, opacity 1, and no running CSS animation/transition in the element or any
// ancestor-subtree. Checked on the locator and every ancestor so a fading sheet/dialog counts.
async function settled(locator: Locator) {
	await expect(locator).toBeVisible({ timeout: 15000 });
	await expect
		.poll(
			() =>
				locator.evaluate((el) => {
					for (let node: Element | null = el; node; node = node.parentElement) {
						const style = getComputedStyle(node);
						if (Number(style.opacity) !== 1) return false;
						if (node.getAnimations().some((a) => a.playState === 'running' || a.playState === 'pending')) return false;
					}
					return !el.getAnimations({ subtree: true }).some((a) => a.playState !== 'finished' && a.playState !== 'idle');
				}),
			{ timeout: 15000, intervals: [100, 200, 300] }
		)
		.toBe(true);
}

// Mobile only: the subject must sit inside the phone viewport and not under the fixed bottom nav.
// Scrolls the real page to the subject; no DOM mutation. Fails loudly if it cannot be shown.
async function revealInViewport(page: Page, locator: Locator) {
	await expect
		.poll(
			async () => {
				// Scroll the real page each attempt: block 'center' keeps the row clear of the fixed bottom nav.
				await locator.evaluate((el) => el.scrollIntoView({ block: 'center', inline: 'nearest' }));
				const box = await locator.boundingBox();
				const vp = page.viewportSize();
				if (!box || !vp) return 'missing';
				if (box.x < 0 || box.y < 0 || box.x + box.width > vp.width || box.y + box.height > vp.height) return 'outside';
				const bottomNav = await page.evaluate(() => {
					const nav = document.querySelector('nav[aria-label="Mobile navigation"]');
					return nav ? nav.getBoundingClientRect().top : null;
				});
				if (bottomNav !== null && box.y + box.height > bottomNav) {
					const info = await locator.evaluate((el) => {
						const scroller = [];
						for (let n: Element | null = el; n; n = n.parentElement) {
							const cs = getComputedStyle(n);
							if (/(auto|scroll)/.test(cs.overflowY)) scroller.push(`${n.tagName}.${String(n.className).slice(0, 60)}`);
						}
						return `${el.tagName}.${String(el.className).slice(0, 60)} scrollers=${scroller.slice(0, 2).join('|')}`;
					});
					return `occluded-by-nav box=${Math.round(box.y)}..${Math.round(box.y + box.height)} nav=${Math.round(bottomNav)} ${info}`;
				}
				return 'ok';
			},
			{ timeout: 15000, message: 'subject must be fully visible above the bottom nav' }
		)
		.toBe('ok');
}

type Flow = {
	matter: { id: string };
	board: { id: string };
	task: { id: string };
	q: string;
	shot: (p: Page, name: string, route: string, ready: Locator | Locator[], reveal?: boolean) => Promise<void>;
};

// Desktop flow: sidebar navigation and Search workspace dialog. Shots use the names the publish script expects.
async function runDesktop(page: Page, { matter, board, task, q, shot }: Flow) {
	await page.goto('/matters/' + matter.id + q);
	await shot(page, 'matter-workspace', '/matters/:matterId', [
		page.getByRole('heading', { name: 'Lease negotiation', level: 1 }),
		page.locator('time[datetime="' + SAMPLE_DATE + '"]'),
		page.getByRole('link', { name: /Outstanding reviews/ }),
		page.locator('section[aria-labelledby="matter-tasks-heading"]').getByRole('link', { name: 'All tasks on the board' })
	]);

	await page.goto('/boards' + q + '&board=' + board.id);
	await shot(page, 'workflow-board', '/boards?board=:boardId', [page.getByTestId('workflow-card-' + task.id)]);

	await page.goto('/boards' + q + '&matter=' + matter.id + '&pending_review=true&board=' + board.id + '&task=' + task.id);
	const sheet = page.getByTestId('task-detail-sheet');
	await shot(page, 'task-review', '/boards?matter=:matterId&pending_review=true&board=:boardId&task=:taskId', [
		sheet,
		sheet.getByText('Sample draft text for lease rider', { exact: true }),
		sheet.getByRole('button', { name: /Approve draft v1/ })
	]);

	await page.goto('/matters' + q);
	await expect(page.getByRole('heading', { name: 'Matters', level: 1 })).toBeVisible();
	await page.getByRole('button', { name: 'Search workspace' }).click();
	const dialog = page.getByRole('dialog', { name: 'Search workspace' });
	await settled(dialog);
	await dialog.getByPlaceholder('Search pages').fill('Lease');
	await shot(page, 'workspace-search', '/matters (search dialog)', [
		dialog.locator('[data-command-item][data-value*="\\"matter\\""]').filter({ hasText: 'Lease negotiation' })
	]);
	await page.keyboard.press('Escape');

	// Retained Files page (replaces the removed /documents review queue). Asset key kept as document-review.
	await page.goto('/files' + q);
	await shot(page, 'document-review', '/files', [
		page.getByRole('heading', { name: 'Files', level: 1 }),
		page.getByRole('button', { name: 'Download sample-lease-rider.txt' })
	]);

}

// Phone flow: the two accepted assets only (matter-workspace, task-review). The board, document
// and search phone assets are withheld; see capture-run.json omitted and the runbook.
async function runMobile(page: Page, { matter, board, task, q, shot }: Flow) {
	const m = (name: string) => name + '-mobile';
	await page.goto('/matters/' + matter.id + q);
	await shot(page, m('matter-workspace'), '/matters/:matterId', [
		page.getByRole('heading', { name: 'Lease negotiation', level: 1 }),
		page.locator('time[datetime="' + SAMPLE_DATE + '"]'),
		page.getByRole('link', { name: /Outstanding reviews/ }),
		page.locator('section[aria-labelledby="matter-tasks-heading"]').getByRole('link', { name: 'All tasks on the board' })
	], true);

	await page.goto('/boards' + q + '&matter=' + matter.id + '&pending_review=true&board=' + board.id + '&task=' + task.id);
	const sheet = page.getByTestId('task-detail-sheet');
	// The task sheet is itself a full-height fixed layer (it covers the nav by design), so the
	// occlusion rule applies to its content: draft text and approve action must be above the nav.
	await shot(page, m('task-review'), '/boards?matter=:matterId&pending_review=true&board=:boardId&task=:taskId', [
		sheet,
		sheet.getByText('Sample draft text for lease rider', { exact: true }),
		sheet.getByRole('button', { name: /Approve draft v1/ })
	], false);
	await revealInViewport(page, sheet.getByRole('button', { name: /Approve draft v1/ }));
}

test('capture real-data showcase screenshots', async ({ page, request, baseURL }) => {
	const apiURL = process.env.PUBLIC_API_URL;
	test.skip(
		!DISPOSABLE || !baseURL || !apiURL || !loopback(baseURL) || !loopback(apiURL),
		'Showcase capture requires SHOWCASE_DISPOSABLE_STACK=true and a loopback disposable stack'
	);
	test.setTimeout(240000);

	const api = apiURL + '/api/v1';
	const suffix = randomUUID();
	const credentials = { email: `showcase-${suffix}@example.com`, password: randomUUID() };
	await expect(await request.post(api + '/auth/register', { data: { ...credentials, name: 'Sample reviewer' } })).toBeOK();
	const login = await request.post(api + '/auth/login', { data: credentials });
	await expect(login).toBeOK();
	const tokens = await login.json();
	const headers = { Authorization: 'Bearer ' + tokens.access_token };
	const post = async (url: string, data: object) => {
		const response = await request.post(url, { headers, data });
		await expect(response).toBeOK();
		return response.json();
	};
	const put = async (url: string, data: object) => {
		await expect(await request.put(url, { headers, data })).toBeOK();
	};

	const tenant = await post(api + '/tenants', { name: 'Sample practice', slug: 'showcase-' + suffix });
	const root = api + '/tenants/' + tenant.id;
	// Finish the real onboarding flag so the setup modal does not cover the dashboard.
	await expect(await request.post(root + '/complete-onboarding', { headers })).toBeOK();
	const client = await post(root + '/contacts', { name: 'Sample Client Ltd', contact_type: 'CUSTOMER' });
	const matter = await post(root + '/contacts/' + client.id + '/matters', { name: 'Lease negotiation' });
	await put(root + '/matters/' + matter.id + '/metadata', { reference: 'LEASE-001', next_key_date: SAMPLE_DATE, responsible_lawyer_id: null });
	const second = await post(root + '/contacts/' + client.id + '/matters', { name: 'Incorporation' });

	const board = await post(root + '/task-boards', { name: 'Drafting' });
	const col = (name: string, position: number, completed = false) =>
		post(root + '/task-boards/' + board.id + '/columns', { name, position, completed });
	const editing = await col('Drafting', 0);
	const review = await col('Review', 1);
	const done = await col('Approved', 2, true);
	const task = await post(root + '/matters/' + matter.id + '/tasks', {
		board_id: board.id, column_id: editing.id, title: 'Review lease rider'
	});
	await post(root + '/tasks/' + task.id + '/drafts', {
		expected_version: 0, body: 'Sample draft text for lease rider', source_refs: ['Sample client instructions'],
		review_column_id: review.id, approved_column_id: done.id, changes_column_id: editing.id
	});
	await post(root + '/matters/' + second.id + '/tasks', { board_id: board.id, column_id: editing.id, title: 'Draft articles' });

	const rider = Buffer.from('Sample lease rider, synthetic.\n');
	const upload = await request.post(root + '/files', {
		headers,
		multipart: {
			scope: 'matter', scope_id: matter.id,
			file: { name: 'sample-lease-rider.txt', mimeType: 'text/plain', buffer: rider }
		}
	});
	await expect(upload).toBeOK();

	await page.addInitScript(({ access_token, refresh_token }) => {
		sessionStorage.setItem('access_token', access_token);
		sessionStorage.setItem('refresh_token', refresh_token);
	}, tokens);

	mkdirSync(OUT_DIR, { recursive: true });
	const q = '?tenant=' + tenant.id;
	const captured: Record<string, string> = {};
	const published: Record<string, { file: string; sha256: string; width: number; height: number }> = {};
	const shot = async (p: Page, name: string, route: string, ready: Locator | Locator[], reveal = false) => {
		const readyList = Array.isArray(ready) ? ready : [ready];
		for (const r of readyList) await settled(r);
		await p.waitForLoadState('networkidle');
		for (const r of readyList) await settled(r);
		if (reveal) for (const r of readyList) await revealInViewport(p, r);
		const file = path.join(OUT_DIR, name + '.png');
		const buf = await p.screenshot({ path: file });
		const vp = p.viewportSize();
		captured[name] = route;
		published[name] = { file: name + '.png', sha256: sha256(buf), width: vp?.width ?? 0, height: vp?.height ?? 0 };
	};

	// Desktop 1440x900 pass: the default context viewport.
	await runDesktop(page, { matter, board, task, q, shot });

	// Phone 390x844 pass: same seeded fixture, real responsive shell (bottom nav, list board).
	const phone = await page.context().browser()!.newContext({
		baseURL,
		viewport: { width: 390, height: 844 },
		deviceScaleFactor: 1,
		isMobile: true,
		hasTouch: true
	});
	await phone.addInitScript(({ access_token, refresh_token }) => {
		sessionStorage.setItem('access_token', access_token);
		sessionStorage.setItem('refresh_token', refresh_token);
	}, tokens);
	const mobilePage = await phone.newPage();
	await runMobile(mobilePage, { matter, board, task, q, shot });
	await phone.close();

	// Written last, so a partial run never leaves metadata that the publish step could accept.
	writeFileSync(
		path.join(OUT_DIR, 'capture-run.json'),
		JSON.stringify(
			{
				status: 'complete',
				sampleDate: SAMPLE_DATE,
				capturedAt: new Date().toISOString(),
				git: gitState(),
				viewports: { desktop: { width: 1440, height: 900 }, mobile: { width: 390, height: 844 } },
				routes: captured,
				omitted: [
					{ name: 'workflow-board-mobile', reason: 'Phone list board not accepted for this set; not recaptured. Product UI unchanged.' },
					{ name: 'document-review-mobile', reason: 'Phone document review not accepted for this set; not recaptured. Product UI unchanged.' },
					{ name: 'workspace-search-mobile', reason: 'Phone search dialog renders clipped on the left and below the 390x844 viewport in current product UI; withheld, not fixed here.' }
				],
				screenshots: published
			},
			null,
			2
		)
	);
});
