import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';

const mockApi = vi.hoisted(() => ({
	getTenant: vi.fn(),
	updateTenant: vi.fn()
}));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));
vi.mock('$app/state', () => ({
	page: { url: new URL('http://localhost/settings/company?tenant=t1') }
}));

import CompanyPage from '../../routes/settings/company/+page.svelte';

const tenant = { id: 't1', name: 'Acme', vertical: null, settings: {} };

function pickFile(file: File) {
	const input = screen.getByLabelText('Upload Logo') as HTMLInputElement;
	return fireEvent.change(input, { target: { files: [file] } });
}

describe('company logo upload', () => {
	beforeEach(() => {
		mockApi.getTenant.mockResolvedValue(tenant);
	});
	afterEach(() => {
		cleanup();
		vi.resetAllMocks();
	});

	it('exposes the logo picker as a visible, labelled file input', async () => {
		render(CompanyPage);
		const input = (await screen.findByLabelText('Upload Logo')) as HTMLInputElement;
		expect(input.type).toBe('file');
		expect(input).toBeVisible();
		expect(input.accept).toBe('image/png,image/jpeg,image/svg+xml');
		expect(input.closest('button')).toBeNull();
	});

	it('rejects an oversize logo without reading it', async () => {
		render(CompanyPage);
		await screen.findByLabelText('Upload Logo');
		const big = new File([new Uint8Array(500 * 1024 + 1)], 'big.png', { type: 'image/png' });
		await pickFile(big);
		expect(await screen.findByText('Logo file must be less than 500KB')).toBeVisible();
		expect(screen.queryByRole('img', { name: 'Company logo' })).toBeNull();
	});

	it('shows the chosen logo as a preview and keeps it on save', async () => {
		mockApi.updateTenant.mockImplementation(async (_id: string, body: { settings: { logo: string } }) => ({
			...tenant,
			settings: { logo: body.settings.logo }
		}));
		render(CompanyPage);
		await screen.findByLabelText('Upload Logo');
		await pickFile(new File(['png-bytes'], 'logo.png', { type: 'image/png' }));
		const preview = await screen.findByRole('img', { name: 'Company logo' });
		expect(preview.getAttribute('src')).toMatch(/^data:image\/png;base64,/);

		await fireEvent.submit(document.getElementById('company-settings-form') as HTMLFormElement);
		await waitFor(() => expect(mockApi.updateTenant).toHaveBeenCalled());
		expect(mockApi.updateTenant.mock.calls[0][1].settings.logo).toMatch(/^data:image\/png;base64,/);
	});
});
