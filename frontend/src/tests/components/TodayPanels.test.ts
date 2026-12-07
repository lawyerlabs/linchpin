import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, within, fireEvent, waitFor } from '@testing-library/svelte';
import type { MatterTask, MatterWorkspaceRow, TaskPage } from '#lib/api.ts';

const { apiMock } = vi.hoisted(() => ({
	apiMock: { setTaskPin: vi.fn(), listDeadlines: vi.fn(), listTasks: vi.fn(), listWorkspaceMatters: vi.fn(), getMyTenants: vi.fn() }
}));

vi.mock('#lib/api.ts', async () => ({ ...(await vi.importActual<typeof import('#lib/api.ts')>('#lib/api.ts')), api: apiMock }));

import TodayPanels from '#lib/workflows/TodayPanels.svelte';
import { recordMatterVisit, recentMatterIds } from '#lib/workflows/recentMatters.ts';
import * as m from '#lib/paraglide/messages.js';

const task = (id: string, title: string, matter_id: string, due_date: string | null): MatterTask => ({
	id,
	title,
	matter_id,
	due_date,
	tenant_id: 't-1',
	contact_id: 'c-1',
	board_id: 'b-1',
	column_id: 'col-1',
	description: '',
	assignee_user_id: 'u-1',
	created_by: 'u-1',
	created_at: '2026-11-01T00:00:00Z',
	updated_at: '2026-11-01T00:00:00Z'
});
const pageOf = (items: MatterTask[], total = items.length): TaskPage => ({ items, total, limit: 5, offset: 0 });
const matter = (id: string, name: string) => ({ id, name, client_name: 'Synthetic Holdings' }) as MatterWorkspaceRow;

describe('TodayPanels', () => {
	beforeEach(() => {
		// The global setup stubs localStorage; give these tests a working in-memory store.
		const store = new Map<string, string>();
		vi.mocked(localStorage.getItem).mockImplementation((key) => store.get(key) ?? null);
		vi.mocked(localStorage.setItem).mockImplementation((key, value) => void store.set(key, String(value)));
		for (const fn of Object.values(apiMock)) fn.mockReset();
		apiMock.listWorkspaceMatters.mockResolvedValue([matter('m-1', 'Commercial lease'), matter('m-2', 'Share purchase')]);
	});
	afterEach(() => cleanup());

	it('lists overdue then upcoming tasks with server totals and links each to its card', async () => {
		apiMock.listDeadlines.mockImplementation((_tenant: string, period: string) =>
			Promise.resolve(
				period === 'overdue'
					? pageOf([task('t-1', 'File statement of claim', 'm-1', '2026-11-20')], 3)
					: pageOf([task('t-2', 'Send closing agenda', 'm-2', '2026-12-10')], 7)
			)
		);
		apiMock.listTasks.mockResolvedValue(pageOf([]));
		render(TodayPanels, { tenantId: 't-1' });

		const due = await screen.findByRole('region', { name: 'Due & overdue' });
		const overdue = await within(due).findByRole('link', { name: /File statement of claim/ });
		expect(overdue).toHaveAttribute('href', '/boards?matter=m-1&task=t-1&tenant=t-1');
		expect(overdue.querySelector('time')).toHaveAttribute('datetime', '2026-11-20');
		expect(overdue).toHaveTextContent('Commercial lease');
		const upcoming = within(due).getByRole('link', { name: /Send closing agenda/ });
		expect(upcoming.querySelector('time')).toHaveAttribute('datetime', '2026-12-10');
		expect(overdue.compareDocumentPosition(upcoming) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
		expect(within(due).getByTestId('today-due-counts')).toHaveTextContent('3 overdue · 7 upcoming');
		expect(within(due).getByRole('link', { name: 'All my deadlines' })).toHaveAttribute('href', '/boards/deadlines?tenant=t-1');
		expect(apiMock.listTasks).toHaveBeenCalledWith('t-1', { needs_my_review: true, limit: 5 });
	});

	it('updates both appearances of a personal pin and keeps the priority flag read-only for a viewer', async () => {
		const row = task('t-1', 'Review letter', 'm-1', '2026-12-03');
		apiMock.listTasks.mockResolvedValue(pageOf([{ ...row }]));
		apiMock.listDeadlines.mockImplementation((_tenant, period) => Promise.resolve(pageOf(period === 'upcoming' ? [{ ...row }] : [])));
		apiMock.setTaskPin.mockResolvedValue({ pinned: true });
		render(TodayPanels, { tenantId: 't-1', role: 'viewer' });
		const pins = await screen.findAllByRole('button', { name: 'Pin Review letter' });
		await fireEvent.click(pins[0]);
		await waitFor(() => expect(screen.getAllByRole('button', { name: 'Pin Review letter', pressed: true })).toHaveLength(2));
		expect(apiMock.setTaskPin).toHaveBeenCalledWith('t-1', 't-1', true);
		for (const flag of screen.getAllByRole('button', { name: 'High priority for Review letter' })) expect(flag).toBeDisabled();
	});

	it('shows drafts waiting for my review and an empty due state', async () => {
		apiMock.listDeadlines.mockResolvedValue(pageOf([]));
		apiMock.listTasks.mockResolvedValue(pageOf([task('t-3', 'Review NDA draft', 'm-2', null)], 1));
		render(TodayPanels, { tenantId: 't-1' });

		const waiting = await screen.findByRole('region', { name: 'Waiting on me' });
		expect(await within(waiting).findByRole('link', { name: /Review NDA draft/ })).toHaveAttribute(
			'href',
			'/boards?matter=m-2&task=t-3&tenant=t-1'
		);
		expect(within(waiting).getByTestId('today-review-count')).toHaveTextContent('1 waiting');
		expect(await screen.findByText(/Nothing due/)).toBeInTheDocument();
	});

	it('offers the review queue as the next step when nothing waits for me', async () => {
		apiMock.listDeadlines.mockResolvedValue(pageOf([]));
		apiMock.listTasks.mockResolvedValue(pageOf([]));
		render(TodayPanels, { tenantId: 't-1' });

		const waiting = await screen.findByRole('region', { name: 'Waiting on me' });
		expect(await within(waiting).findByText(m.today_nothingWaitingDesc())).toBeInTheDocument();
		expect(within(waiting).getByRole('link', { name: 'Review queue' })).toHaveAttribute(
			'href',
			'/boards?needs_my_review=true&tenant=t-1'
		);
	});

	it('names the pin and flag controls with their tooltip copy', async () => {
		const row = task('t-1', 'Review letter', 'm-1', '2026-12-03');
		apiMock.listTasks.mockResolvedValue(pageOf([{ ...row }]));
		apiMock.listDeadlines.mockResolvedValue(pageOf([]));
		render(TodayPanels, { tenantId: 't-1', role: 'accountant' });
		const pin = (await screen.findAllByRole('button', { name: 'Pin Review letter' }))[0];
		expect(pin).toHaveAttribute('aria-pressed', 'false');
		expect(pin).toHaveAccessibleName('Pin Review letter');
		const flag = (await screen.findAllByRole('button', { name: 'High priority for Review letter' }))[0];
		expect(flag).toHaveAttribute('aria-pressed', 'false');
		expect(m.boards_pinLabel()).toBe('Pin to top');
		expect(m.boards_flagLabel()).toBe('Flag as high priority');
	});

	it('shows recent matters in visit order and drops matters the viewer can no longer see', async () => {
		apiMock.listDeadlines.mockResolvedValue(pageOf([]));
		apiMock.listTasks.mockResolvedValue(pageOf([]));
		recordMatterVisit('t-1', 'm-1');
		recordMatterVisit('t-1', 'm-gone');
		recordMatterVisit('t-1', 'm-2');
		expect(recentMatterIds('t-1')).toEqual(['m-2', 'm-gone', 'm-1']);
		render(TodayPanels, { tenantId: 't-1' });

		const recent = await screen.findByRole('region', { name: 'Recent matters' });
		await within(recent).findByRole('link', { name: /Share purchase/ });
		const names = within(recent)
			.getAllByRole('link', { name: /Share purchase|Commercial lease/ })
			.map((item) => item.textContent?.trim());
		expect(names).toEqual([expect.stringContaining('Share purchase'), expect.stringContaining('Commercial lease')]);
		expect(within(recent).getByRole('link', { name: /Share purchase/ })).toHaveAttribute('href', '/matters/m-2?tenant=t-1');
	});

	it('reports a failed panel without hiding the others', async () => {
		apiMock.listDeadlines.mockRejectedValue(new Error('down'));
		apiMock.listTasks.mockResolvedValue(pageOf([]));
		render(TodayPanels, { tenantId: 't-1' });

		const due = await screen.findByRole('region', { name: 'Due & overdue' });
		expect(await within(due).findByRole('alert')).toHaveTextContent('could not load');
		expect(await screen.findByText(m.today_nothingWaitingDesc())).toBeInTheDocument();
	});
});
