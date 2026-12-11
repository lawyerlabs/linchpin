import { afterEach, expect, it, vi } from 'vitest';
import { cleanup, render, fireEvent, screen } from '@testing-library/svelte';
import { api, type MatterActivity as Event } from '#lib/api.ts';
import MatterActivity from '#lib/workflows/MatterActivity.svelte';
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
});
it('combines assignee and historical status filters and restores events when a chip is removed', async () => {
	setLocale(baseLocale, { reload: false });
	const first: Event = {
		id: 1,
		field: 'creation',
		task_title: 'Review letter',
		matter_name: 'Harbour',
		task_id: 't',
		matter_id: 'm',
		board_id: 'b',
		occurred_at: '2026-12-02T18:00:00Z',
		actor_name: 'Alex',
		actor_user_id: 'a',
		mine: true,
		assignee_known: true,
		assignee_id: 'a',
		assignee_name: 'Alex',
		status: 'Draft',
		completed: false,
		old_value: null,
		new_value: {},
	};
	vi.spyOn(api, 'listMatterActivity').mockResolvedValue([
		{
			...first,
			id: 3,
			task_title: 'File letter',
			mine: false,
			assignee_id: 'b',
			assignee_name: 'Sam',
			status: 'Signed',
			completed: true,
		},
		{ ...first, id: 2, status: 'Signed', completed: true, field: 'column' },
		first,
	]);
	render(MatterActivity, { props: { tenantId: 'tenant' } });
	await screen.findByText('File letter');
	await fireEvent.click(screen.getByRole('button', { name: 'Filters' }));
	await fireEvent.change(screen.getByRole('combobox', { name: 'Assignee' }), {
		target: { value: 'me' },
	});
	await fireEvent.change(
		screen.getByRole('combobox', { name: 'Status at the time' }),
		{ target: { value: 'Signed' } },
	);
	expect(screen.queryByText('File letter')).toBeNull();
	expect(screen.getAllByText('Review letter')).toHaveLength(1);
	expect(
		screen.getByRole('link', { name: 'View source task', hidden: true }),
	).toHaveAttribute('href', '/boards?tenant=tenant&matter=m&board=b&task=t');
	await fireEvent.click(
		screen.getByRole('button', { name: 'Remove Status at the time filter' }),
	);
	expect(screen.getAllByText('Review letter')).toHaveLength(2);
});

const row: Event = {
	id: 1,
	field: 'creation',
	task_title: 'Review letter',
	matter_name: 'Harbour',
	task_id: 't',
	matter_id: 'm',
	board_id: 'b',
	occurred_at: '2026-12-02T18:00:00Z',
	actor_name: 'Alex',
	actor_user_id: 'a',
	mine: true,
	assignee_known: true,
	assignee_id: 'a',
	assignee_name: 'Alex',
	status: 'Draft',
	completed: false,
	old_value: null,
	new_value: {},
};

it('explains when the matter has no activity at all', async () => {
	setLocale(baseLocale, { reload: false });
	vi.spyOn(api, 'listMatterActivity').mockResolvedValue([]);
	render(MatterActivity, { props: { tenantId: 'tenant' } });
	await screen.findByText(
		'No activity yet. Updates to tasks, stages, and assignments will appear here as work happens on this matter.',
	);
	expect(
		screen.queryByRole('button', { name: 'Clear filters' }),
	).toBeNull();
});

it('offers clear filters when filters match nothing and restores events', async () => {
	setLocale(baseLocale, { reload: false });
	vi.spyOn(api, 'listMatterActivity').mockResolvedValue([row]);
	render(MatterActivity, { props: { tenantId: 'tenant' } });
	await screen.findByText('Review letter');
	await fireEvent.click(screen.getByRole('button', { name: 'Filters' }));
	await fireEvent.input(screen.getByLabelText('From'), {
		target: { value: '2030-01-01' },
	});
	expect(screen.getByText('No events match the selected filters.')).toBeTruthy();
	await fireEvent.click(
		screen.getByRole('button', { name: 'Clear filters' }),
	);
	expect(screen.getByText('Review letter')).toBeTruthy();
	expect(
		screen.queryByText('No events match the selected filters.'),
	).toBeNull();
	expect(
		screen.queryByRole('button', { name: 'Clear filters' }),
	).toBeNull();
});
