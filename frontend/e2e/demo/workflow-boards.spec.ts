import { expect, test, type Page, type TestInfo } from '@playwright/test';
import type { TaskColumn } from '../../src/lib/api';
import { DEMO_URL, getDemoCredentials } from './utils';

const TENANT_ID = 'b0000000-0000-0000-0001-000000000001';
const USER_ID = '10000000-0000-0000-0000-000000000001';
const MATTER_OBCA = '20000000-0000-0000-0000-000000000001';
const MATTER_CBCA = '20000000-0000-0000-0000-000000000002';

interface MockState {
	role: 'owner' | 'admin' | 'accountant' | 'viewer';
	matterLabel?: string;
	rejectNextMove: boolean;
	revokedMatters: Set<string>;
	boards: Array<{ id: string; tenant_id: string; name: string }>;
	columns: TaskColumn[];
	templates: Array<{ id: string; tenant_id: string; board_id: string; name: string; items: Array<{ column_id: string; title: string; description: string }> }>;
	tasks: Array<{
		assignee_name?: string;
		run_status?: string;
		run_progress?: string;
		pinned?: boolean;
		high_priority?: boolean;
		id: string;
		tenant_id: string;
		contact_id: string;
		matter_id: string;
		board_id: string;
		column_id: string;
		title: string;
		description: string;
		assignee_user_id: string | null;
		due_date: string | null;
		created_by: string;
		created_at: string;
		updated_at: string;
	}>;
	events: Record<string, Array<{ id: number; field: string; actor_user_id: string; occurred_at: string; old_value: unknown; new_value: unknown }>>;
	seq: number;
}

function createMockState(options?: { role?: MockState['role']; matterLabel?: string }): MockState {
	const tasks: MockState['tasks'] = [
		{
			id: 'task-obca-1',
			tenant_id: TENANT_ID,
			contact_id: 'contact-1',
			matter_id: MATTER_OBCA,
			board_id: 'board-inc',
			column_id: 'col-intake',
			title: 'Clear corporate name NUANS search',
			description: 'Confirm name availability before filing Articles.',
			assignee_user_id: USER_ID,
			due_date: '2026-06-10',
			created_by: USER_ID,
			created_at: '2026-06-01T10:00:00Z',
			updated_at: '2026-06-01T10:00:00Z'
		},
		{
			id: 'task-obca-2',
			tenant_id: TENANT_ID,
			contact_id: 'contact-1',
			matter_id: MATTER_OBCA,
			board_id: 'board-inc',
			column_id: 'col-articles',
			title: 'File Ontario Articles of Incorporation',
			description: 'Submit OBCA Form 1.',
			assignee_user_id: USER_ID,
			due_date: '2026-06-20',
			created_by: USER_ID,
			created_at: '2026-06-02T10:00:00Z',
			updated_at: '2026-06-02T10:00:00Z'
		},
		{
			id: 'task-cbca-1',
			tenant_id: TENANT_ID,
			contact_id: 'contact-1',
			matter_id: MATTER_CBCA,
			board_id: 'board-inc',
			column_id: 'col-articles',
			title: 'Draft Federal subsidiary resolutions',
			description: 'Prepare parent-subsidiary share subscription.',
			assignee_user_id: USER_ID,
			due_date: '2026-06-25',
			created_by: USER_ID,
			created_at: '2026-06-03T10:00:00Z',
			updated_at: '2026-06-03T10:00:00Z'
		},
		{
			id: 'task-obca-done',
			tenant_id: TENANT_ID,
			contact_id: 'contact-1',
			matter_id: MATTER_OBCA,
			board_id: 'board-inc',
			column_id: 'col-complete',
			title: 'Collect initial retainer and ID check',
			description: 'Client KYC verified.',
			assignee_user_id: USER_ID,
			due_date: '2026-06-05',
			created_by: USER_ID,
			created_at: '2026-06-01T08:00:00Z',
			updated_at: '2026-06-04T15:00:00Z'
		}
	];

	const columns = [
		{ id: 'col-intake', tenant_id: TENANT_ID, board_id: 'board-inc', name: 'Intake & Conflicts', position: 0, completed: false },
		{ id: 'col-articles', tenant_id: TENANT_ID, board_id: 'board-inc', name: 'Articles & Filings', position: 1, completed: false },
		{ id: 'col-minutebook', tenant_id: TENANT_ID, board_id: 'board-inc', name: 'Minute Book', position: 2, completed: false },
		{ id: 'col-billing', tenant_id: TENANT_ID, board_id: 'board-inc', name: 'Closing & Billing', position: 3, completed: false },
		{ id: 'col-complete', tenant_id: TENANT_ID, board_id: 'board-inc', name: 'Complete', position: 4, completed: true }
	];

	const events: MockState['events'] = {};
	let seq = 1;
	for (const task of tasks) {
		const col = columns.find((c) => c.id === task.column_id)!;
		events[task.id] = [
			{
				id: seq++,
				field: 'creation',
				actor_user_id: USER_ID,
				occurred_at: task.created_at,
				old_value: null,
				new_value: { column: col, assignee_user_id: task.assignee_user_id, due_date: task.due_date }
			}
		];
	}

	return {
		role: options?.role ?? 'owner',
		matterLabel: options?.matterLabel,
		rejectNextMove: false,
		revokedMatters: new Set<string>(),
		boards: [{ id: 'board-inc', tenant_id: TENANT_ID, name: 'Incorporation' }],
		columns,
		templates: [
			{
				id: 'tpl-obca',
				tenant_id: TENANT_ID,
				board_id: 'board-inc',
				name: 'Standard OBCA Package',
				items: [
					{ column_id: 'col-intake', title: 'Initial conflict check', description: 'Run conflict search.' }
				]
			}
		],
		tasks,
		events,
		seq
	};
}

async function seedAuth(page: Page, testInfo: TestInfo) {
	await page.addInitScript(
		({ access, refresh }) => {
			localStorage.setItem('remember_me', 'true');
			localStorage.setItem('access_token', access);
			localStorage.setItem('refresh_token', refresh);
		},
		{ access: `mock-access-${getDemoCredentials(testInfo).tenantId}`, refresh: 'mock-refresh' }
	);
}

async function installWorkflowMock(page: Page, state: MockState) {
	const tenant = {
		id: TENANT_ID,
		name: 'Alder Legal LLP',
		slug: 'alder-legal',
		schema_name: 'tenant_alder',
		is_active: true,
		onboarding_completed: true,
		settings: {
			country_code: 'CA',
			timezone: 'America/Toronto',
			date_format: 'YYYY-MM-DD',
			...(state.matterLabel ? { matter_label: state.matterLabel } : {})
		},
		created_at: '2026-01-01T00:00:00Z',
		updated_at: '2026-01-01T00:00:00Z'
	};

	const matters = [
		{ id: MATTER_OBCA, tenant_id: TENANT_ID, contact_id: 'contact-1', name: 'Ontario OBCA Incorporation', reference: '2026-0142' },
		{ id: MATTER_CBCA, tenant_id: TENANT_ID, contact_id: 'contact-1', name: 'Federal Subsidiary Incorporation' }
	];

	await page.route('**/api/**', async (route) => {
		const req = route.request();
		const url = new URL(req.url());
		const path = url.pathname;
		const method = req.method();
		const json = (status: number, body: unknown) =>
			route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });

		if (path.endsWith('/api/v1/me')) {
			return json(200, { id: USER_ID, email: 'alex.rivera@example.com', name: 'Alex Rivera', is_instance_operator: true, created_at: '2026-01-01T00:00:00Z' });
		}
		if (path.endsWith('/api/v1/me/tenants')) {
			return json(200, [{ tenant, role: state.role, is_default: true }]);
		}
		if (path === `/api/v1/tenants/${TENANT_ID}/users`) {
			if (state.role !== 'owner' && state.role !== 'admin') return json(403, { error: 'Permission denied' });
			return json(200, [
				{ tenant_id: TENANT_ID, user_id: USER_ID, role: state.role, is_default: true, is_active: true },
				{ tenant_id: TENANT_ID, user_id: 'agent', role: 'agent', name: 'Drafting assistant', is_active: true }
			]);
		}
		if (path === `/api/v1/tenants/${TENANT_ID}/matters`) {
			return json(200, matters.filter((m) => !state.revokedMatters.has(m.id)).map((m) => ({ ...m, client_name: 'Harbourview Ventures Inc.' })));
		}
		if (path === `/api/v1/tenants/${TENANT_ID}/contacts`) {
			return json(200, [
				{ id: 'contact-1', tenant_id: TENANT_ID, name: 'Harbourview Ventures Inc.', contact_type: 'CUSTOMER', country_code: 'CA', is_active: true, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' }
			]);
		}
		if (path === `/api/v1/tenants/${TENANT_ID}/contacts/contact-1/matters`) {
			return json(200, matters.filter((m) => !state.revokedMatters.has(m.id)));
		}
		if (path.startsWith(`/api/v1/tenants/${TENANT_ID}/matters/`) && !path.includes('/tasks') && !path.includes('/task-templates')) {
			const id = path.split('/').pop()!;
			const m = matters.find((item) => item.id === id && !state.revokedMatters.has(item.id));
			return m ? json(200, m) : json(404, { error: 'Record not found' });
		}
		if (path === `/api/v1/tenants/${TENANT_ID}/task-boards` && method === 'GET') {
			return json(200, state.boards);
		}
		if (path === `/api/v1/tenants/${TENANT_ID}/task-boards/board-inc/columns` && method === 'GET') {
			return json(200, state.columns);
		}
		const colMatch = path.match(/\/task-boards\/board-inc\/columns\/([^/]+)$/);
		if (colMatch && method === 'PUT') {
			const payload = JSON.parse(req.postData() || '{}') as TaskColumn;
			const col = state.columns.find((c) => c.id === colMatch[1]);
			if (!col) return json(404, { error: 'Record not found' });
			col.name = payload.name;
			col.position = payload.position;
			col.completed = payload.completed;
			if (payload.handoff) col.handoff = payload.handoff.handler_id ? { ...payload.handoff, handler_role: 'agent', handler_name: 'Drafting assistant' } : undefined;
			return json(200, col);
		}
		if (path === `/api/v1/tenants/${TENANT_ID}/task-boards/board-inc/templates` && method === 'GET') {
			return json(200, state.templates);
		}
		const tplMatch = path.match(/\/task-boards\/board-inc\/templates\/([^/]+)$/);
		if (tplMatch && method === 'PUT') {
			const payload = JSON.parse(req.postData() || '{}') as { name: string; items: Array<{ column_id: string; title: string; description: string }> };
			const tpl = state.templates.find((t) => t.id === tplMatch[1]);
			if (!tpl) return json(404, { error: 'Record not found' });
			tpl.name = payload.name;
			tpl.items = payload.items;
			return json(200, tpl);
		}
		const applyMatch = path.match(/\/matters\/([^/]+)\/task-templates\/([^/]+)\/apply$/);
		if (applyMatch && method === 'POST') {
			const tpl = state.templates.find((t) => t.id === applyMatch[2]);
			if (!tpl) return json(404, { error: 'Record not found' });
			const created = tpl.items.map((item) => {
				const t = {
					id: `task-tpl-${state.seq++}`,
					tenant_id: TENANT_ID,
					contact_id: 'contact-1',
					matter_id: applyMatch[1],
					board_id: tpl.board_id,
					column_id: item.column_id,
					title: item.title,
					description: item.description,
					assignee_user_id: null,
					due_date: null,
					created_by: USER_ID,
					created_at: '2026-06-15T12:00:00Z',
					updated_at: '2026-06-15T12:00:00Z'
				};
				state.tasks.push(t);
				state.events[t.id] = [];
				return t;
			});
			return json(201, created);
		}
		const scopedTasks = path.match(/\/matters\/([^/]+)\/tasks$/);
		if ((path === `/api/v1/tenants/${TENANT_ID}/tasks` || scopedTasks) && method === 'GET') {
			let items = state.tasks.filter((t) => !state.revokedMatters.has(t.matter_id) && (!scopedTasks || scopedTasks[1] === t.matter_id));
			// No seeded task has a draft, so none is pending review.
			if (url.searchParams.get('pending_review') === 'true' || url.searchParams.get('needs_my_review') === 'true') items = [];
			const boardId = url.searchParams.get('board_id');
			if (boardId) items = items.filter((t) => t.board_id === boardId);
			const colId = url.searchParams.get('column_id');
			if (colId) items = items.filter((t) => t.column_id === colId);
			const assignee = url.searchParams.get('assignee');
			if (assignee) items = items.filter((t) => t.assignee_user_id === assignee);
			return json(200, { items, total: items.length, limit: 200, offset: 0 });
		}
		if (path === `/api/v1/tenants/${TENANT_ID}/deadlines` && method === 'GET') {
			const period = url.searchParams.get('period') || 'upcoming';
			const incompleteIds = new Set(state.columns.filter((c) => !c.completed).map((c) => c.id));
			const items = state.tasks.filter((t) => {
				if (state.revokedMatters.has(t.matter_id) || t.assignee_user_id !== USER_ID || !incompleteIds.has(t.column_id) || !t.due_date) {
					return false;
				}
				return period === 'overdue' ? t.due_date < '2026-06-15' : t.due_date >= '2026-06-15';
			});
			return json(200, { items, total: items.length, limit: 50, offset: 0 });
		}
		if (path.endsWith('/review') && method === 'GET') {
			return json(200, { drafts: [], decisions: [], can_review: state.role === 'admin' || state.role === 'owner' });
		}
		const pinMatch = path.match(/\/tasks\/([^/]+)\/pin$/);
		if (pinMatch && (method === 'PUT' || method === 'DELETE')) {
			const task = state.tasks.find((t) => t.id === pinMatch[1] && !state.revokedMatters.has(t.matter_id));
			if (!task) return json(404, { error: 'Record not found' });
			task.pinned = method === 'PUT';
			return json(200, { pinned: task.pinned });
		}
		const histMatch = path.match(/\/tasks\/([^/]+)\/history$/);
		if (histMatch && method === 'GET') {
			const task = state.tasks.find((t) => t.id === histMatch[1] && !state.revokedMatters.has(t.matter_id));
			if (!task) return json(404, { error: 'Record not found' });
			return json(200, state.events[task.id] || []);
		}
		const taskMatch = path.match(/\/tasks\/([^/]+)$/);
		if (taskMatch && method === 'GET') {
			const task = state.tasks.find((t) => t.id === taskMatch[1] && !state.revokedMatters.has(t.matter_id));
			return task ? json(200, task) : json(404, { error: 'Record not found' });
		}
		if (taskMatch && method === 'PATCH') {
			if (state.role === 'viewer') return json(403, { error: 'Insufficient permissions' });
			if (state.rejectNextMove) {
				state.rejectNextMove = false;
				return json(409, { error: 'Transition rejected by server' });
			}
			const task = state.tasks.find((t) => t.id === taskMatch[1] && !state.revokedMatters.has(t.matter_id));
			if (!task) return json(404, { error: 'Record not found' });
			const patch = JSON.parse(req.postData() || '{}') as { column_id?: string; high_priority?: boolean };
			if (patch.high_priority !== undefined) task.high_priority = patch.high_priority;
			if (patch.column_id && patch.column_id !== task.column_id) {
				const prevCol = state.columns.find((c) => c.id === task.column_id);
				const nextCol = state.columns.find((c) => c.id === patch.column_id);
				if (!nextCol) return json(404, { error: 'Record not found' });
				state.events[task.id].push({
					id: state.seq++,
					field: 'column',
					actor_user_id: USER_ID,
					occurred_at: '2026-06-15T12:05:00Z',
					old_value: prevCol,
					new_value: nextCol
				});
				task.column_id = patch.column_id;
			}
			return json(200, task);
		}
		if (path.endsWith('/plugins') || path.endsWith('/plugins/permissions')) {
			return json(200, path.endsWith('/permissions') ? {} : []);
		}
		return json(200, []);
	});
}

test.describe('Cross-matter workflow board and personal deadlines (#129)', () => {
	test('edits a column handoff by keyboard and opens its run error in the phone list', async ({ page }, testInfo) => {
		const state = createMockState({ role: 'admin' });
		Object.assign(state.tasks[1], { assignee_user_id: 'agent', assignee_name: 'Drafting assistant', run_status: 'failed', run_progress: 'Provider unavailable' });
		await seedAuth(page, testInfo);
		await installWorkflowMock(page, state);
		await page.setViewportSize({ width: 320, height: 760 });
		await page.goto(`${DEMO_URL}/boards?tenant=${TENANT_ID}`);
		await expect(page.getByLabel('Workflow board')).toHaveValue('board-inc');
		await page.getByTestId('more-actions-btn').press('Enter');
		await page.getByTestId('manage-columns-btn').press('Enter');
		const row = page.getByTestId('column-editor-col-articles');
		await row.getByLabel('Handler').focus();
		await page.keyboard.press('End');
		await page.keyboard.press('Tab');
		await expect(row.getByLabel('Instructions')).toBeFocused();
		await page.keyboard.type('Draft incorporation papers');
		for (const [label, id] of [['During review', 'col-minutebook'], ['After approval', 'col-complete'], ['After changes requested', 'col-articles']]) {
			await row.getByLabel(label).selectOption(id);
		}
		const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && r.url().endsWith('/columns/col-articles'));
		await row.getByRole('button', { name: 'Save column' }).press('Enter');
		const response = await saved;
		expect(response.status()).toBe(200);
		expect(response.request().postDataJSON().handoff).toEqual({
			handler_id: 'agent', instructions: 'Draft incorporation papers', review_column_id: 'col-minutebook',
			next_column_id: 'col-complete', back_column_id: 'col-articles'
		});
		await page.keyboard.press('Escape');
		await page.getByRole('button', { name: 'List', exact: true }).click();
		await expect(page.getByRole('heading', { name: /Articles & Filings.*Drafting assistant/ })).toBeVisible();
		await page.getByTestId('workflow-list-item-task-obca-2').getByRole('button', { name: /Agent run failed.*View error/ }).press('Enter');
		await expect(page.getByTestId('task-detail-sheet').getByText('Provider unavailable')).toBeVisible();
	});
	test('supports two matters for one client, label config, move rollback, column rename, template update, and refresh after access removal', async ({ page }, testInfo) => {
		const state = createMockState({ role: 'owner', matterLabel: 'Engagement' });
		await page.clock.install({ time: new Date('2026-06-15T12:00:00Z') });
		await seedAuth(page, testInfo);
		await installWorkflowMock(page, state);

		await page.goto(`${DEMO_URL}/boards?tenant=${TENANT_ID}`);
		await expect(page.getByLabel('Workflow board')).toHaveValue('board-inc');
		await expect(page.getByTestId('workflow-total-count')).toHaveText('4 tasks');
		await page.getByRole('button', { name: 'Filters', exact: true }).click();
		await expect(page.getByLabel('Engagement')).toBeVisible();
		await page.locator('#filter-column').selectOption('col-intake');
		await expect(page.getByTestId('workflow-card-task-obca-1')).toBeVisible();
		await expect(page.getByTestId('workflow-card-task-cbca-1')).toHaveCount(0);
		await page.getByRole('button', { name: 'Filters (1)', exact: true }).click();
		await page.getByRole('button', { name: /Remove .* filter/ }).click();
		await expect(page.getByTestId('workflow-card-task-cbca-1')).toBeVisible();

		// Confine horizontal scroll inside the board container without overflowing the page
		const hasPageOverflow = await page.evaluate(
			() => document.documentElement.scrollWidth > window.innerWidth + 1
		);
		expect(hasPageOverflow).toBe(false);

		const boardScroll = page.getByTestId('workflow-board-scroll');
		await expect(boardScroll.getByText('Ontario OBCA Incorporation').first()).toBeVisible();
		await expect(boardScroll.getByText('Federal Subsidiary Incorporation').first()).toBeVisible();

		// Open card, test rejected move rollback, then test successful keyboard move
		await page.getByTestId('workflow-card-task-obca-2').click();
		const sheet = page.getByTestId('task-detail-sheet');
		await expect(sheet).toBeVisible();

		state.rejectNextMove = true;
		const moveSelect = sheet.getByLabel('Move to column');
		await moveSelect.selectOption('col-minutebook');
		await sheet.getByRole('button', { name: 'Move' }).click();
		await expect(sheet.getByText('Transition rejected by server')).toBeVisible();
		await expect(moveSelect).toHaveValue('col-articles');

		// Accepted move
		await moveSelect.selectOption('col-minutebook');
		await sheet.getByRole('button', { name: 'Move' }).click();
		await expect(sheet.getByTestId('task-history-list')).toContainText('Moved from Articles & Filings to Minute Book');
		await page.keyboard.press('Escape');
		await expect(sheet).toBeHidden();

		const keyboardCard = page.locator('.wx-card[data-id=":task-obca-2"]');
		await expect(keyboardCard).toBeFocused();
		const moved = page.waitForResponse((r) => r.url().endsWith('/tasks/task-obca-2') && r.request().method() === 'PATCH');
		await keyboardCard.press('Alt+ArrowLeft');
		expect((await moved).status()).toBe(200);
		expect(state.tasks.find((t) => t.id === 'task-obca-2')?.column_id).toBe('col-articles');
		await expect(keyboardCard).toBeFocused();

		await page.getByTestId('more-actions-btn').click();
		// Rename column preserves existing tasks
		await page.getByTestId('manage-columns-btn').click();
		const colDialog = page.getByTestId('manage-columns-dialog');
		const colRow = colDialog.getByTestId('column-editor-col-articles');
		await colRow.getByLabel('Column name').fill('Corporate Filings');
		await colRow.getByRole('button', { name: 'Save column' }).click();
		await page.keyboard.press('Escape');
		await expect(page.locator('.wx-column-header[data-column-id=":col-articles"]')).toContainText('Corporate Filings');
		await expect(page.getByTestId('workflow-card-task-cbca-1')).toBeVisible();

		// Change template leaves existing cards alone and creates updated tasks when applied
		await page.getByTestId('more-actions-btn').click();
		await page.getByTestId('manage-templates-btn').click();
		const tplDialog = page.getByTestId('manage-templates-dialog');
		await tplDialog.getByLabel('Template item title').first().fill('Updated AML & Conflict Check');
		await tplDialog.getByRole('button', { name: 'Save template' }).click();
		await expect(page.getByText('Clear corporate name NUANS search')).toBeVisible();
		await expect(page.getByText('Updated AML & Conflict Check')).toHaveCount(0);
		await page.getByTestId('more-actions-btn').click();
		await page.getByTestId('apply-template-btn').click();
		const applyDialog = page.getByTestId('apply-template-dialog');
		await applyDialog.locator('#apply-template-matter').selectOption(MATTER_OBCA);
		await applyDialog.getByRole('button', { name: 'Create tasks from template' }).click();
		await expect(page.getByText('Updated AML & Conflict Check')).toBeVisible();

		// Access removal clears the open detail panel, card, and count on reload.
		// The sheet is modal, so with it open the user refreshes by reloading; the open task is kept in the URL.
		await page.getByTestId('workflow-card-task-cbca-1').click();
		await expect(sheet).toBeVisible();
		await expect(page).toHaveURL(/[?&]task=task-cbca-1/);
		state.revokedMatters.add(MATTER_CBCA);
		await page.reload();
		await expect(page.getByLabel('Workflow board')).toHaveValue('board-inc');
		await expect(sheet).toBeHidden();
		await expect(page.getByTestId('workflow-card-task-cbca-1')).toHaveCount(0);
		// 4 seeded + 1 template task on the OBCA matter, minus the revoked Federal task
		await expect(page.getByTestId('workflow-total-count')).toHaveText('4 tasks');

		// Personal deadlines page clears removed-access deadline on refresh too
		state.revokedMatters.delete(MATTER_CBCA);
		await page.goto(`${DEMO_URL}/boards/deadlines?tenant=${TENANT_ID}`);
		await expect(page.getByTestId('deadlines-tab-overdue')).toHaveText('Overdue (1)');
		await expect(page.getByTestId('deadlines-tab-upcoming')).toHaveText('Upcoming (2)');
		await expect(page.getByTestId('deadlines-tab-complete')).toHaveText('Complete (1)');

		await page.getByTestId('deadlines-tab-upcoming').click();
		await page.getByTestId('deadline-item-task-cbca-1').locator('button').click();
		await expect(sheet).toBeVisible();

		state.revokedMatters.add(MATTER_CBCA);
		await page.reload();
		await expect(sheet).toBeHidden();
		await expect(page.getByTestId('deadline-item-task-cbca-1')).toHaveCount(0);
		await expect(page.getByTestId('deadlines-tab-upcoming')).toHaveText('Upcoming (1)');
	});

	test('identifies same-titled tasks from card to sheet at 320px', async ({ page }, testInfo) => {
		const state = createMockState({ role: 'owner' });
		const title = 'Review the revised engagement letter and confirm the scope of representation';
		const first = state.tasks[0];
		const second = state.tasks[2];
		Object.assign(first, { title, due_date: '2026-06-13', high_priority: true, assignee_name: 'Alexandra Chen-Williams' });
		Object.assign(second, { title, due_date: null, assignee_user_id: null });
		await page.setViewportSize({ width: 320, height: 800 });
		await page.clock.install({ time: new Date('2026-06-15T12:00:00Z') });
		await seedAuth(page, testInfo);
		await installWorkflowMock(page, state);
		await page.goto(`${DEMO_URL}/boards?tenant=${TENANT_ID}`);

		const sheet = page.getByTestId('task-detail-sheet');
		for (const [task, matter] of [[first, 'Ontario OBCA Incorporation'], [second, 'Federal Subsidiary Incorporation']] as const) {
			const card = page.getByTestId('workflow-card-' + task.id);
			await expect(card).toContainText(matter);
			await card.click();
			await expect(sheet.getByRole('heading', { name: title })).toBeVisible();
			await expect(sheet.getByText(matter, { exact: true })).toBeVisible();
			await expect(sheet.getByText('Normal priority', { exact: true })).toHaveCount(0);
			if (task.due_date) {
				const due = sheet.locator('time[datetime="2026-06-13"]');
				await expect(due).toContainText('2 days overdue');
				await expect(due).toContainText(new Date('2026-06-13').toLocaleDateString('en-CA', { timeZone: 'UTC' }));
				await expect(sheet.getByText(/Alexandra Chen-Williams/)).toBeVisible();
				await expect(sheet.getByText('High priority', { exact: true })).toBeVisible();
			} else {
				await expect(sheet.getByText('No due date', { exact: true })).toBeVisible();
				await expect(sheet.getByText(/Unassigned/).first()).toBeVisible();
			}
			expect(await sheet.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
			await page.keyboard.press('Escape');
			await expect(sheet).toBeHidden();
		}
	});

	test('returns keyboard focus to the originating Today card', async ({ page }, testInfo) => {
		await seedAuth(page, testInfo);
		await installWorkflowMock(page, createMockState({ role: 'viewer' }));
		await page.goto(`${DEMO_URL}/dashboard?tenant=${TENANT_ID}`);
		const link = page.locator('#today-due-task-obca-1');
		await expect(link).toContainText('2026-0142');
		await link.press('Enter');
		await expect(page.getByTestId('task-detail-sheet')).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(link).toBeFocused();
	});

	test('viewer reads permitted cards with zero edit controls', async ({ page }, testInfo) => {
		const state = createMockState({ role: 'viewer' });
		await page.clock.install({ time: new Date('2026-06-15T12:00:00Z') });
		await seedAuth(page, testInfo);
		await installWorkflowMock(page, state);

		await page.goto(`${DEMO_URL}/boards?tenant=${TENANT_ID}`);
		await expect(page.getByTestId('viewer-readonly-banner')).toBeVisible();
		const pin = page.getByRole('button', { name: 'Pin Clear corporate name NUANS search', exact: true });
		await pin.press('Space');
		await expect(pin).toHaveAttribute('aria-pressed', 'true');
		await expect(pin).toBeFocused();
		await expect(page.getByRole('button', { name: 'High priority for Clear corporate name NUANS search' })).toBeDisabled();
		await expect(page.getByTestId('task-detail-sheet')).toBeHidden();
		await expect(page.getByRole('button', { name: /^Add card to / })).toHaveCount(0);
		await page.getByTestId('more-actions-btn').click();
		await expect(page.getByRole('menuitem', { name: 'Review queue' })).toBeVisible();
		await expect(page.getByTestId('manage-columns-btn')).toHaveCount(0);
		await page.keyboard.press('Escape');

		await page.getByTestId('workflow-card-task-obca-2').click();
		const sheet = page.getByTestId('task-detail-sheet');
		await expect(sheet.getByTestId('task-detail-readonly')).toBeVisible();
		await expect(sheet.getByTestId('task-detail-move')).toHaveCount(0);
		await expect(sheet.getByTestId('task-detail-form')).toHaveCount(0);
	});

	test('works cleanly at 320px mobile width and 200% zoom without page horizontal overflow', async ({ page }, testInfo) => {
		const state = createMockState({ role: 'owner' });
		await page.clock.install({ time: new Date('2026-06-15T12:00:00Z') });
		await seedAuth(page, testInfo);
		await installWorkflowMock(page, state);

		await page.setViewportSize({ width: 320, height: 568 });
		await page.goto(`${DEMO_URL}/boards?tenant=${TENANT_ID}`);
		const board = page.getByTestId('workflow-board-scroll');
		await expect(board).toBeVisible();
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
		await page.setViewportSize({ width: 390, height: 800 });
		const card = page.getByTestId('workflow-card-task-obca-1');
		await expect(card).toBeInViewport({ ratio: 1 });
		const flag = page.getByRole('button', { name: 'High priority for Clear corporate name NUANS search' });
		await flag.click();
		await expect(flag).toHaveAttribute('aria-pressed', 'true');
		await expect(page.getByTestId('task-detail-sheet')).toBeHidden();
		const bounds = await card.boundingBox();
		if (!bounds) throw new Error('First task has no bounds');
		const session = await page.context().newCDPSession(page);
		const x = bounds.x + bounds.width * 0.8;
		const y = bounds.y + bounds.height / 2;
		await session.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] });
		for (let step = 1; step <= 5; step++) {
			await session.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: x - step * 20, y }] });
		}
		await session.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
		await expect.poll(() => board.locator('.wx-scroll').evaluate((el) => el.scrollLeft)).toBeGreaterThan(0);
		await session.detach();
		await board.focus();
		const lanes = board.locator('.wx-scroll');
		await board.press('ArrowRight');
		await expect.poll(() => lanes.evaluate((el) => el.scrollLeft)).toBeGreaterThan(0);
		for (let i = 0; i < state.columns.length; i++) await board.press('ArrowRight');
		await expect(board.locator('.wx-column-header').last()).toBeInViewport();
		await page.setViewportSize({ width: 320, height: 568 });
		await page.getByRole('button', { name: 'List', exact: true }).click();
		await expect(page.locator('[data-testid^="workflow-list-item-"]')).toHaveCount(4);
		await page.getByTestId('more-actions-btn').click();
		await page.getByRole('menuitem', { name: 'Review queue' }).click();
		await expect(page.getByTestId('queue-heading')).toHaveText(/Review queue · Across boards/);
		await page.getByRole('button', { name: 'Back to Incorporation' }).click();
		await expect(page.locator('[data-testid^="workflow-list-item-"]')).toHaveCount(4);
		const mobileOverflow = await page.evaluate(
			() => document.documentElement.scrollWidth <= 321
		);
		expect(mobileOverflow).toBe(true);

		// 200% zoom equivalent (640x400 CSS viewport)
		await page.setViewportSize({ width: 640, height: 400 });
		await expect(page.getByTestId('workflow-mobile-list')).toBeVisible();
		const zoomOverflow = await page.evaluate(
			() => document.documentElement.scrollWidth <= 641
		);
		expect(zoomOverflow).toBe(true);
	});
});
