import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import { tenantRole } from '#lib/stores/role.ts';
import { api, type TaskEvent } from '#lib/api.ts';
import { tick } from 'svelte';
import { createApiWorkflowGateway } from '#lib/workflows/gateway.ts';
import { createFixtureWorkflowGateway } from '#lib/workflows/fixtures.ts';
import PersonalDeadlines from '#lib/workflows/PersonalDeadlines.svelte';

const TENANT_ID = '00000000-0000-0000-0000-000000000101';

describe('PersonalDeadlines', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		tenantRole.set(null);
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it('renders overdue, upcoming, and complete counts and clears removed-access deadline + open panel on refresh', async () => {
		const gateway = createFixtureWorkflowGateway({
			tenantId: TENANT_ID,
			referenceDate: '2026-12-02'
		});

		render(PersonalDeadlines, { props: { tenantId: TENANT_ID, gateway } });

		await screen.findByTestId('deadlines-tab-overdue');
		expect(screen.getByTestId('deadlines-tab-overdue')).toHaveTextContent('Overdue (1)');
		expect(screen.getByTestId('deadlines-tab-upcoming')).toHaveTextContent('Upcoming (3)');
		expect(screen.getByTestId('deadlines-tab-complete')).toHaveTextContent('Complete (1)');

		// Switch to Upcoming tab and open Federal Subsidiary task
		await fireEvent.click(screen.getByTestId('deadlines-tab-upcoming'));
		const federalItem = await screen.findByTestId('deadline-item-task-cbca-1');
		await fireEvent.click(federalItem.querySelector('button')!);
		await screen.findByTestId('task-detail-sheet');

		// Revoke access and refresh -> deadline row disappears, detail sheet closes, upcoming count drops
		gateway.revokeMatterAccess('20000000-0000-0000-0000-000000000002');
		await fireEvent.click(screen.getByTestId('deadlines-refresh'));

		await waitFor(() => {
			expect(screen.queryByTestId('deadline-item-task-cbca-1')).not.toBeInTheDocument();
		});
		expect(screen.queryByTestId('task-detail-sheet')).not.toBeInTheDocument();
		expect(screen.getByTestId('deadlines-tab-upcoming')).toHaveTextContent('Upcoming (2)');

		// Switch to Complete tab
		await fireEvent.click(screen.getByTestId('deadlines-tab-complete'));
		expect(await screen.findByTestId('deadline-item-task-obca-done')).toBeInTheDocument();
	});

	it('renders deadline rows beyond the first API page in both date groups', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID });
		const sample = await gateway.getTask(TENANT_ID, 'task-obca-1');
		const list = vi
			.spyOn(gateway, 'listDeadlines')
			.mockImplementation(async (_tenant, period, filter = {}) => {
				const total = 3;
				const limit = Math.min(filter.limit ?? 50, 2);
				const offset = filter.offset ?? 0;
				const items = Array.from({ length: Math.min(limit, total - offset) }, (_, index) => ({
					...sample,
					id: period + '-' + (offset + index)
				}));
				return { items, total, limit, offset };
			});
		render(PersonalDeadlines, { props: { tenantId: TENANT_ID, gateway } });
		expect(await screen.findByTestId('deadline-item-overdue-2')).toBeVisible();
		await fireEvent.click(screen.getByTestId('deadlines-tab-upcoming'));
		expect(await screen.findByTestId('deadline-item-upcoming-2')).toBeVisible();
		for (const period of ['overdue', 'upcoming']) {
			expect(list).toHaveBeenCalledWith(TENANT_ID, period, expect.objectContaining({ offset: 2 }));
		}
	});

	it('keeps a delayed history response from replacing the newly opened task history', async () => {
		const gateway = createFixtureWorkflowGateway({
			tenantId: TENANT_ID,
			referenceDate: '2026-12-02'
		});
		const delayed = Promise.withResolvers<TaskEvent[]>();
		const history = vi.spyOn(gateway, 'getTaskHistory').mockReturnValueOnce(delayed.promise);
		render(PersonalDeadlines, { props: { tenantId: TENANT_ID, gateway } });
		await fireEvent.click(await screen.findByTestId('deadlines-tab-upcoming'));
		const rows = await screen.findAllByTestId(/^deadline-item-/);
		await fireEvent.click(rows[0].querySelector('button')!);
		await screen.findByTestId('task-detail-sheet');
		await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
		await fireEvent.click(rows[1].querySelector('button')!);
		const list = await screen.findByTestId('task-history-list');
		expect(history).toHaveBeenCalledTimes(2);
		const current = list.textContent;
		delayed.resolve([]);
		await delayed.promise;
		await tick();
		expect(screen.getByTestId('task-history-list').textContent).toEqual(current);
	});

	it('queries Stage 2 /deadlines (overdue, upcoming) and completed-column tasks via createApiWorkflowGateway', async () => {
		const listDeadlinesSpy = vi
			.spyOn(api, 'listDeadlines')
			.mockImplementation(async (_tenantId, period) => ({
				items:
					period === 'overdue'
						? [
								{
									id: 't-over',
									tenant_id: TENANT_ID,
									contact_id: 'c-1',
									matter_id: 'm-1',
									board_id: 'b-1',
									column_id: 'col-open',
									title: 'Overdue Task',
									description: '',
									assignee_user_id: 'u-1',
									due_date: '2026-12-01',
									created_by: 'u-1',
									created_at: '2026-11-30T00:00:00Z',
									updated_at: '2026-11-30T00:00:00Z'
								}
							]
						: [],
				total: period === 'overdue' ? 1 : 0,
				limit: 50,
				offset: 0
			}));
		const listTasksSpy = vi.spyOn(api, 'listTasks').mockResolvedValue({
			items: [
				{
					id: 't-done',
					tenant_id: TENANT_ID,
					contact_id: 'c-1',
					matter_id: 'm-1',
					board_id: 'b-1',
					column_id: 'col-done',
					title: 'Finished Task',
					description: '',
					assignee_user_id: 'u-1',
					due_date: '2026-11-29',
					created_by: 'u-1',
					created_at: '2026-11-28T00:00:00Z',
					updated_at: '2026-11-29T00:00:00Z'
				},
				{
					id: 't-open',
					tenant_id: TENANT_ID,
					contact_id: 'c-1',
					matter_id: 'm-1',
					board_id: 'b-1',
					column_id: 'col-open',
					title: 'Open Task Excluded From Complete',
					description: '',
					assignee_user_id: 'u-1',
					due_date: '2026-12-10',
					created_by: 'u-1',
					created_at: '2026-11-28T00:00:00Z',
					updated_at: '2026-11-29T00:00:00Z'
				}
			],
			total: 2,
			limit: 200,
			offset: 0
		});
		vi.spyOn(api, 'getCurrentUser').mockResolvedValue({
			id: 'u-1',
			email: 'viewer@example.com',
			name: 'Viewer User',
			created_at: '2026-01-01T00:00:00Z'
		});
		vi.spyOn(api, 'getMyTenants').mockResolvedValue([
			{
				tenant: {
					id: TENANT_ID,
					name: 'Firm One',
					slug: 'firm-one',
					schema_name: 'tenant_firm_one',
					settings: {
						country_code: 'CA',
						timezone: 'America/Toronto',
						date_format: 'YYYY-MM-DD'
					},
					is_active: true,
					onboarding_completed: true,
					created_at: '2026-01-01T00:00:00Z',
					updated_at: '2026-01-01T00:00:00Z'
				},
				role: 'viewer',
				is_default: true
			}
		]);
		vi.spyOn(api, 'listWorkspaceMatters').mockResolvedValue([]);
		vi.spyOn(api, 'getMatter').mockResolvedValue({
			id: 'm-1',
			tenant_id: TENANT_ID,
			contact_id: 'c-1',
			name: 'Matter Alpha', reference: 'MAT-00101', stage: null, next_key_date: null,
			responsible_lawyer_id: null, practice_area: null, responsible_lawyer_name: null, client_name: 'Client Alpha', outstanding_reviews: 0
		});
		vi.spyOn(api, 'listTaskBoards').mockResolvedValue([
			{ id: 'b-1', tenant_id: TENANT_ID, name: 'Incorporation' }
		]);
		vi.spyOn(api, 'listTaskColumns').mockResolvedValue([
			{ id: 'col-open', tenant_id: TENANT_ID, board_id: 'b-1', name: 'Open', position: 0, completed: false },
			{ id: 'col-done', tenant_id: TENANT_ID, board_id: 'b-1', name: 'Done', position: 1, completed: true }
		]);

		render(PersonalDeadlines, {
			props: { tenantId: TENANT_ID, gateway: createApiWorkflowGateway(api) }
		});

		await screen.findByText('Overdue Task');
		expect(screen.getByTestId('deadlines-viewer-readonly')).toBeInTheDocument();
		expect(screen.getByTestId('deadlines-tab-overdue')).toHaveTextContent('Overdue (1)');
		expect(screen.getByTestId('deadlines-tab-upcoming')).toHaveTextContent('Upcoming (0)');
		expect(screen.getByTestId('deadlines-tab-complete')).toHaveTextContent('Complete (1)');

		expect(listDeadlinesSpy).toHaveBeenCalledWith(TENANT_ID, 'overdue', expect.any(Object));
		expect(listDeadlinesSpy).toHaveBeenCalledWith(TENANT_ID, 'upcoming', expect.any(Object));
		expect(listTasksSpy).toHaveBeenCalledWith(
			TENANT_ID,
			expect.objectContaining({ assignee: 'u-1', limit: 200 })
		);

		await fireEvent.click(screen.getByTestId('deadlines-tab-complete'));
		expect(await screen.findByText('Finished Task')).toBeInTheDocument();
		expect(screen.queryByText('Open Task Excluded From Complete')).not.toBeInTheDocument();
	});
});
