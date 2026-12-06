import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '../mocks/app/state.svelte';
import type { SearchResults } from '#lib/api.ts';

const { apiMock, gotoMock } = vi.hoisted(() => ({
	apiMock: { search: vi.fn() },
	gotoMock: vi.fn()
}));

vi.mock('#lib/api.ts', async () => ({ ...(await vi.importActual<typeof import('#lib/api.ts')>('#lib/api.ts')), api: apiMock }));
vi.mock('$app/navigation', () => ({ goto: gotoMock }));

import WorkspaceSearch from '#lib/components/shell/WorkspaceSearch.svelte';
import { buildNavigation } from '#lib/components/shell/nav.ts';

const nav = buildNavigation([], () => 'Matters');

const lease = { id: 'm-1', name: 'Commercial lease', contact_id: 'c-1', client_name: 'Synthetic Holdings' };
const shares = { id: 'm-2', name: 'Share purchase', contact_id: 'c-1', client_name: 'Synthetic Holdings' };

function deferred<T>() {
	let resolve!: (v: T) => void;
	const promise = new Promise<T>((r) => (resolve = r));
	return { promise, resolve };
}

async function openAndType(text: string) {
	await fireEvent.keyDown(window, { key: 'k', ctrlKey: true });
	const input = await screen.findByPlaceholderText('Search pages');
	await fireEvent.input(input, { target: { value: text } });
}

const task = { id: 't-1', title: 'Review NDA', matter_id: 'm-1', matter_name: 'Commercial lease', client_name: 'Synthetic Holdings' };
const otherTask = { id: 't-2', title: 'Review NDA', matter_id: 'm-2', matter_name: 'Share purchase', client_name: 'Synthetic Holdings' };

describe('WorkspaceSearch task results', () => {
	beforeEach(() => {
		Element.prototype.scrollIntoView ??= () => {};
		page.url = new URL('http://localhost/dashboard?tenant=t-1');
		apiMock.search.mockReset();
		gotoMock.mockReset();
	});
	afterEach(() => cleanup());

	it('shows same-titled tasks with their matter context and opens the exact task on the board', async () => {
		apiMock.search.mockResolvedValue({ matters: [], contacts: [], tasks: [task, otherTask] } satisfies SearchResults);
		render(WorkspaceSearch, { nav });
		await openAndType('nda');

		const first = await screen.findByRole('option', { name: /Commercial lease · Synthetic Holdings/ });
		const second = screen.getByRole('option', { name: /Share purchase · Synthetic Holdings/ });
		expect(first).toHaveTextContent('Task');
		expect(second).toHaveTextContent('Task');

		await fireEvent.click(second);
		expect(gotoMock).toHaveBeenCalledWith('/boards?matter=m-2&task=t-2&tenant=t-1');
	});

	it('clears task results and discards the in-flight response when the tenant changes', async () => {
		const first = deferred<SearchResults>();
		const second = deferred<SearchResults>();
		apiMock.search.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
		render(WorkspaceSearch, { nav });
		await openAndType('nda');
		await waitFor(() => expect(apiMock.search).toHaveBeenCalledWith('t-1', 'nda'));

		page.url = new URL('http://localhost/dashboard?tenant=t-2');
		await waitFor(() => expect(apiMock.search).toHaveBeenCalledWith('t-2', 'nda'));

		first.resolve({ matters: [], contacts: [], tasks: [task] });
		await Promise.resolve();
		second.resolve({ matters: [], contacts: [], tasks: [] });
		await waitFor(() => expect(screen.queryByText('Searching matters…')).not.toBeInTheDocument());
		expect(screen.queryByRole('option', { name: /Commercial lease · Synthetic Holdings/ })).not.toBeInTheDocument();
	});

	it('discards an older task response that arrives after a newer query', async () => {
		const stale = deferred<SearchResults>();
		apiMock.search
			.mockReturnValueOnce(stale.promise)
			.mockResolvedValueOnce({ matters: [], contacts: [], tasks: [otherTask] } satisfies SearchResults);
		render(WorkspaceSearch, { nav });
		await openAndType('nda');
		await waitFor(() => expect(apiMock.search).toHaveBeenCalledTimes(1));
		await fireEvent.input(screen.getByPlaceholderText('Search pages'), { target: { value: 'share' } });

		await screen.findByRole('option', { name: /Share purchase · Synthetic Holdings/ });
		stale.resolve({ matters: [], contacts: [], tasks: [task] });
		await Promise.resolve();
		expect(screen.queryByRole('option', { name: /Commercial lease · Synthetic Holdings/ })).not.toBeInTheDocument();
	});
});

describe('WorkspaceSearch matter results', () => {
	beforeEach(() => {
		Element.prototype.scrollIntoView ??= () => {}; // jsdom lacks it; bits-ui Command calls it on selection
		page.url = new URL('http://localhost/dashboard?tenant=t-1');
		apiMock.search.mockReset();
		gotoMock.mockReset();
	});
	afterEach(() => cleanup());

	it('shows two matters for one client with type and client context, and opens the scoped matter', async () => {
		apiMock.search.mockResolvedValue({ matters: [lease, shares], contacts: [], tasks: [] } satisfies SearchResults);
		render(WorkspaceSearch, { nav });
		await openAndType('synthetic');

		const item = await screen.findByRole('option', { name: /Commercial lease/ });
		expect(screen.getByRole('option', { name: /Share purchase/ })).toBeInTheDocument();
		expect(item).toHaveTextContent('Synthetic Holdings');
		expect(item).toHaveTextContent('Matter');
		expect(apiMock.search).toHaveBeenLastCalledWith('t-1', 'synthetic');

		await fireEvent.click(item);
		expect(gotoMock).toHaveBeenCalledWith('/contacts/c-1/matters?matter=m-1&tenant=t-1');
	});

	it('shows contacts with type and context, opening each record', async () => {
		apiMock.search.mockResolvedValue({
			matters: [],
			contacts: [{ id: 'c-1', name: 'Synthetic Holdings', contact_type: 'CUSTOMER', email: 'billing@example.test' }],
			tasks: []
		} satisfies SearchResults);
		render(WorkspaceSearch, { nav });
		await openAndType('syn');

		const contact = await screen.findByRole('option', { name: /billing@example.test/ });
		expect(contact).toHaveTextContent('Contact');
		expect(screen.queryByRole('option', { name: /INV-/ })).toBeNull();

		await fireEvent.click(contact);
		expect(gotoMock).toHaveBeenLastCalledWith('/contacts/c-1/matters?tenant=t-1');
	});

	it('shows no suggestions when the search is denied', async () => {
		apiMock.search.mockRejectedValue(new Error('Access denied to this tenant'));
		render(WorkspaceSearch, { nav });
		await openAndType('synthetic');

		expect(await screen.findByText(/Record search is unavailable/)).toBeInTheDocument();
		expect(screen.queryByRole('option', { name: /Commercial lease/ })).not.toBeInTheDocument();
	});

	it('clears results and discards the in-flight response when the tenant changes', async () => {
		const first = deferred<SearchResults>();
		const second = deferred<SearchResults>();
		apiMock.search.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
		render(WorkspaceSearch, { nav });
		await openAndType('synthetic');
		await waitFor(() => expect(apiMock.search).toHaveBeenCalledWith('t-1', 'synthetic'));

		page.url = new URL('http://localhost/dashboard?tenant=t-2');
		await waitFor(() => expect(apiMock.search).toHaveBeenCalledWith('t-2', 'synthetic'));

		first.resolve({ matters: [lease], contacts: [], tasks: [] });
		await Promise.resolve();
		second.resolve({ matters: [], contacts: [], tasks: [] });
		await waitFor(() => expect(screen.queryByText('Searching matters…')).not.toBeInTheDocument());
		expect(screen.queryByRole('option', { name: /Commercial lease/ })).not.toBeInTheDocument();
	});

	it('discards an older response that arrives after a newer query', async () => {
		const stale = deferred<SearchResults>();
		apiMock.search.mockReturnValueOnce(stale.promise).mockResolvedValueOnce({ matters: [shares], contacts: [], tasks: [] });
		render(WorkspaceSearch, { nav });
		await openAndType('lease');
		await waitFor(() => expect(apiMock.search).toHaveBeenCalledTimes(1));
		await fireEvent.input(screen.getByPlaceholderText('Search pages'), { target: { value: 'share' } });

		await screen.findByRole('option', { name: /Share purchase/ });
		stale.resolve({ matters: [lease], contacts: [], tasks: [] });
		await Promise.resolve();
		expect(screen.queryByRole('option', { name: /Commercial lease/ })).not.toBeInTheDocument();
	});
});
