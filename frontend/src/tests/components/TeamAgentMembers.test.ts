import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { page } from '../mocks/app/state.svelte';
import TeamSettings from '../../routes/settings/users/+page.svelte';
import { tenantRole } from '#lib/stores/role.ts';


const mockApi = vi.hoisted(() => ({
	listTenantUsers: vi.fn(), listInvitations: vi.fn(), listAgentMembers: vi.fn(),
	createAgentMember: vi.fn(), renameAgentMember: vi.fn(), revokeAgentMember: vi.fn(),
	listRunnerCredentials: vi.fn(), issueRunnerCredential: vi.fn(), revokeRunnerCredential: vi.fn(), listAgentRuns: vi.fn(),
	setAgentMembersPaused: vi.fn(), getTenant: vi.fn()
}));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));
const mockConfirm = vi.hoisted(() => ({ confirmAction: vi.fn() }));
vi.mock('#lib/stores/confirm.svelte.ts', () => mockConfirm);

function visit(query: string) {
	page.url = new URL('http://localhost/settings/users?tenant=firm' + query);
}

const agent = { id: 'draft', name: 'Drafting agent', revoked: false };

describe('Team agent members', () => {
	beforeEach(() => {
		vi.resetAllMocks();
		visit('&tab=agents');
		tenantRole.set('admin');
		mockApi.listTenantUsers.mockResolvedValue([
			{ user_id: 'human-id', name: 'human-id', role: 'owner', is_active: true },
			{ user_id: 'agent-id', role: 'agent', is_active: true }
		]);
		mockApi.listInvitations.mockResolvedValue([]);
		mockApi.getTenant.mockResolvedValue({ chat_agents: [] });
		mockApi.listAgentMembers.mockResolvedValue({ paused: false, agents: [] });
	});

	afterEach(() => {
		cleanup();
		tenantRole.set(null);
		vi.restoreAllMocks();
	});

	it('creates, renames and revokes agents separately from chat agents', async () => {
		render(TeamSettings);
		expect(await screen.findByText('No agent members yet.')).toBeInTheDocument();
		expect(screen.getByRole('heading', { name: 'Chat agents' })).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Pause all agents' })).toBeNull();
		mockApi.listAgentMembers.mockResolvedValue({ paused: false, agents: [agent] });
		await fireEvent.input(screen.getByLabelText('Agent name'), { target: { value: '  Drafting agent  ' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add agent' }));
		const item = await screen.findByRole('listitem');
		expect(mockApi.createAgentMember).toHaveBeenCalledWith('firm', agent.name);

		await fireEvent.click(within(item).getByRole('button', { name: 'Rename' }));
		await fireEvent.input(within(item).getByLabelText('Agent name'), { target: { value: 'Intake' } });
		mockApi.listAgentMembers.mockResolvedValue({ paused: false, agents: [{ ...agent, name: 'Intake' }] });
		await fireEvent.click(within(item).getByRole('button', { name: 'Save' }));
		await within(item).findByRole('heading', { name: 'Intake' });
		expect(mockApi.renameAgentMember).toHaveBeenCalledWith('firm', 'draft', 'Intake');

		mockConfirm.confirmAction.mockResolvedValueOnce(false);
		await fireEvent.click(within(item).getByRole('button', { name: 'Revoke' }));
		await waitFor(() => expect(mockApi.revokeAgentMember).not.toHaveBeenCalled());
		mockConfirm.confirmAction.mockResolvedValueOnce(true);
		mockApi.listAgentMembers.mockResolvedValue({ paused: false, agents: [{ ...agent, name: 'Intake', revoked: true }] });
		await fireEvent.click(within(item).getByRole('button', { name: 'Revoke' }));
		expect(await within(item).findByText('Revoked')).toBeInTheDocument();
		expect(mockApi.revokeAgentMember).toHaveBeenCalledWith('firm', 'draft');
		expect(within(item).queryByRole('button', { name: 'Rename' })).toBeNull();
	});

	it('issues a one-time credential, shows failed runs and revokes the issued credential', async () => {
		mockApi.listAgentMembers.mockResolvedValue({ paused: false, agents: [agent] });
		mockApi.listRunnerCredentials.mockResolvedValue([]);
		mockApi.listAgentRuns.mockResolvedValue([{ id: 'run', task_id: 'task', status: 'failed', progress: 'Model unavailable', created_at: '2026-01-10T12:00:00Z' }]);
		mockApi.issueRunnerCredential.mockResolvedValue({ id: 'cred', token: 'one-time-example', expires_at: '2090-01-01T00:00:00Z' });
		render(TeamSettings);
		await fireEvent.click(await screen.findByRole('button', { name: 'Runner credentials and runs' }));
		expect(await screen.findByText('Model unavailable')).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Issue credential' }));
		expect(await screen.findByLabelText(/Copy this runner credential now/)).toHaveValue('one-time-example');
		expect(mockApi.issueRunnerCredential).toHaveBeenCalledWith('firm', 'draft');
		await fireEvent.click(screen.getByRole('button', { name: 'Done' }));
		expect(screen.queryByDisplayValue('one-time-example')).toBeNull();
		const credentialRow = screen.getByText('cred').parentElement!;
		mockConfirm.confirmAction.mockResolvedValue(true);
		await fireEvent.click(within(credentialRow).getByRole('button', { name: 'Revoke' }));
		expect(mockApi.revokeRunnerCredential).toHaveBeenCalledWith('firm', 'draft', 'cred');
		expect(await within(credentialRow).findByText('Revoked')).toBeInTheDocument();
	});

	it('confirms a workspace-wide pause and permits the owner to resume', async () => {
		tenantRole.set('owner');
		mockApi.listAgentMembers.mockResolvedValue({ paused: false, agents: [agent] });
		render(TeamSettings);
		const pause = await screen.findByRole('button', { name: 'Pause all agents' });
		mockConfirm.confirmAction.mockResolvedValueOnce(false).mockResolvedValueOnce(true);
		await fireEvent.click(pause);
		expect(mockConfirm.confirmAction).toHaveBeenCalledWith(expect.objectContaining({ body: expect.stringContaining('cannot claim work') }));
		expect(mockApi.setAgentMembersPaused).not.toHaveBeenCalled();
		mockApi.listAgentMembers.mockResolvedValue({ paused: true, agents: [agent] });
		await fireEvent.click(pause);
		expect(await screen.findByText('Paused')).toBeInTheDocument();
		expect(mockApi.setAgentMembersPaused).toHaveBeenCalledWith('firm', true);
		mockApi.listAgentMembers.mockResolvedValue({ paused: false, agents: [agent] });
		await fireEvent.click(screen.getByRole('button', { name: 'Resume agents' }));
		expect(await screen.findByText('Active')).toBeInTheDocument();
		expect(mockApi.setAgentMembersPaused).toHaveBeenCalledWith('firm', false);
	});

	it('omits agent identities from People and hides the Agents tab from a viewer', async () => {
		visit('');
		render(TeamSettings);
		expect(await screen.findByText('human-id')).toBeInTheDocument();
		expect(screen.queryByText('agent-id')).toBeNull();
		expect(screen.getByRole('link', { name: 'Agents' })).toBeInTheDocument();
		tenantRole.set('viewer');
		visit('&tab=agents');
		await screen.findByRole('heading', { name: 'Chat agents' });
		expect(screen.queryByRole('link', { name: 'Agents' })).toBeNull();
		expect(screen.queryByRole('heading', { name: 'Agent members' })).toBeNull();
		expect(mockApi.listAgentMembers).not.toHaveBeenCalled();
	});
});
