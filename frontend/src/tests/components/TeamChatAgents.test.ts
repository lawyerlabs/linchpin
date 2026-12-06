import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ChatAgent } from '#lib/api.ts';
import TeamChatAgents from '#lib/components/TeamChatAgents.svelte';
import { tenantRole } from '#lib/stores/role.ts';

const mockApi = vi.hoisted(() => ({
	getTenant: vi.fn(),
	setChatAgent: vi.fn(),
	setAIEnabled: vi.fn(),
	setChatRetention: vi.fn(),
	listProviderKeys: vi.fn(),
	listAgentModels: vi.fn(),
	setAgentModel: vi.fn(),
	removeAgentModel: vi.fn(),
	testProvider: vi.fn(),
	listModules: vi.fn()
}));
vi.mock('#lib/api.ts', () => ({ api: mockApi }));

beforeEach(() => mockApi.listModules.mockResolvedValue([]));

const roster: ChatAgent[] = Array.from({ length: 7 }, (_, index) => ({
	id: `agent-${index + 1}`,
	name: `Agent ${index + 1}`,
	description: `Capability ${index + 1}`,
	starters: [],
	enabled: index < 2,
	available: index !== 5
}));

describe('Team chat agents', () => {
	beforeEach(() => {
		vi.resetAllMocks();
		tenantRole.set('admin');
		mockApi.getTenant.mockResolvedValue({ chat_agents: roster });
		mockApi.listProviderKeys.mockResolvedValue([]);
		mockApi.listAgentModels.mockResolvedValue([]);
	});

	afterEach(() => {
		cleanup();
		tenantRole.set(null);
	});

	it('searches a roster with more than five agents and updates the selected agent', async () => {
		mockApi.setChatAgent.mockResolvedValue({});
		const onUpdated = vi.fn();
		window.addEventListener('chat-agents-updated', onUpdated, { once: true });
		try {
			render(TeamChatAgents, { tenantId: 'tenant-1' });
			const search = await screen.findByRole('searchbox', { name: 'Search chat agents' });
			expect(screen.getAllByRole('listitem')).toHaveLength(7);
			await fireEvent.input(search, { target: { value: ' CAPABILITY 7 ' } });
			const [row] = screen.getAllByRole('listitem');
			expect(screen.getAllByRole('listitem')).toHaveLength(1);
			expect(within(row).getByText('Agent 7')).toBeInTheDocument();
			await fireEvent.click(within(row).getByRole('button', { name: 'Enable Agent 7' }));
			expect(await screen.findByRole('button', { name: 'Disable Agent 7' })).toBeEnabled();
			expect(mockApi.setChatAgent).toHaveBeenCalledWith('tenant-1', 'agent-7', true);
			expect(onUpdated).toHaveBeenCalledWith(expect.objectContaining({ detail: 'tenant-1' }));
		} finally {
			window.removeEventListener('chat-agents-updated', onUpdated);
		}
	});

	it('confirms before turning AI off for the workspace and lets viewers see the state only', async () => {
		mockApi.setAIEnabled.mockResolvedValue({ ai_enabled: false });
		const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true);
		try {
			render(TeamChatAgents, { tenantId: 'tenant-1' });
			const toggle = await screen.findByRole('button', { name: 'Turn AI off' });
			await fireEvent.click(toggle);
			expect(mockApi.setAIEnabled).not.toHaveBeenCalled();
			await fireEvent.click(toggle);
			expect(await screen.findByRole('button', { name: 'Turn AI on' })).toBeEnabled();
			expect(mockApi.setAIEnabled).toHaveBeenCalledWith('tenant-1', false);
			expect(screen.getByText('AI turned off.')).toBeInTheDocument();
		} finally {
			confirm.mockRestore();
		}
		cleanup();
		tenantRole.set('viewer');
		mockApi.getTenant.mockResolvedValue({ chat_agents: roster, ai_enabled: false });
		render(TeamChatAgents, { tenantId: 'tenant-1' });
		expect(await screen.findByText('Off')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: /Turn AI/ })).toBeNull();
	});

	it('reports unavailable agents and offers viewers a read-only roster', async () => {
		tenantRole.set('viewer');
		render(TeamChatAgents, { tenantId: 'tenant-2' });
		expect(await screen.findByText('Unavailable')).toBeInTheDocument();
		expect(screen.getByText('Workspace owners and admins can change which agents are enabled.')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Disable Agent 1' })).toBeNull();
		expect(mockApi.setChatAgent).not.toHaveBeenCalled();
	});

	it('confirms a shorter retention period and saves it for this workspace', async () => {
		mockApi.getTenant.mockResolvedValue({ chat_agents: roster, chat_retention_days: 30 });
		mockApi.setChatRetention.mockResolvedValue({ chat_retention_days: 7 });
		const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true);
		try {
			render(TeamChatAgents, { tenantId: 'tenant-1' });
			const days = await screen.findByRole('spinbutton', { name: 'Chat retention in days' });
			expect(days).toHaveValue(30);
			await fireEvent.input(days, { target: { value: '7' } });
			const save = screen.getByRole('button', { name: 'Save' });
			await fireEvent.click(save);
			expect(mockApi.setChatRetention).not.toHaveBeenCalled();
			await fireEvent.click(save);
			expect(await screen.findByText('Chat retention saved.')).toBeInTheDocument();
			expect(mockApi.setChatRetention).toHaveBeenCalledWith('tenant-1', 7);
		} finally { confirm.mockRestore(); }
	});

	it('lets an admin assign a provider and model, then shows the saved assignment', async () => {
		mockApi.listProviderKeys.mockResolvedValue([
			{ id: 'ai.local', label: 'Local model', available: true, configured: true, fields: [], acknowledgement: { acknowledged_by: 'admin-1', acknowledged_at: '2026-12-01T00:00:00Z' } }
		]);
		mockApi.listAgentModels.mockResolvedValueOnce([]).mockResolvedValueOnce([
			{ agent_id: 'agent-1', provider: 'ai.local', model: 'm1', updated_at: '2026-12-02T00:00:00Z' }
		]);
		mockApi.testProvider.mockResolvedValue({ ok: true, models: ['m1'] });
		mockApi.setAgentModel.mockResolvedValue({ agent_id: 'agent-1', provider: 'ai.local', model: 'm1', updated_at: '2026-12-02T00:00:00Z' });
		const onUpdated = vi.fn();
		window.addEventListener('chat-agents-updated', onUpdated, { once: true });
		try {
			render(TeamChatAgents, { tenantId: 'tenant-1' });
			const row = (await screen.findByRole('heading', { name: 'Agent 1' })).closest('li') as HTMLElement;
			await fireEvent.input(within(row).getByLabelText('Model name'), { target: { value: 'm1' } });
			await fireEvent.click(within(row).getByRole('button', { name: 'Save model' }));
			await waitFor(() => expect(mockApi.setAgentModel).toHaveBeenCalledWith('tenant-1', 'agent-1', 'ai.local', 'm1'));
			expect(onUpdated).toHaveBeenCalledWith(expect.objectContaining({ detail: 'tenant-1' }));
			expect(await screen.findByText('Model saved for Agent 1.')).toBeInTheDocument();
		} finally {
			window.removeEventListener('chat-agents-updated', onUpdated);
		}
	});

	it('shows only the assignment state to members without model controls', async () => {
		tenantRole.set('member');
		mockApi.getTenant.mockResolvedValue({ chat_agents: roster.map((agent, index) => ({ ...agent, assigned: index === 0 })) });
		render(TeamChatAgents, { tenantId: 'tenant-2' });
		const row = (await screen.findByRole('heading', { name: 'Agent 1' })).closest('li') as HTMLElement;
		expect(within(row).getByText('Model assigned')).toBeInTheDocument();
		expect(within(row).queryByRole('button', { name: 'Save model' })).toBeNull();
		expect(mockApi.listProviderKeys).not.toHaveBeenCalled();
	});

	it('keeps the saved state and enables retry when an update fails', async () => {
		mockApi.setChatAgent.mockRejectedValue(new Error('Unable to save this agent'));
		render(TeamChatAgents, { tenantId: 'tenant-1' });
		const disable = await screen.findByRole('button', { name: 'Disable Agent 1' });
		await fireEvent.click(disable);
		expect(await screen.findByText('Unable to save this agent')).toBeInTheDocument();
		expect(disable).toBeEnabled();
	});
});
