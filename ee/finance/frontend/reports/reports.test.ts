import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { page } from '$app/state';
import { api } from '#lib/api.ts';
import { saveBlob } from '#lib/utils/saveBlob.ts';
import ReportsPage from './+page.svelte';

vi.mock('#lib/api.ts', () => ({ api: { requestModule: vi.fn(), fetchModuleFile: vi.fn(), listContacts: vi.fn() } }));
vi.mock('#lib/utils/saveBlob.ts', () => ({ saveBlob: vi.fn() }));

const sample = { currency: 'CAD', columns: ['Contact', 'Total'], rows: [['Sample client', '123.45']] };
describe('Financial reports', () => {
	beforeEach(() => {
		page.url = new URL('http://localhost/finance/reports?tenant=firm1');
		vi.mocked(api.requestModule).mockResolvedValue(sample);
		vi.mocked(api.listContacts).mockResolvedValue([{ id: 'c1', name: 'Acme' }, { id: 'c2', name: 'Beta' }] as never);
	});
	afterEach(() => { cleanup(); vi.resetAllMocks(); });

	it('renders visible rows, switches report periods and downloads using the active filters', async () => {
		render(ReportsPage);
		expect(await screen.findByText('123.45')).toBeVisible();
		expect(api.requestModule).toHaveBeenCalledWith('GET', expect.stringContaining('/aged-receivables?as_of_date='));
		await fireEvent.change(screen.getByLabelText('Report'), { target: { value: 'cash-flow' } });
		await fireEvent.input(screen.getByLabelText('From'), { target: { value: '2025-06-01' } });
		await fireEvent.input(screen.getByLabelText('Through'), { target: { value: '2025-06-30' } });
		const path = '/api/v1/tenants/firm1/modules/finance/reports/cash-flow?start_date=2025-06-01&end_date=2025-06-30';
		await waitFor(() => expect(api.requestModule).toHaveBeenCalledWith('GET', path + '&format=table'));
		const blob = new Blob(['proof']);
		vi.mocked(api.fetchModuleFile).mockResolvedValue(blob);
		for (const format of ['csv', 'pdf', 'xlsx']) {
			await fireEvent.click(screen.getByRole('button', { name: 'Export ' + format.toUpperCase() }));
			await waitFor(() => expect(saveBlob).toHaveBeenCalledWith(blob, 'cash-flow-2025-06-01_2025-06-30.' + format));
			expect(api.fetchModuleFile).toHaveBeenCalledWith(path + '&format=' + format);
		}
	});

	it('shows the 13-week cash forecast as of a date', async () => {
		render(ReportsPage);
		await screen.findByText('123.45');
		await fireEvent.change(screen.getByLabelText('Report'), { target: { value: 'cash-forecast' } });
		await fireEvent.input(screen.getByLabelText('As of'), { target: { value: '2026-04-15' } });
		await waitFor(() => expect(api.requestModule).toHaveBeenCalledWith('GET', '/api/v1/tenants/firm1/modules/finance/reports/cash-forecast?as_of_date=2026-04-15&format=table'));
	});

	it('drops a pending export and clears rows when the user leaves the firm', async () => {
		let resolve!: (blob: Blob) => void;
		vi.mocked(api.fetchModuleFile).mockReturnValue(new Promise<Blob>((done) => { resolve = done; }));
		render(ReportsPage);
		await fireEvent.click(await screen.findByRole('button', { name: 'Export PDF' }));
		page.url = new URL('http://localhost/finance/reports');
		expect(await screen.findByText('Select a workspace to view its reports.')).toBeVisible();
		expect(screen.queryByText('Sample client')).toBeNull();
		resolve(new Blob());
		await Promise.resolve();
		expect(saveBlob).not.toHaveBeenCalled();
	});

	it('opens a contact statement from the link and downloads the same statement', async () => {
		page.url = new URL('http://localhost/finance/reports?tenant=firm1&report=contact-statement&contact=c1');
		vi.mocked(api.requestModule).mockResolvedValue({ ...sample, title: 'Statement: Acme' });
		render(ReportsPage);
		expect(await screen.findByRole('heading', { name: 'Statement: Acme' })).toBeVisible();
		const path = '/api/v1/tenants/firm1/modules/finance/contacts/c1/statement?start_date=';
		expect(api.requestModule).toHaveBeenCalledWith('GET', expect.stringContaining(path));
		await fireEvent.change(screen.getByLabelText('Report'), { target: { value: 'balance-confirmation' } });
		await waitFor(() => expect(api.requestModule).toHaveBeenCalledWith('GET', expect.stringMatching(/\/contacts\/c1\/balance-confirmation\?as_of_date=.*&format=table$/)));
		await fireEvent.change(screen.getByLabelText('Contact'), { target: { value: '' } });
		expect(await screen.findByRole('status')).toHaveTextContent('Choose a contact.');
		vi.mocked(api.fetchModuleFile).mockResolvedValue(new Blob());
		await fireEvent.change(screen.getByLabelText('Contact'), { target: { value: 'c2' } });
		await fireEvent.click(await screen.findByRole('button', { name: 'Export CSV' }));
		await waitFor(() => expect(api.fetchModuleFile).toHaveBeenCalledWith(expect.stringMatching(/\/contacts\/c2\/balance-confirmation\?as_of_date=.*&format=csv$/)));
	});
});
