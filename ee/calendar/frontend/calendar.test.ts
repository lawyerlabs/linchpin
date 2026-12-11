import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import Page from './+page.svelte';
import { readableModules } from '#lib/stores/moduleWrite.ts';
import type { WorkflowGateway } from '#lib/workflows/gateway.ts';
import type { MatterTask, TaskPage } from '#lib/api.ts';

// Reactive tenant: the page reads page.url inside $derived. createSubscriber lets setTenant notify those readers.
const tenantState = vi.hoisted(() => {
	let tenant = 't1';
	const subscribers = new Set<() => void>();
	return {
		get tenant() {
			return tenant;
		},
		setTenant(next: string) {
			tenant = next;
			subscribers.forEach((notify) => notify());
		},
		subscribers
	};
});
vi.mock('$app/state', async () => {
	const { createSubscriber } = await import('svelte/reactivity');
	const subscribe = createSubscriber((update) => {
		tenantState.subscribers.add(update);
		return () => tenantState.subscribers.delete(update);
	});
	return {
		page: {
			get url() {
				subscribe();
				return new URL(tenantState.tenant ? `http://localhost/calendar?tenant=${tenantState.tenant}` : 'http://localhost/calendar');
			}
		}
	};
});

const mockTask = (id: string, title: string, due_date: string): MatterTask => ({
	id,
	title,
	due_date,
	tenant_id: 't1',
	contact_id: 'c1',
	matter_id: 'm1',
	board_id: 'b1',
	column_id: 'col1',
	description: '',
	assignee_user_id: 'u1',
	created_by: 'u1',
	created_at: '2026-12-01T00:00:00Z',
	updated_at: '2026-12-01T00:00:00Z'
});

const pageOf = (items: MatterTask[]): TaskPage => ({ items, total: items.length, limit: 50, offset: 0 });

const gatewayStub = (overrides: Partial<WorkflowGateway> = {}): WorkflowGateway => ({
	loadContext: vi.fn().mockResolvedValue({}),
	listBoards: vi.fn().mockResolvedValue([]),
	listColumns: vi.fn().mockResolvedValue([]),
	listTemplates: vi.fn().mockResolvedValue([]),
	createBoard: vi.fn(),
	updateBoard: vi.fn(),
	createColumn: vi.fn(),
	updateColumn: vi.fn(),
	deleteColumn: vi.fn(),
	createTemplate: vi.fn(),
	updateTemplate: vi.fn(),
	applyTemplate: vi.fn(),
	listTasks: vi.fn().mockResolvedValue(pageOf([])),
	listMatterTasks: vi.fn().mockResolvedValue(pageOf([])),
	listDeadlines: vi.fn().mockResolvedValue(pageOf([])),
	listCompletedTasksForUser: vi.fn().mockResolvedValue(pageOf([])),
	getTask: vi.fn(),
	createTask: vi.fn(),
	patchTask: vi.fn(),
	setTaskPin: vi.fn(),
	getTaskReview: vi.fn(),
	submitTaskDraft: vi.fn(),
	decideTaskReview: vi.fn(),
	getTaskHistory: vi.fn().mockResolvedValue([]),
	resolveMissingMatters: vi.fn().mockResolvedValue([]),
	...overrides
});

describe('Calendar page, timezones and readonly behavior', () => {
	beforeEach(() => {
		tenantState.setTenant('t1');
		readableModules.set(new Set(['calendar']));
	});
	afterEach(() => {
		cleanup();
		readableModules.set(new Set());
	});

	it('renders calendar title, month, week, agenda buttons and deadline list link', async () => {
		const mockGateway: WorkflowGateway = {
			loadContext: vi.fn().mockResolvedValue({}),
			listBoards: vi.fn().mockResolvedValue([]),
			listColumns: vi.fn().mockResolvedValue([]),
			listTemplates: vi.fn().mockResolvedValue([]),
			createBoard: vi.fn(),
			updateBoard: vi.fn(),
			createColumn: vi.fn(),
			updateColumn: vi.fn(),
			deleteColumn: vi.fn(),
			createTemplate: vi.fn(),
			updateTemplate: vi.fn(),
			applyTemplate: vi.fn(),
			listTasks: vi.fn().mockResolvedValue(pageOf([])),
			listMatterTasks: vi.fn().mockResolvedValue(pageOf([])),
			listDeadlines: vi.fn().mockResolvedValue(pageOf([])),
			listCompletedTasksForUser: vi.fn().mockResolvedValue(pageOf([])),
			getTask: vi.fn(),
			createTask: vi.fn(),
			patchTask: vi.fn(),
			setTaskPin: vi.fn(),
			getTaskReview: vi.fn(),
			submitTaskDraft: vi.fn(),
			decideTaskReview: vi.fn(),
			getTaskHistory: vi.fn().mockResolvedValue([]),
			resolveMissingMatters: vi.fn().mockResolvedValue([])
		};

		render(Page, { props: { gateway: mockGateway } });
		expect(screen.getByText('Calendar')).toBeDefined();
		expect(screen.getByRole('button', { name: 'Month' })).toBeDefined();
		expect(screen.getByRole('button', { name: 'Week' })).toBeDefined();
		expect(screen.getByRole('button', { name: 'Agenda' })).toBeDefined();
		const link = screen.getByRole('link', { name: 'Deadlines list' });
		expect(link).toBeDefined();
		expect(link.getAttribute('href')).toContain('/boards/deadlines?tenant=t1');
	});

	it('marks the selected view with aria-pressed and moves it on click', async () => {
		render(Page, { props: { gateway: gatewayStub() } });
		await waitFor(() => {
			expect(screen.getByText('No personal deadlines found.')).toBeDefined();
		});
		const month = screen.getByRole('button', { name: 'Month' });
		const agenda = screen.getByRole('button', { name: 'Agenda' });
		expect(month.getAttribute('aria-pressed')).toBe('true');
		expect(agenda.getAttribute('aria-pressed')).toBe('false');
		await fireEvent.click(agenda);
		expect(agenda.getAttribute('aria-pressed')).toBe('true');
		expect(month.getAttribute('aria-pressed')).toBe('false');
	});

	it('maps date-only deadlines to the same local calendar day in UTC and America/Toronto', async () => {
		const dueTask = mockTask('t2', 'Date Only Task', '2026-12-06');
		const { component } = render(Page, { props: { gateway: gatewayStub({ listDeadlines: vi.fn().mockImplementation((_t, period) => Promise.resolve(period === 'upcoming' ? pageOf([dueTask]) : pageOf([]))) }) } });

		// The Calendar receives parseTaskDate's output as event.start, so the mapper must yield the calendar day.
		const start = component.parseTaskDate('2026-12-06')!;
		expect([start.getFullYear(), start.getMonth(), start.getDate(), start.getHours()]).toEqual([2026, 11, 6, 0]);

		await fireEvent.click(screen.getByRole('button', { name: 'Agenda' }));

		await waitFor(() => {
			const time = screen.getByText('2026-12-06');
			expect(time.getAttribute('datetime')).toBe('2026-12-06');
		});
		expect(screen.getByText('Date Only Task')).toBeDefined();
	});

	it('renders empty state when no deadlines are found', async () => {
		const mockGateway: WorkflowGateway = {
			loadContext: vi.fn().mockResolvedValue({}),
			listBoards: vi.fn().mockResolvedValue([]),
			listColumns: vi.fn().mockResolvedValue([]),
			listTemplates: vi.fn().mockResolvedValue([]),
			createBoard: vi.fn(),
			updateBoard: vi.fn(),
			createColumn: vi.fn(),
			updateColumn: vi.fn(),
			deleteColumn: vi.fn(),
			createTemplate: vi.fn(),
			updateTemplate: vi.fn(),
			applyTemplate: vi.fn(),
			listTasks: vi.fn().mockResolvedValue(pageOf([])),
			listMatterTasks: vi.fn().mockResolvedValue(pageOf([])),
			listDeadlines: vi.fn().mockResolvedValue(pageOf([])),
			listCompletedTasksForUser: vi.fn().mockResolvedValue(pageOf([])),
			getTask: vi.fn(),
			createTask: vi.fn(),
			patchTask: vi.fn(),
			setTaskPin: vi.fn(),
			getTaskReview: vi.fn(),
			submitTaskDraft: vi.fn(),
			decideTaskReview: vi.fn(),
			getTaskHistory: vi.fn().mockResolvedValue([]),
			resolveMissingMatters: vi.fn().mockResolvedValue([])
		};

		render(Page, { props: { gateway: mockGateway } });
		await waitFor(() => {
			expect(screen.getByText('No personal deadlines found.')).toBeDefined();
		});
	});

	it('renders error state when gateway fails', async () => {
		const mockGateway: WorkflowGateway = {
			loadContext: vi.fn().mockResolvedValue({}),
			listBoards: vi.fn().mockResolvedValue([]),
			listColumns: vi.fn().mockResolvedValue([]),
			listTemplates: vi.fn().mockResolvedValue([]),
			createBoard: vi.fn(),
			updateBoard: vi.fn(),
			createColumn: vi.fn(),
			updateColumn: vi.fn(),
			deleteColumn: vi.fn(),
			createTemplate: vi.fn(),
			updateTemplate: vi.fn(),
			applyTemplate: vi.fn(),
			listTasks: vi.fn().mockResolvedValue(pageOf([])),
			listMatterTasks: vi.fn().mockResolvedValue(pageOf([])),
			listDeadlines: vi.fn().mockRejectedValue(new Error('Database error')),
			listCompletedTasksForUser: vi.fn().mockResolvedValue(pageOf([])),
			getTask: vi.fn(),
			createTask: vi.fn(),
			patchTask: vi.fn(),
			setTaskPin: vi.fn(),
			getTaskReview: vi.fn(),
			submitTaskDraft: vi.fn(),
			decideTaskReview: vi.fn(),
			getTaskHistory: vi.fn().mockResolvedValue([]),
			resolveMissingMatters: vi.fn().mockResolvedValue([])
		};

		render(Page, { props: { gateway: mockGateway } });
		await waitFor(() => {
			expect(screen.getByText('Database error')).toBeDefined();
		});
	});

	it('keeps the newest tenant when an older tenant response resolves last', async () => {
		const tenantA: Record<'overdue' | 'upcoming', { resolve: (page: TaskPage) => void }> = {
			overdue: { resolve: () => {} },
			upcoming: { resolve: () => {} }
		};
		const pendingA = (period: 'overdue' | 'upcoming') => new Promise<TaskPage>((resolve) => (tenantA[period].resolve = resolve));
		const listDeadlines = vi.fn().mockImplementation((tenant: string, period: 'overdue' | 'upcoming') =>
			tenant === 't1'
				? pendingA(period)
				: Promise.resolve(pageOf(period === 'upcoming' ? [mockTask('b1', 'Tenant B Task', '2026-12-08')] : []))
		);
		render(Page, { props: { gateway: gatewayStub({ listDeadlines }) } });

		await waitFor(() => expect(listDeadlines).toHaveBeenCalledWith('t1', 'upcoming', expect.anything()));
		tenantState.setTenant('t2');
		await waitFor(() => expect(listDeadlines).toHaveBeenCalledWith('t2', 'upcoming', expect.anything()));
		await fireEvent.click(screen.getByRole('button', { name: 'Agenda' }));
		await waitFor(() => expect(screen.getByText('Tenant B Task')).toBeDefined());

		tenantA.overdue.resolve(pageOf([mockTask('a1', 'Tenant A Task', '2026-12-01')]));
		tenantA.upcoming.resolve(pageOf([mockTask('a2', 'Tenant A Upcoming', '2026-12-02')]));
		await new Promise((r) => setTimeout(r, 0));

		expect(screen.getByText('Tenant B Task')).toBeDefined();
		expect(screen.queryByText('Tenant A Task')).toBeNull();
		expect(screen.queryByText('Tenant A Upcoming')).toBeNull();
	});

	it('shows a select-tenant message when no tenant is in the URL', async () => {
		tenantState.setTenant('');
		render(Page, { props: { gateway: gatewayStub() } });
		await waitFor(() => {
			expect(screen.getByText('Select a tenant to view personal deadlines.')).toBeDefined();
		});
		tenantState.setTenant('t1');
	});

	it('drops a pending deadline response once entitlement is revoked', async () => {
		let resolveDeadlines!: (value: TaskPage) => void;
		const pending = new Promise<TaskPage>((resolve) => (resolveDeadlines = resolve));
		const listDeadlines = vi.fn().mockReturnValue(pending);
		render(Page, { props: { gateway: gatewayStub({ listDeadlines }) } });

		// Both overdue and upcoming requests must be in flight before revoking entitlement.
		await waitFor(() => expect(listDeadlines).toHaveBeenCalledTimes(2));
		readableModules.set(new Set());
		resolveDeadlines(pageOf([mockTask('t9', 'Revoked Task', '2026-12-06')]));

		await waitFor(() => {
			expect(screen.getByText('Calendar module is not enabled for this workspace.')).toBeDefined();
		});
		expect(screen.queryByText('Revoked Task')).toBeNull();
	});

	it('guards against unentitled module access', async () => {
		readableModules.set(new Set());
		const mockGateway: WorkflowGateway = {
			loadContext: vi.fn(),
			listBoards: vi.fn(),
			listColumns: vi.fn(),
			listTemplates: vi.fn(),
			createBoard: vi.fn(),
			updateBoard: vi.fn(),
			createColumn: vi.fn(),
			updateColumn: vi.fn(),
			deleteColumn: vi.fn(),
			createTemplate: vi.fn(),
			updateTemplate: vi.fn(),
			applyTemplate: vi.fn(),
			listTasks: vi.fn(),
			listMatterTasks: vi.fn(),
			listDeadlines: vi.fn(),
			listCompletedTasksForUser: vi.fn(),
			getTask: vi.fn(),
			createTask: vi.fn(),
			patchTask: vi.fn(),
			setTaskPin: vi.fn(),
			getTaskReview: vi.fn(),
			submitTaskDraft: vi.fn(),
			decideTaskReview: vi.fn(),
			getTaskHistory: vi.fn(),
			resolveMissingMatters: vi.fn()
		};

		render(Page, { props: { gateway: mockGateway } });
		await waitFor(() => {
			expect(screen.getByText('Calendar module is not enabled for this workspace.')).toBeDefined();
		});
		expect(mockGateway.listDeadlines).not.toHaveBeenCalled();
	});
});
