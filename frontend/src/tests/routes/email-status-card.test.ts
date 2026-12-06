import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/svelte';
import EmailSettings from '../../routes/settings/email/+page.svelte';

const mockApi = vi.hoisted(() => ({
	getMyTenants: vi.fn(),
	getSMTPConfig: vi.fn(),
	getEmailLog: vi.fn()
}));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));

const blankConfig = {
	smtp_host: '',
	smtp_port: 587,
	smtp_username: '',
	smtp_from_email: '',
	smtp_from_name: '',
	smtp_use_tls: true
};

beforeEach(() => {
	window.history.replaceState({}, '', '/settings/email?tenant=t1');
});

afterEach(() => {
	cleanup();
	vi.resetAllMocks();
	window.history.replaceState({}, '', '/');
});

it('shows that email is not set up and hides the test send', async () => {
	mockApi.getSMTPConfig.mockResolvedValue(blankConfig);
	mockApi.getEmailLog.mockResolvedValue([]);
	render(EmailSettings);

	expect(await screen.findByText('● Not set up')).toBeInTheDocument();
	expect(screen.getByText('Configure SMTP below to enable outgoing email.')).toBeInTheDocument();
	expect(screen.queryByRole('textbox', { name: 'Test recipient email' })).toBeNull();
});

it('shows the firm sender and the last send with its type and error', async () => {
	mockApi.getSMTPConfig.mockResolvedValue({
		...blankConfig,
		smtp_host: 'smtp.example.com',
		smtp_from_email: 'billing@example.com',
		smtp_from_name: 'Example Law'
	});
	mockApi.getEmailLog.mockResolvedValue([
		{
			id: 'e1',
			tenant_id: 't1',
			email_type: 'invitation',
			recipient_email: 'client@example.com',
			subject: 'Invoice',
			status: 'FAILED',
			error_message: 'connection refused',
			created_at: '2026-12-01T12:00:00Z'
		}
	]);
	render(EmailSettings);

	expect(await screen.findByText('● Firm settings')).toBeInTheDocument();
	expect(screen.getByText('billing@example.com')).toBeInTheDocument();
	const lastSend = screen.getByText(/Last send:/);
	expect(lastSend).toHaveTextContent('Invitation Email');
	expect(lastSend).toHaveTextContent('client@example.com');
	expect(lastSend).toHaveTextContent('connection refused');
	expect(lastSend).not.toHaveTextContent('invitation');
	expect(screen.getByRole('textbox', { name: 'Test recipient email' })).toBeInTheDocument();
});

it('labels the server default when the server provides SMTP', async () => {
	mockApi.getSMTPConfig.mockResolvedValue({ ...blankConfig, is_default: true });
	mockApi.getEmailLog.mockResolvedValue([]);
	render(EmailSettings);

	expect(await screen.findByText('● Server default')).toBeInTheDocument();
	expect(screen.getByText('Using server-configured sender address.')).toBeInTheDocument();
});
