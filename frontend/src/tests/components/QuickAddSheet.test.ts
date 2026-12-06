import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { page } from '../mocks/app/state.svelte';
import type { MatterWorkspaceRow } from '#lib/api.ts';

const { apiMock } = vi.hoisted(() => ({
	apiMock: { listWorkspaceMatters: vi.fn(), getMyTenants: vi.fn() }
}));

vi.mock('#lib/api.ts', async () => ({ ...(await vi.importActual<typeof import('#lib/api.ts')>('#lib/api.ts')), api: apiMock }));

import QuickAddSheet from '#lib/components/shell/QuickAddSheet.svelte';
import { recordMatterVisit } from '#lib/workflows/recentMatters.ts';

const matter = (id: string, name: string, reference: string) =>
	({ id, name, reference, client_name: 'Synthetic Holdings' }) as MatterWorkspaceRow;
const MATTERS = [
	matter('m-a', 'Asset sale', 'M-1'),
	matter('m-b', 'Bank refinancing', 'M-2'),
	matter('m-c', 'Commercial lease', 'M-3'),
	matter('m-d', 'Dispute', 'M-4')
];

async function optionNames() {
	const list = await screen.findByRole('list', { name: 'Matters' });
	return within(list)
		.getAllByRole('link')
		.map((link) => link.textContent?.replace(/\s+/g, ' ').trim());
}

describe('QuickAddSheet', () => {
	beforeEach(() => {
		const store = new Map<string, string>();
		vi.mocked(localStorage.getItem).mockImplementation((key) => store.get(key) ?? null);
		vi.mocked(localStorage.setItem).mockImplementation((key, value) => void store.set(key, String(value)));
		apiMock.listWorkspaceMatters.mockReset().mockResolvedValue(MATTERS);
		page.url = new URL('http://localhost/dashboard?tenant=t-1');
	});
	afterEach(() => cleanup());

	it('lists recent matters first, then the rest by name, each opening a new task on that matter', async () => {
		recordMatterVisit('t-1', 'm-d');
		recordMatterVisit('t-1', 'm-c');
		render(QuickAddSheet, { open: true, tenantId: 't-1' });

		expect((await optionNames()).map((name) => name?.split(' M-')[0])).toEqual([
			'Task on Commercial lease',
			'Task on Dispute',
			'Task on Asset sale',
			'Task on Bank refinancing'
		]);
		expect(screen.getByRole('link', { name: /Task on Dispute/ })).toHaveAttribute(
			'href',
			'/boards?matter=m-d&create=task&tenant=t-1'
		);
	});

	it('puts the matter on screen first and filters by name, client or reference', async () => {
		recordMatterVisit('t-1', 'm-c');
		page.url = new URL('http://localhost/matters/m-b?tenant=t-1');
		render(QuickAddSheet, { open: true, tenantId: 't-1' });

		expect((await optionNames())[0]).toContain('Task on Bank refinancing');
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Find a matter' }), { target: { value: 'm-4' } });
		expect(await optionNames()).toEqual([expect.stringContaining('Task on Dispute')]);
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Find a matter' }), { target: { value: 'zzz' } });
		expect(await screen.findByText('No Matters match your search.')).toBeInTheDocument();
	});

	it('reports a failed load', async () => {
		apiMock.listWorkspaceMatters.mockRejectedValue(new Error('down'));
		render(QuickAddSheet, { open: true, tenantId: 't-1' });
		expect(await screen.findByRole('alert')).toHaveTextContent('Could not load matters');
	});
});
