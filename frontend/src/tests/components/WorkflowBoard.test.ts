import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import { tenantRole } from '#lib/stores/role.ts';
import { api, type TaskReview } from '#lib/api.ts';
import { HttpError } from '#lib/errors.ts';
import { createApiWorkflowGateway } from '#lib/workflows/gateway.ts';
import { createFixtureWorkflowGateway } from '#lib/workflows/fixtures.ts';
import WorkflowBoard from '#lib/workflows/WorkflowBoard.svelte';
import { kanbanMoveCapture } from './fixtures/kanbanMoveCapture';

// Swap only SVAR's Kanban for a wrapper that records the onmovecard prop; the real Kanban still renders.
// Dynamic imports keep this factory free of top-level bindings, since vi.mock is hoisted.
vi.mock('@svar-ui/svelte-kanban', async (importOriginal) => {
	const actual = await importOriginal<typeof import('@svar-ui/svelte-kanban')>();
	const capture = await import('./fixtures/kanbanMoveCapture');
	capture.kanbanMoveCapture.Inner = actual.Kanban;
	const wrapper = await import('./fixtures/CapturingKanban.svelte');
	return { ...actual, Kanban: wrapper.default };
});

const TENANT_ID = '00000000-0000-0000-0000-000000000101';

// SVAR omits the summary for an empty column, so read counts per header and treat a missing summary as 0.
function columnCounts(container: HTMLElement): string[] {
	return Array.from(container.querySelectorAll('.wx-column-header')).map(
		(header) => header.querySelector('.wx-column-summary')?.textContent?.trim() ?? '0'
	);
}

// Rendering 200+ kanban cards blocks for ~2s alone and over 5s when the full suite runs in parallel.
const HEAVY_BOARD_TIMEOUT = 20_000;

describe('WorkflowBoard', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		tenantRole.set(null);
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it('renders two matters for one client on the same board with ordered columns and configured Matter label', async () => {
		const gateway = createFixtureWorkflowGateway({
			tenantId: TENANT_ID,
			matterLabel: 'Engagement',
			referenceDate: '2026-12-02'
		});

		const { container } = render(WorkflowBoard, {
			props: { tenantId: TENANT_ID, gateway }
		});

		await waitFor(() => expect(screen.getByLabelText('Workflow board')).toHaveValue('board-inc'));
		await waitFor(() => {
			expect(screen.getByTestId('workflow-total-count')).toHaveTextContent('5 tasks');
		});

		// Configured tenant label ("Engagement" / "Engagements")
		await fireEvent.click(screen.getByRole('button', { name: 'Filters' }));
		expect(screen.getByLabelText('Engagement')).toBeInTheDocument();
		expect(screen.getByRole('option', { name: 'All Engagements' })).toBeInTheDocument();

		// Both matters for Harbourview Ventures Inc. appear on the Incorporation board
		const boardRegion = screen.getByTestId('workflow-board-scroll');
		// The OBCA matter has three cards on this board (intake, filings, completed retainer)
		expect(within(boardRegion).getAllByText('Ontario OBCA Incorporation')).toHaveLength(3);
		expect(within(boardRegion).getByText('Federal Subsidiary Incorporation')).toBeInTheDocument();
		expect(within(boardRegion).getByText('File Ontario Articles of Incorporation')).toBeInTheDocument();
		expect(within(boardRegion).getByText('Draft Federal subsidiary organizational resolutions')).toBeInTheDocument();

		// Admin-configured columns rendered in configured position order using stable IDs
		const headerIds = Array.from(container.querySelectorAll('.wx-column-header')).map((el) =>
			el.getAttribute('data-column-id')
		);
		expect(headerIds).toEqual([':col-intake', ':col-articles', ':col-minutebook', ':col-complete']);

		const summaries = columnCounts(container);
		expect(summaries).toEqual(['1', '2', '1', '1']);
	});

	it('opens the matter review queue across boards and removes exactly the decided draft', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, role: 'admin' });
		const matterId = '20000000-0000-0000-0000-000000000001';
		const second = await gateway.createTask(TENANT_ID, matterId, {
			board_id: 'board-lease', column_id: 'col-lease-review', title: 'Review lease terms', description: ''
		});
		const first = await gateway.getTask(TENANT_ID, 'task-obca-2');
		const pending = new Set([first.id, second.id]);
		const listMatterTasks = vi.spyOn(gateway, 'listMatterTasks').mockImplementation(async (_tenant, matter, filter) => {
			expect(matter).toBe(matterId);
			expect(filter?.board_id).toBeUndefined();
			expect(filter?.pending_review).toBe(true);
			const items = [first, second].filter((t) => pending.has(t.id));
			return { items, total: items.length, limit: 200, offset: 0 };
		});
		const review: TaskReview = {
			can_review: true, decisions: [], drafts: [{
				version: 3, body: 'Terms ready for judgment.', source_refs: ['Lease section 5'],
				review_column_id: 'col-lease-review', approved_column_id: 'col-complete', changes_column_id: 'col-intake',
				created_at: '2026-12-02T12:00:00Z', created_by: 'writer'
			}]
		};
		gateway.getTaskReview = vi.fn().mockResolvedValue(review);
		const decide = vi.spyOn(gateway, 'decideTaskReview').mockImplementation(async (_tenant, id, version, decision) => {
			pending.delete(id);
			return { ...review, decisions: [{ version, decision, reviewer_id: 'admin', decided_at: '2026-12-03T12:00:00Z' }] };
		});
		render(WorkflowBoard, { props: { tenantId: TENANT_ID, initialMatterId: matterId, initialReview: 'pending', gateway } });
		const row = within(await screen.findByTestId('workflow-list-item-' + second.id)).getByRole('button', { name: /^(?!Pin |High priority for ).*Review lease terms/ });
		expect(screen.getByRole('heading', { name: 'Review queue · Across boards', level: 2 })).toBeVisible();
		expect(screen.getByTestId('workflow-list-item-' + first.id)).toHaveTextContent('Incorporation');
		expect(listMatterTasks).toHaveBeenCalled();
		await fireEvent.click(row);
		const sheet = await screen.findByTestId('task-detail-sheet');
		const source = await within(sheet).findByText('Lease section 5');
		expect(source).toBeVisible();
		await waitFor(() => expect(source.compareDocumentPosition(within(sheet).getByTestId('task-detail-summary')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy());
		expect(within(sheet).queryByTestId('task-detail-move')).toBeNull();
		await fireEvent.click(within(sheet).getByRole('button', { name: 'Approve draft v3' }));
		await waitFor(() => expect(screen.getByTestId('workflow-total-count')).toHaveTextContent('1 task'));
		expect(decide).toHaveBeenCalledWith(TENANT_ID, second.id, 3, 'approve');
		expect(within(sheet).getByText(/Approved/)).toBeVisible();
		expect(screen.getByTestId('workflow-list-item-' + first.id)).toBeInTheDocument();
		expect(screen.queryByTestId('workflow-list-item-' + second.id)).toBeNull();
	});

	it('requires a fresh read and explicit decision after a concurrent revision', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID });
		const snapshot = (version: number): TaskReview => ({
			drafts: [{ version, body: 'Draft text ' + version, source_refs: [], review_column_id: 'a', approved_column_id: 'b',
				changes_column_id: 'c', created_at: '2026-01-01T00:00:00Z', created_by: 'author' }], decisions: [], can_review: true
		});
		gateway.getTaskReview = vi.fn().mockResolvedValueOnce(snapshot(1)).mockResolvedValue(snapshot(2));
		gateway.decideTaskReview = vi.fn().mockRejectedValue(new HttpError('Draft was revised', 409));
		render(WorkflowBoard, { props: { tenantId: TENANT_ID, initialTaskId: 'task-obca-2', gateway } });
		await fireEvent.click(await screen.findByRole('button', { name: 'Approve draft v1' }));
		expect(await screen.findByText('Draft was revised')).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Approve draft v1' })).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Reload draft' }));
		expect(await screen.findByRole('button', { name: 'Approve draft v2' })).toBeVisible();
		expect(gateway.decideTaskReview).toHaveBeenCalledTimes(1);
	});

	it('submits a revision from the displayed version and keeps approval controls restricted', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, role: 'accountant' });
		const current = { version: 4, body: 'Existing text', source_refs: ['Source A'],
			review_column_id: 'col-articles', approved_column_id: 'col-complete', changes_column_id: 'col-intake',
			created_at: '2026-01-01T12:00:00Z', created_by: 'writer' };
		gateway.getTaskReview = vi.fn().mockResolvedValue({ drafts: [current], decisions: [], can_review: false });
		const submit = vi.spyOn(gateway, 'submitTaskDraft').mockImplementation(async (_tenant, _id, input) => ({
			drafts: [{ ...current, ...input, version: 5 }], decisions: [], can_review: false
		}));
		const list = vi.spyOn(gateway, 'listTasks');
		render(WorkflowBoard, { props: { tenantId: TENANT_ID, initialTaskId: 'task-obca-2', initialReview: 'mine', gateway } });
		await fireEvent.click(await screen.findByRole('button', { name: 'Submit a revision' }));
		expect(list).toHaveBeenCalledWith(TENANT_ID, expect.objectContaining({ needs_my_review: true }));
		expect(screen.queryByRole('button', { name: 'Approve draft v4' })).toBeNull();
		await fireEvent.input(screen.getByLabelText('Draft text'), { target: { value: 'Revised text' } });
		await fireEvent.input(screen.getByLabelText(/one per line/), { target: { value: 'Source A\nSource B' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Submit for review' }));
		expect(await screen.findByText('Draft v5')).toBeVisible();
		expect(submit).toHaveBeenCalledWith(TENANT_ID, 'task-obca-2', {
			expected_version: 4, body: 'Revised text', source_refs: ['Source A', 'Source B'],
			review_column_id: 'col-articles', approved_column_id: 'col-complete', changes_column_id: 'col-intake'
		});
		expect(screen.queryByRole('button', { name: 'Approve draft v5' })).toBeNull();
	});

	it('opens the task form in the chosen lane in both views', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID });
		render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });
		await fireEvent.click(await screen.findByRole('button', { name: 'Add card to Articles & Filings' }));
		expect(screen.getByLabelText('Column')).toHaveValue('col-articles');
		await fireEvent.click(within(screen.getByTestId('create-task-dialog')).getByRole('button', { name: 'Cancel' }));
		await fireEvent.click(screen.getByRole('button', { name: 'List' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Add task to Minute Book' }));
		expect(screen.getByLabelText('Column')).toHaveValue('col-minutebook');
	});

	it('creates and edits the task that represents the whole matter without offering draft approval on it', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID });
		const create = vi.spyOn(gateway, 'createTask');
		const patch = vi.spyOn(gateway, 'patchTask');
		const consumed = vi.fn();
		render(WorkflowBoard, { props: { tenantId: TENANT_ID, createRequested: true, onConsumeCreate: consumed, gateway } });
		const dialog = await screen.findByTestId('create-task-dialog');
		expect(consumed).toHaveBeenCalledTimes(1);
		await fireEvent.input(within(dialog).getByLabelText('Title'), { target: { value: 'Matter lifecycle' } });
		await fireEvent.click(within(dialog).getByRole('checkbox'));
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Create task' }));
		await waitFor(() => expect(create).toHaveBeenCalledWith(TENANT_ID, expect.any(String), expect.objectContaining({ whole_matter: true })));
		const card = await screen.findByText('Matter lifecycle');
		await fireEvent.click(card);
		const sheet = await screen.findByTestId('task-detail-sheet');
		expect(within(sheet).queryByRole('heading', { name: 'Draft review' })).toBeNull();
		await fireEvent.click(within(sheet).getByRole('button', { name: 'Edit task' }));
		await fireEvent.click(within(sheet).getByRole('checkbox'));
		await fireEvent.click(within(sheet).getByRole('button', { name: 'Save changes' }));
		await waitFor(() => expect(patch).toHaveBeenCalledWith(TENANT_ID, expect.any(String), { whole_matter: false }, undefined));
		expect(await within(sheet).findByRole('heading', { name: 'Draft review' })).toBeVisible();
	});

	it('opens a deep-linked task that lives on a non-default board and loads that board', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, referenceDate: '2026-12-02' });
		// board-lease sorts after board-inc, so the default board is Incorporation.
		const leaseTaskId = 'task-lease-1';

		render(WorkflowBoard, {
			props: { tenantId: TENANT_ID, gateway, matterId: '', initialTaskId: leaseTaskId }
		});

		const sheet = await screen.findByTestId('task-detail-sheet');
		expect(within(sheet).getByText('Review permitted use and indemnity clauses')).toBeInTheDocument();
		expect(screen.getByLabelText('Workflow board')).toHaveValue('board-lease');
		const boardRegion = await screen.findByTestId('workflow-board-scroll');
		expect(within(boardRegion).getAllByText('Review permitted use and indemnity clauses').length).toBeGreaterThan(0);
		expect(within(boardRegion).queryByText('File Ontario Articles of Incorporation')).not.toBeInTheDocument();
	});

	it('drops a deep link to a task the user cannot read and shows the default board without a sheet', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, referenceDate: '2026-12-02' });
		gateway.revokeMatterAccess('20000000-0000-0000-0000-000000000004');

		render(WorkflowBoard, {
			props: { tenantId: TENANT_ID, gateway, initialTaskId: 'task-lease-1' }
		});

		await waitFor(() => expect(screen.getByLabelText('Workflow board')).toHaveValue('board-inc'));
		expect(screen.queryByTestId('task-detail-sheet')).not.toBeInTheDocument();
		expect(screen.getByLabelText('Workflow board')).toHaveValue('board-inc');
	});

	it('renders cards past the first 200 tasks on an ordinary board', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID });
		const task = await gateway.getTask(TENANT_ID, 'task-obca-2');
		const cards = Array.from({ length: 201 }, (_, index) => ({ ...task, id: 'task-' + index, title: 'Task ' + (index + 1) }));
		const list = vi.spyOn(gateway, 'listTasks').mockImplementation(async (_tenant, query) => {
			const offset = query?.offset ?? 0;
			return { items: cards.slice(offset, offset + 200), total: cards.length, limit: 200, offset };
		});
		render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });
		expect(await screen.findByText('Task 201', {}, { timeout: HEAVY_BOARD_TIMEOUT })).toBeInTheDocument();
		expect(list).toHaveBeenCalledWith(TENANT_ID, expect.objectContaining({ offset: 200, board_id: task.board_id }));
		expect(screen.getByTestId('workflow-total-count')).toHaveTextContent('201 tasks');
	}, HEAVY_BOARD_TIMEOUT);

	it('allows a viewer to read a permitted card with no edit controls', async () => {
		const gateway = createFixtureWorkflowGateway({
			tenantId: TENANT_ID,
			role: 'viewer',
			referenceDate: '2026-12-02'
		});

		vi.spyOn(gateway, 'getTaskHistory').mockResolvedValue([{
			id: 12, field: 'column', actor_user_id: 'retired-agent-id', actor_name: 'Retired drafting agent',
			occurred_at: '2026-12-01T10:00:00Z', old_value: { name: 'Intake' }, new_value: { name: 'Drafting' }
		}]);

		render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });

		await screen.findByTestId('viewer-readonly-banner');
		expect(screen.queryByRole('button', { name: /^Add card to / })).not.toBeInTheDocument();
		expect(screen.queryByTestId('new-board-btn')).not.toBeInTheDocument();
		// open the More menu to prove manage items are not inside it (not vacuous - showReviewItem still renders the dropdown)
		await fireEvent.click(await screen.findByTestId('more-actions-btn'));
		expect(screen.queryByTestId('manage-columns-btn')).not.toBeInTheDocument();
		expect(screen.queryByTestId('manage-templates-btn')).not.toBeInTheDocument();

		const card = await screen.findByTestId('workflow-card-task-obca-2');
		await fireEvent.click(card);

		const sheet = await screen.findByTestId('task-detail-sheet');
		expect(within(sheet).getByTestId('task-detail-readonly')).toBeInTheDocument();
		expect(within(sheet).getByText('Submit OBCA Form 1 and confirm certificate of incorporation.')).toBeInTheDocument();
		expect(await within(sheet).findByText(/Retired drafting agent/)).toBeInTheDocument();
		expect(within(sheet).queryByTestId('task-detail-move')).not.toBeInTheDocument();
		expect(within(sheet).queryByTestId('task-detail-form')).not.toBeInTheDocument();
	});

	it('clears the card, open detail panel, and counts on refresh after access is removed', async () => {
		const gateway = createFixtureWorkflowGateway({
			tenantId: TENANT_ID,
			referenceDate: '2026-12-02'
		});

		const { container, component } = render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });

		const targetCard = await screen.findByTestId('workflow-card-task-cbca-1');
		await fireEvent.click(targetCard);
		await screen.findByTestId('task-detail-sheet');
		expect(screen.getByTestId('workflow-total-count')).toHaveTextContent('5 tasks');

		// Revoke access to the Federal Subsidiary Incorporation matter
		gateway.revokeMatterAccess('20000000-0000-0000-0000-000000000002');
		component.triggerRefresh();

		await waitFor(() => {
			expect(screen.queryByTestId('workflow-card-task-cbca-1')).not.toBeInTheDocument();
		});
		expect(screen.queryByTestId('task-detail-sheet')).not.toBeInTheDocument();
		expect(screen.getByTestId('workflow-total-count')).toHaveTextContent('4 tasks');

		const summaries = columnCounts(container);
		expect(summaries).toEqual(['1', '1', '1', '1']);
	});

	it('clears a denied matter queue without widening its scope on refresh', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID });
		const matter = '20000000-0000-0000-0000-000000000001';
		const allTasks = vi.spyOn(gateway, 'listTasks');
		const { component } = render(WorkflowBoard, { props: { tenantId: TENANT_ID, initialMatterId: matter, initialReview: 'pending', initialTaskId: 'task-obca-2', gateway } });
		await screen.findByTestId('task-detail-sheet');
		gateway.revokeMatterAccess(matter);
		component.triggerRefresh();
		await waitFor(() => expect(screen.queryByTestId('task-detail-sheet')).toBeNull());
		expect(screen.queryByTestId('workflow-list-item-task-obca-2')).toBeNull();
		expect(allTasks).not.toHaveBeenCalled();
	});

	it('keeps the second panel open when the first task save finishes late', async () => {
		const gateway = createFixtureWorkflowGateway({tenantId: TENANT_ID});
		const a = await gateway.getTask(TENANT_ID, 'task-obca-2');
		let finish!: () => void;
		vi.spyOn(gateway, 'patchTask').mockImplementationOnce(() => new Promise((resolve) => {
			finish = () => resolve({ ...a, title: 'Changed first task' });
		}));
		render(WorkflowBoard, {props: {tenantId: TENANT_ID, gateway}});
		await fireEvent.click(await screen.findByTestId('workflow-card-task-obca-2'));
		const sheet = await screen.findByTestId('task-detail-sheet');
		await fireEvent.click(within(sheet).getByRole('button', { name: 'Edit task' }));
		await fireEvent.input(within(sheet).getByLabelText('Title'), {target:{value:'Changed first task'}});
		await fireEvent.click(within(sheet).getByRole('button', {name:'Save changes'}));
		await fireEvent.click(within(sheet).getByRole('button', {name:'Close'}));
		await fireEvent.click(await screen.findByTestId('workflow-card-task-cbca-1'));
		finish();
		await waitFor(() => expect(screen.getByTestId('workflow-card-task-obca-2')).toHaveTextContent('Changed first task'));
		expect(within(screen.getByTestId('task-detail-sheet')).getByRole('heading', {name:'Draft Federal subsidiary organizational resolutions'})).toBeVisible();
	});

	it('never restores a revoked task after a delayed move rejection', async () => {
		const gateway = createFixtureWorkflowGateway({tenantId:TENANT_ID});
		let fail!: () => void;
		vi.spyOn(gateway, 'patchTask').mockImplementationOnce(() => new Promise((_resolve, reject) => {
			fail = () => reject(new HttpError('Rejected', 409));
		}));
		const { component } = render(WorkflowBoard, {props: {tenantId:TENANT_ID, gateway}});
		await fireEvent.click(await screen.findByTestId('workflow-card-task-cbca-1'));
		const sheet = await screen.findByTestId('task-detail-sheet');
		await fireEvent.change(within(sheet).getByLabelText('Move to column'), {target:{value:'col-minutebook'}});
		await fireEvent.click(within(sheet).getByRole('button', {name:'Move'}));
		gateway.revokeMatterAccess('20000000-0000-0000-0000-000000000002');
		component.triggerRefresh();
		await waitFor(() => expect(screen.queryByTestId('task-detail-sheet')).toBeNull());
		fail();
		await Promise.resolve();
		expect(screen.queryByTestId('workflow-card-task-cbca-1')).toBeNull();
		expect(screen.getByTestId('workflow-total-count')).toHaveTextContent('4 tasks');
	});

	it('restores the card to its confirmed column when a keyboard move is rejected, and moves when accepted', async () => {
		const gateway = createFixtureWorkflowGateway({
			tenantId: TENANT_ID,
			referenceDate: '2026-12-02'
		});

		render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });

		const card = await screen.findByTestId('workflow-card-task-obca-2');
		await fireEvent.click(card);
		const sheet = await screen.findByTestId('task-detail-sheet');

		// Reject move
		gateway.setRejectNextMove('Column transition rejected by policy', 409);
		const moveSelect = within(sheet).getByLabelText('Move to column') as HTMLSelectElement;
		await fireEvent.change(moveSelect, { target: { value: 'col-minutebook' } });
		await fireEvent.click(within(sheet).getByRole('button', { name: 'Move' }));

		await waitFor(() => {
			expect(within(sheet).getByText('Column transition rejected by policy')).toBeInTheDocument();
		});
		// Card & select restore to confirmed column col-articles ("Articles & Filings")
		expect(moveSelect.value).toBe('col-articles');
		expect(within(sheet).getByText('Articles & Filings', { selector: '[data-slot="badge"]' })).toBeInTheDocument();

		// Succeed move
		await fireEvent.change(moveSelect, { target: { value: 'col-minutebook' } });
		await fireEvent.click(within(sheet).getByRole('button', { name: 'Move' }));

		await waitFor(() => {
			expect(within(sheet).getByText('Minute Book', { selector: '[data-slot="badge"]' })).toBeInTheDocument();
		});
		expect(within(sheet).getByTestId('task-history-list')).toHaveTextContent(
			'Moved from Articles & Filings to Minute Book'
		);
	});

	it('supports Alt+ArrowRight keyboard move directly on a focused card', async () => {
		const gateway = createFixtureWorkflowGateway({
			tenantId: TENANT_ID,
			referenceDate: '2026-12-02'
		});

		const { container } = render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });

		const cardWrapper = await waitFor(() => {
			const el = container.querySelector('.wx-card[data-id=":task-obca-1"]');
			expect(el).toBeTruthy();
			return el as HTMLElement;
		});

		await fireEvent.keyDown(cardWrapper, { key: 'ArrowRight', altKey: true });

		await waitFor(() => {
			const summaries = columnCounts(container);
			expect(summaries).toEqual(['0', '3', '1', '1']);
		});
	});

	it('marks a task with a pending draft and blocks drag and keyboard moves before calling the API', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, referenceDate: '2026-12-02' });
		gateway.setPendingReview(['task-obca-1']);
		const patchSpy = vi.spyOn(gateway, 'patchTask');

		const { container } = render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });

		expect(await screen.findByTestId('workflow-card-in-review-task-obca-1')).toHaveTextContent('In review');
		expect(screen.queryByTestId('workflow-card-in-review-task-obca-2')).not.toBeInTheDocument();
		const before = columnCounts(container);

		// Drag
		kanbanMoveCapture.onmovecard!({ id: 'task-obca-1', column: 'col-articles' });
		await waitFor(() => {
			expect(screen.getByText(/draft waiting for review/)).toBeInTheDocument();
		});

		// Keyboard
		const card = container.querySelector('.wx-card[data-id=":task-obca-1"]') as HTMLElement;
		await fireEvent.keyDown(card, { key: 'ArrowRight', altKey: true });

		expect(patchSpy).not.toHaveBeenCalled();
		await waitFor(() => expect(columnCounts(container)).toEqual(before));

		// Tasks without a pending draft still move
		const other = container.querySelector('.wx-card[data-id=":task-obca-2"]') as HTMLElement;
		await fireEvent.keyDown(other, { key: 'ArrowRight', altKey: true });
		await waitFor(() => expect(patchSpy).toHaveBeenCalledTimes(1));
	});

	it('lets an admin configure an agent handoff and explicitly clear it', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, role: 'admin' });
		const context = await gateway.loadContext(TENANT_ID);
		context.assignees.push({ user_id: 'agent-id', label: 'Drafting assistant', role: 'agent' });
		vi.spyOn(gateway, 'loadContext').mockResolvedValue(context);
		const update = vi.spyOn(gateway, 'updateColumn');
		render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });
		await fireEvent.click(await screen.findByTestId('more-actions-btn'));
		await fireEvent.click(await screen.findByTestId('manage-columns-btn'));
		const editor = within(await screen.findByTestId('column-editor-col-articles'));
		await fireEvent.change(editor.getByLabelText('Handler'), { target: { value: 'agent-id' } });
		await fireEvent.input(editor.getByLabelText('Instructions'), { target: { value: 'Prepare draft articles' } });
		for (const [label, id] of [['During review', 'col-minutebook'], ['After approval', 'col-complete'], ['After changes requested', 'col-articles']]) {
			await fireEvent.change(editor.getByLabelText(label), { target: { value: id } });
		}
		await fireEvent.click(editor.getByRole('button', { name: 'Save column' }));
		await waitFor(() => expect(update).toHaveBeenCalledWith(TENANT_ID, 'board-inc', 'col-articles', expect.objectContaining({
			handoff: { handler_id: 'agent-id', instructions: 'Prepare draft articles',
				review_column_id: 'col-minutebook', next_column_id: 'col-complete', back_column_id: 'col-articles' }
		})));
		await waitFor(() => expect(editor.getByRole('button', { name: 'Save column' })).toBeEnabled());
		expect(editor.getByLabelText('Handler')).toHaveValue('agent-id');
		await fireEvent.change(editor.getByLabelText('Handler'), { target: { value: '' } });
		expect(editor.queryByLabelText('Instructions')).toBeNull();
		await fireEvent.click(editor.getByRole('button', { name: 'Save column' }));
		await waitFor(() => expect(update).toHaveBeenLastCalledWith(TENANT_ID, 'board-inc', 'col-articles', expect.objectContaining({ handoff: {} })));
	});

	it.each([['Provider unavailable', 'Provider unavailable'], ['', 'The runner did not provide error details.']])('shows the handler and run failure on the board and in the list, with error details in the task panel (%s)', async (progress, expected) => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, role: 'viewer' });
		const cols = await gateway.listColumns(TENANT_ID, 'board-inc');
		const source = cols.find((c) => c.id === 'col-articles')!;
		source.handoff = { handler_id: 'agent-id', handler_role: 'agent', handler_name: 'Drafting assistant' };
		vi.spyOn(gateway, 'listColumns').mockResolvedValue(cols);
		const list = gateway.listTasks.bind(gateway);
		vi.spyOn(gateway, 'listTasks').mockImplementation(async (tenant, query) => {
			const page = await list(tenant, query);
			for (const task of page.items) {
				if (task.id === 'task-obca-2') Object.assign(task, { run_status: 'failed', run_progress: progress, assignee_name: 'Drafting assistant' });
			}
			return page;
		});
		const { container } = render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });
		const card = await screen.findByTestId('workflow-card-task-obca-2');
		expect(card).toHaveTextContent('Agent run failed');
		expect(card).toHaveTextContent('Drafting assistant');
		expect(container.querySelector('.wx-column-header[data-column-id=":col-articles"]')).toHaveTextContent('→ Drafting assistant');
		expect(screen.queryByTestId('manage-columns-btn')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'List' }));
		const row = await screen.findByTestId('workflow-list-item-task-obca-2');
		expect(screen.getByRole('heading', { name: /Articles & Filings.*Drafting assistant/ })).toBeVisible();
		await fireEvent.click(within(row).getByRole('button', { name: /Agent run failed.*View error/ }));
		expect(within(await screen.findByTestId('task-detail-sheet')).getByText(expected)).toBeVisible();
	});

	it('preserves tasks when renaming a column and leaves existing cards alone when changing a template', async () => {
		const gateway = createFixtureWorkflowGateway({
			tenantId: TENANT_ID,
			referenceDate: '2026-12-02'
		});

		const { container } = render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });
		await waitFor(() => expect(screen.getByLabelText('Workflow board')).toHaveValue('board-inc'));

		// Rename column col-articles -> Corporate Filings
		await fireEvent.click(await screen.findByTestId('more-actions-btn'));
		await fireEvent.click(screen.getByTestId('manage-columns-btn'));
		const colDialog = await screen.findByTestId('manage-columns-dialog');
		const colRow = within(colDialog).getByTestId('column-editor-col-articles');
		const nameInput = within(colRow).getByLabelText('Column name');
		await fireEvent.input(nameInput, { target: { value: 'Corporate Filings' } });
		await fireEvent.click(within(colRow).getByRole('button', { name: 'Save column' }));

		await waitFor(() => {
			expect(container.querySelector('.wx-column-header[data-column-id=":col-articles"]')).toHaveTextContent('Corporate Filings');
		});
		await fireEvent.keyDown(colDialog, { key: 'Escape' });

		// Existing tasks remain preserved in col-articles
		const articlesHeader = container.querySelector('.wx-column-header[data-column-id=":col-articles"]');
		expect(articlesHeader).toHaveTextContent('Corporate Filings');
		expect(screen.getByTestId('workflow-card-task-obca-2')).toBeInTheDocument();
		expect(screen.getByTestId('workflow-card-task-cbca-1')).toBeInTheDocument();

		// Update template -> existing cards stay unchanged; applying template creates updated tasks
		await fireEvent.click(screen.getByTestId('manage-templates-btn'));
		const tplDialog = await screen.findByTestId('manage-templates-dialog');
		const itemInputs = within(tplDialog).getAllByLabelText('Template item title');
		await fireEvent.input(itemInputs[0], { target: { value: 'Updated NUANS & AML Check' } });
		await fireEvent.click(within(tplDialog).getByRole('button', { name: 'Save template' }));

		await waitFor(() => {
			expect(screen.queryByTestId('manage-templates-dialog')).not.toBeInTheDocument();
		});
		// Existing card titles were NOT rewritten
		expect(screen.getByText('Clear corporate name NUANS search')).toBeInTheDocument();
		expect(screen.queryByText('Updated NUANS & AML Check')).not.toBeInTheDocument();

		// Apply updated template creates new tasks from updated definition
		await fireEvent.click(screen.getByTestId('apply-template-btn'));
		const applyDialog = await screen.findByTestId('apply-template-dialog');
		await fireEvent.click(within(applyDialog).getByRole('button', { name: 'Create tasks from template' }));

		await waitFor(() => {
			expect(screen.getByText('Updated NUANS & AML Check')).toBeInTheDocument();
		});
		expect(screen.getByTestId('workflow-total-count')).toHaveTextContent('7 tasks');
	});

	it('opens a deep-linked task that lives on a non-default board and loads that board', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, referenceDate: '2026-12-02' });
		// board-lease sorts after board-inc, so the default board is Incorporation.
		const leaseTaskId = 'task-lease-1';

		render(WorkflowBoard, {
			props: { tenantId: TENANT_ID, gateway, matterId: '', initialTaskId: leaseTaskId }
		});

		const sheet = await screen.findByTestId('task-detail-sheet');
		expect(within(sheet).getByText('Review permitted use and indemnity clauses')).toBeInTheDocument();
		expect(screen.getByLabelText('Workflow board')).toHaveValue('board-lease');
		const boardRegion = await screen.findByTestId('workflow-board-scroll');
		expect(within(boardRegion).getAllByText('Review permitted use and indemnity clauses').length).toBeGreaterThan(0);
		expect(within(boardRegion).queryByText('File Ontario Articles of Incorporation')).not.toBeInTheDocument();
	});

	it('drops a deep link to a task the user cannot read and shows the default board without a sheet', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, referenceDate: '2026-12-02' });
		gateway.revokeMatterAccess('20000000-0000-0000-0000-000000000004');

		render(WorkflowBoard, {
			props: { tenantId: TENANT_ID, gateway, initialTaskId: 'task-lease-1' }
		});

		await waitFor(() => expect(screen.getByLabelText('Workflow board')).toHaveValue('board-inc'));
		expect(screen.queryByTestId('task-detail-sheet')).not.toBeInTheDocument();
		expect(screen.getByLabelText('Workflow board')).toHaveValue('board-inc');
	});

	it('loads every page of tasks through the API gateway, requesting offsets 0 and 200', async () => {
		const task = (i: number) => ({
			id: `bulk-${i}`,
			tenant_id: TENANT_ID,
			contact_id: 'c-1',
			matter_id: 'm-1',
			board_id: 'b-1',
			column_id: 'col-1',
			title: `Bulk task ${i}`,
			description: '',
			assignee_user_id: null,
			due_date: null,
			created_by: 'u-1',
			created_at: '2026-12-01T00:00:00Z',
			updated_at: '2026-12-01T00:00:00Z'
		});
		const all = Array.from({ length: 205 }, (_, i) => task(i));
		const listTasksSpy = vi.spyOn(api, 'listTasks').mockImplementation(async (_t, filter) => {
			const limit = Math.min(filter?.limit ?? 50, 200);
			const offset = filter?.offset ?? 0;
			if (filter?.pending_review) return { items: [], total: 0, limit, offset };
			return { items: all.slice(offset, offset + limit), total: all.length, limit, offset };
		});
		vi.spyOn(api, 'getCurrentUser').mockResolvedValue({
			id: 'u-1',
			email: 'counsel@example.com',
			name: 'Counsel One',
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
				role: 'owner',
				is_default: true
			}
		]);
		vi.spyOn(api, 'listWorkspaceMatters').mockResolvedValue([
			{
				id: 'm-1',
				tenant_id: TENANT_ID,
				contact_id: 'c-1',
				name: 'File 101',
				reference: '101',
				next_key_date: null,
				responsible_lawyer_id: null, practice_area: null,
				stage: null,
				client_name: 'Client One',
				responsible_lawyer_name: null,
				outstanding_reviews: 0
			}
		]);
		vi.spyOn(api, 'listTenantUsers').mockResolvedValue([]);
		vi.spyOn(api, 'listTaskBoards').mockResolvedValue([
			{ id: 'b-1', tenant_id: TENANT_ID, name: 'Real Estate' }
		]);
		vi.spyOn(api, 'listTaskColumns').mockResolvedValue([
			{ id: 'col-1', tenant_id: TENANT_ID, board_id: 'b-1', name: 'Open', position: 0, completed: false }
		]);
		vi.spyOn(api, 'listTaskTemplates').mockResolvedValue([]);

		render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway: createApiWorkflowGateway(api) } });

		// The count badge updates before the 205 cards finish rendering, so wait for the last card itself.
		expect(await screen.findByTestId('workflow-card-bulk-204', {}, { timeout: HEAVY_BOARD_TIMEOUT })).toBeInTheDocument();
		expect(screen.getByTestId('workflow-total-count')).toHaveTextContent('205 tasks');
		expect(listTasksSpy.mock.calls.filter(([, filter]) => !filter?.pending_review).map(([, filter]) => [filter?.limit, filter?.offset])).toEqual([
			[200, 0],
			[200, 200]
		]);
	}, HEAVY_BOARD_TIMEOUT);

	it('ignores a second move to a different column while the first move is still pending', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, referenceDate: '2026-12-02' });
		const patchSpy = vi.spyOn(gateway, 'patchTask');
		const deferred = gateway.deferNextPatch();

		const { container } = render(WorkflowBoard, {
			props: { tenantId: TENANT_ID, gateway, initialBoardId: 'board-inc' }
		});
		await waitFor(() => expect(container.querySelector('.wx-card[data-id=":task-obca-1"]')).toBeTruthy());
		const onmovecard = kanbanMoveCapture.onmovecard;
		expect(onmovecard).not.toBeNull();

		// Two drags of one card to different columns while the first PATCH is still held open.
		onmovecard!({ id: 'task-obca-1', column: 'col-articles' });
		onmovecard!({ id: 'task-obca-1', column: 'col-minutebook' });

		expect(patchSpy).toHaveBeenCalledTimes(1);
		expect(patchSpy.mock.calls[0][2]).toEqual({ column_id: 'col-articles' });

		deferred.release();
		await waitFor(() => {
			expect(columnCounts(container)).toEqual(['0', '3', '1', '1']);
		});
		expect(patchSpy).toHaveBeenCalledTimes(1);
	});

	it('wires live Stage 2 API endpoints and backend filters through createApiWorkflowGateway', async () => {
		const listTasksSpy = vi.spyOn(api, 'listTasks').mockResolvedValue({
			items: [
				{
					id: 'task-api-1',
					tenant_id: TENANT_ID,
					contact_id: 'c-1',
					matter_id: 'm-1',
					board_id: 'b-1',
					column_id: 'col-1',
					title: 'API Draft Review',
					description: 'Loaded from HTTP boundary',
					assignee_user_id: 'u-1',
					due_date: '2026-12-10',
					created_by: 'u-1',
					created_at: '2026-12-01T10:00:00Z',
					updated_at: '2026-12-01T10:00:00Z'
				}
			],
			total: 1,
			limit: 200,
			offset: 0
		});
		const listMatterTasksSpy = vi.spyOn(api, 'listMatterTasks').mockResolvedValue({
			items: [],
			total: 0,
			limit: 200,
			offset: 0
		});
		vi.spyOn(api, 'getCurrentUser').mockResolvedValue({
			id: 'u-1',
			email: 'counsel@example.com',
			name: 'Counsel One',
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
						date_format: 'YYYY-MM-DD',
						matter_label: 'File'
					},
					is_active: true,
					onboarding_completed: true,
					created_at: '2026-01-01T00:00:00Z',
					updated_at: '2026-01-01T00:00:00Z'
				},
				role: 'owner',
				is_default: true
			}
		]);
		vi.spyOn(api, 'listWorkspaceMatters').mockResolvedValue([{
			id: 'm-1', tenant_id: TENANT_ID, contact_id: 'c-1', name: 'File 101', client_name: 'Client Alpha',
			reference: 'MAT-00101', stage: 'Intake', next_key_date: null, responsible_lawyer_id: null, practice_area: null,
			responsible_lawyer_name: null, outstanding_reviews: 0
		}]);
		vi.spyOn(api, 'listTenantUsers').mockResolvedValue([
			{
				tenant_id: TENANT_ID,
				user_id: 'u-1',
				role: 'owner',
				is_default: true,
				is_active: true,
				created_at: '2026-01-01T00:00:00Z'
			},
			{ tenant_id: TENANT_ID, user_id: 'draft', role: 'agent', name: 'Drafting agent', is_default: false, is_active: true, created_at: '' },
			{ tenant_id: TENANT_ID, user_id: 'old-agent', role: 'agent', name: 'Revoked agent', is_default: false, is_active: false, created_at: '' }
		]);
		vi.spyOn(api, 'listTaskBoards').mockResolvedValue([
			{ id: 'b-1', tenant_id: TENANT_ID, name: 'Real Estate' }
		]);
		vi.spyOn(api, 'listTaskColumns').mockResolvedValue([
			{ id: 'col-1', tenant_id: TENANT_ID, board_id: 'b-1', name: 'Open', position: 0, completed: false },
			{ id: 'col-2', tenant_id: TENANT_ID, board_id: 'b-1', name: 'Closed', position: 1, completed: true }
		]);
		vi.spyOn(api, 'listTaskTemplates').mockResolvedValue([]);

		const apiGateway = createApiWorkflowGateway(api);
		render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway: apiGateway } });

		await screen.findByText('API Draft Review');
		expect(within(screen.getByTestId('workflow-board-scroll')).getByText('File 101')).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Filters' }));
		expect(screen.getByRole('option', { name: 'Drafting agent' })).toBeInTheDocument();
		expect(screen.queryByRole('option', { name: 'Revoked agent' })).toBeNull();
		expect(screen.getByLabelText('File')).toBeInTheDocument();
		expect(listTasksSpy).toHaveBeenCalledWith(TENANT_ID, expect.objectContaining({ board_id: 'b-1', limit: 200 }));

		// Filter by matter -> invokes Stage 2 matter-scoped route
		await fireEvent.change(screen.getByLabelText('File'), { target: { value: 'm-1' } });
		await waitFor(() => {
			expect(listMatterTasksSpy).toHaveBeenCalledWith(
				TENANT_ID,
				'm-1',
				expect.objectContaining({ board_id: 'b-1', limit: 200 })
			);
		});
	});

	it('offers New Task as a toolbar button and a separate mobile FAB, with no h1 or board-name heading', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, role: 'admin' });
		render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });
		await screen.findByTestId('new-task-btn');
		expect(screen.getByTestId('new-task-btn')).toHaveTextContent('New task');
		expect(screen.getByTestId('new-task-fab')).toHaveAccessibleName('New task');
		expect(screen.getByTestId('new-task-fab')).not.toBe(screen.getByTestId('new-task-btn'));
		expect(screen.queryByRole('heading', { level: 1 })).not.toBeInTheDocument();
		expect(screen.queryByRole('heading', { name: 'Incorporation' })).not.toBeInTheDocument();
	});

	it('shows the queue label as an h2 only in cross-board queue mode', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, role: 'admin' });
		render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });
		await screen.findByTestId('more-actions-btn');
		expect(screen.queryByTestId('queue-heading')).not.toBeInTheDocument();
		await fireEvent.click(screen.getByTestId('more-actions-btn'));
		await fireEvent.click(await screen.findByRole('menuitem', { name: 'Review queue' }));
		expect(await screen.findByRole('heading', { name: 'Review queue · Across boards', level: 2 })).toBeVisible();
	});

	it('labels the pin tooltip Pin to top, then Unpin once pinned', async () => {
		const gateway = createFixtureWorkflowGateway({ tenantId: TENANT_ID, role: 'admin' });
		render(WorkflowBoard, { props: { tenantId: TENANT_ID, gateway } });
		const card = await screen.findByTestId('workflow-card-task-obca-2');
		const footerOf = () => card.closest('.wx-card-wrap, .wx-card')?.parentElement ?? document.body;
		const pin = () => within(footerOf()).getByRole('button', { name: /^Pin / });
		await fireEvent.focus(pin());
		await waitFor(() => expect(document.querySelector('[data-slot="tooltip-content"]')).toHaveTextContent('Pin to top'));
		await fireEvent.click(pin());
		await fireEvent.blur(pin());
		await fireEvent.focus(pin());
		await waitFor(() => expect(document.querySelector('[data-slot="tooltip-content"]')).toHaveTextContent(/^Unpin/));
	});
});
