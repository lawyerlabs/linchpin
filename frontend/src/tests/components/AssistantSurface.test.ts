import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { HttpError } from '#lib/errors.ts';
import { goto } from '$app/navigation';
import { get } from 'svelte/store';
import { writableModules } from '#lib/stores/moduleWrite.ts';
import { journalProposalHandoff } from '#lib/stores/journalProposal.ts';

const mockApi = vi.hoisted(() => ({
	getTenant: vi.fn(),
	listModules: vi.fn(),
	streamAIChat: vi.fn(),
	streamAssistantChat: vi.fn(),
	listAssistantConversations: vi.fn(),
	getAssistantConversation: vi.fn(),
	deleteAssistantConversation: vi.fn(),
	search: vi.fn()
}));

vi.mock('#lib/api.ts', () => ({ api: mockApi }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
const mockConfirm = vi.hoisted(() => ({ confirmAction: vi.fn() }));
vi.mock('#lib/stores/confirm.svelte.ts', () => mockConfirm);
vi.mock('$app/state', () => ({
	page: { url: new URL('http://localhost/matters?tenant=tenant-1') }
}));

import ChatBubble from '#lib/components/ChatBubble.svelte';

const guide = { id: 'guide', name: 'Workspace Guide', description: 'Find your way around', starters: ['How do I invite a team member?'], enabled: true, available: true };
const matter = { id: 'matter', name: 'Matter Assistant', description: 'Works on matters', starters: [], enabled: true, available: true };
const feedback = { id: 'feedback', name: 'Product Feedback', description: 'Tell us what to improve', starters: [], enabled: true, available: true };

type StreamOptions = { onDelta: (text: string) => void; signal: AbortSignal };

/** Renders the panel as a user with module access (read, and write unless readOnly). */
async function openModule({ readOnly = false, agents = [matter, feedback, guide], financeSharing = false } = {}) {
	mockApi.getTenant.mockResolvedValue({ chat_agents: agents, finance_assistant_provider: financeSharing });
	mockApi.listAssistantConversations.mockResolvedValue([]);
	render(ChatBubble, { props: { assistant: { readOnly } } });
	await fireEvent.click(screen.getByRole('button', { name: 'AI Assistant' }));
	await waitFor(() => expect(screen.getByRole('button', { name: 'Choose an agent' })).toBeEnabled());
}

beforeEach(() => {
	vi.clearAllMocks();
	localStorage.clear();
	writableModules.set(new Set());
	journalProposalHandoff.set(null);
});
afterEach(cleanup);

describe('ChatBubble assistant module mount', () => {
	it('keeps the Guide-only panel when the module is absent', async () => {
		mockApi.getTenant.mockResolvedValue({ chat_agents: [guide, matter] });
		render(ChatBubble, { props: { assistant: null } });
		await fireEvent.click(screen.getByRole('button', { name: 'AI Assistant' }));
		await waitFor(() => expect(screen.getByRole('textbox')).toBeEnabled());
		expect(screen.queryByRole('button', { name: 'Choose an agent' })).not.toBeInTheDocument();
		expect(mockApi.listAssistantConversations).not.toHaveBeenCalled();
	});

	it('mounts the module surface with the agent picker and history when enabled', async () => {
		await openModule();
		expect(screen.getByRole('button', { name: 'Chat history' })).toBeInTheDocument();
		expect(mockApi.listAssistantConversations).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('button', { name: 'Chat history' }));
		await waitFor(() => expect(mockApi.listAssistantConversations).toHaveBeenCalledWith('tenant-1'));
		expect(await screen.findByText('No conversations yet.')).toBeInTheDocument();
	});
});

describe('assistant module chat', () => {
	it('sends to the module chat route with the picked agent and saves the conversation', async () => {
		await openModule();
		mockApi.streamAssistantChat.mockImplementation(async (_t: string, _b: unknown, o: StreamOptions) => {
			o.onDelta('Matter found.');
			return { text: 'Matter found.', conversation_id: 'conv-1' };
		});
		await fireEvent.input(screen.getByRole('textbox'), { target: { value: 'find the Smith file' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await screen.findByText('Matter found.');
		expect(mockApi.streamAssistantChat).toHaveBeenCalledWith(
			'tenant-1',
			expect.objectContaining({ agent: 'matter', message: 'find the Smith file', save_conversation: true }),
			expect.objectContaining({ signal: expect.any(AbortSignal) })
		);
		expect(mockApi.streamAIChat).not.toHaveBeenCalled();
	});

	it('opens a saved conversation from history through the module path', async () => {
		mockApi.getTenant.mockResolvedValue({ chat_agents: [matter, guide] });
		mockApi.listAssistantConversations.mockResolvedValue([{ id: 'conv-9', agent: 'matter', title: 'Smith file', updated_at: '2026-01-01T00:00:00Z' }]);
		mockApi.getAssistantConversation.mockResolvedValue([{ role: 'user', content: 'hello there' }, { role: 'assistant', content: 'hi back' }]);
		render(ChatBubble, { props: { assistant: { readOnly: false } } });
		await fireEvent.click(screen.getByRole('button', { name: 'AI Assistant' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Chat history' }));
		await waitFor(() => expect(mockApi.listAssistantConversations).toHaveBeenCalledWith('tenant-1'));
		// jsdom keeps the popover visibility:hidden, so role queries skip its rows; click the row title instead.
		await fireEvent.click(await screen.findByText('Smith file'));
		await waitFor(() => expect(mockApi.getAssistantConversation).toHaveBeenCalledWith('tenant-1', 'conv-9'));
		expect(await screen.findByText('hi back')).toBeInTheDocument();
	});

	it('deletes a saved conversation through the module path after confirmation', async () => {
		mockApi.getTenant.mockResolvedValue({ chat_agents: [matter, guide] });
		mockApi.listAssistantConversations.mockResolvedValue([{ id: 'conv-9', agent: 'matter', title: 'Smith file', updated_at: '2026-01-01T00:00:00Z' }]);
		mockApi.deleteAssistantConversation.mockResolvedValue(undefined);
		mockConfirm.confirmAction.mockResolvedValue(true);
		render(ChatBubble, { props: { assistant: { readOnly: false } } });
		await fireEvent.click(screen.getByRole('button', { name: 'AI Assistant' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Chat history' }));
		await fireEvent.click(await screen.findByRole('button', { name: /Delete conversation: Smith file/ }));
		await waitFor(() => expect(mockApi.deleteAssistantConversation).toHaveBeenCalledWith('tenant-1', 'conv-9'));
		expect(screen.queryByRole('button', { name: 'Smith file' })).not.toBeInTheDocument();
	});

	it('disables sending in read-only mode but keeps history visible', async () => {
		mockApi.getTenant.mockResolvedValue({ chat_agents: [matter, guide] });
		mockApi.listAssistantConversations.mockResolvedValue([]);
		render(ChatBubble, { props: { assistant: { readOnly: true } } });
		await fireEvent.click(screen.getByRole('button', { name: 'AI Assistant' }));
		await fireEvent.input(await screen.findByRole('textbox'), { target: { value: 'anything' } });
		expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled();
		expect(screen.getByRole('button', { name: 'Chat history' })).toBeEnabled();
		expect(mockApi.streamAssistantChat).not.toHaveBeenCalled();
	});

	it('attaches a record through the picker and sends it with the message', async () => {
		await openModule();
		mockApi.search.mockResolvedValue({ matters: [{ id: 'm-1', name: 'Smith v. Jones', client_name: 'Smith' }], tasks: [] });
		mockApi.streamAssistantChat.mockImplementation(async (_t: string, _b: unknown, o: StreamOptions) => {
			o.onDelta('ok');
			return { text: 'ok' };
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Attach a record' }));
		await fireEvent.input(await screen.findByPlaceholderText('Search records…'), { target: { value: 'Smith' } });
		await fireEvent.click(await screen.findByText('Smith v. Jones'));
		await fireEvent.input(screen.getByRole('textbox'), { target: { value: 'summarize' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await waitFor(() => expect(mockApi.streamAssistantChat).toHaveBeenCalled());
		expect(mockApi.streamAssistantChat.mock.calls[0][1].attachments).toEqual([
			{ type: 'matter', id: 'm-1', label: 'Smith v. Jones' }
		]);
	});

	it('replays earlier attachments in the history of the next turn', async () => {
		await openModule();
		mockApi.search.mockResolvedValue({ matters: [{ id: 'm-1', name: 'Smith v. Jones', client_name: 'Smith' }], tasks: [] });
		mockApi.streamAssistantChat.mockImplementation(async (_t: string, _b: unknown, o: StreamOptions) => {
			o.onDelta('ok');
			return { text: 'ok' };
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Attach a record' }));
		await fireEvent.input(await screen.findByPlaceholderText('Search records…'), { target: { value: 'Smith' } });
		await fireEvent.click(await screen.findByText('Smith v. Jones'));
		await fireEvent.input(screen.getByRole('textbox'), { target: { value: 'summarize' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await waitFor(() => expect(mockApi.streamAssistantChat).toHaveBeenCalledTimes(1));
		await screen.findByText('ok');
		await fireEvent.input(screen.getByRole('textbox'), { target: { value: 'and the deadlines?' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await waitFor(() => expect(mockApi.streamAssistantChat).toHaveBeenCalledTimes(2));
		expect(mockApi.streamAssistantChat.mock.calls[1][1].history[0]).toEqual({
			role: 'user',
			content: 'summarize',
			attachments: [{ type: 'matter', id: 'm-1', label: 'Smith v. Jones' }]
		});
	});

	it('shows the 503 feedback error inline and keeps the draft', async () => {
		await openModule();
		mockApi.streamAssistantChat.mockImplementation(async (_t: string, _b: unknown, o: StreamOptions) => {
			o.onDelta('Thanks.');
			return { text: 'Thanks.', feedback_id: 'fb-1', feedback_preview: 'Search is slow.' };
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Choose an agent' }));
		await fireEvent.click(await screen.findByRole('button', { name: /Product Feedback/ }));
		await fireEvent.input(await screen.findByRole('textbox'), { target: { value: 'search is slow' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await screen.findByText('Thanks.');
		mockApi.streamAssistantChat.mockRejectedValueOnce(new HttpError('unavailable', 503));
		await fireEvent.click(await screen.findByRole('button', { name: 'Send feedback' }));
		expect(await screen.findByText('Feedback cannot be sent right now. Try again later.')).toBeInTheDocument();
		expect(screen.getByRole('textbox', { name: 'Feedback text' })).toHaveValue('Search is slow.');
	});
});


describe('assistant Finance mode', () => {
	it('requires workspace consent to display Finance mode', async () => {
		await openModule();
		expect(screen.queryByRole('button', { name: 'Finance mode' })).not.toBeInTheDocument();
	});

	it('excludes finance prompts and replies from all later requests', async () => {
		await openModule({ financeSharing: true });
		mockApi.streamAssistantChat
			.mockResolvedValueOnce({ text: 'Sensitive invoice summary' })
			.mockResolvedValueOnce({ text: 'A separate finance reply' })
			.mockResolvedValueOnce({ text: 'A regular reply' });
		const send = async (text: string, answer: string) => {
			await fireEvent.input(screen.getByRole('textbox', { name: 'Message the assistant' }), { target: { value: text } });
			await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
			await screen.findByText(answer);
		};
		await fireEvent.click(screen.getByRole('button', { name: 'Finance mode' }));
		await send('Sensitive invoice request', 'Sensitive invoice summary');
		await send('Second finance request', 'A separate finance reply');
		await fireEvent.click(screen.getByRole('button', { name: 'Finance mode' }));
		await send('Regular matter question', 'A regular reply');

		const payloads = mockApi.streamAssistantChat.mock.calls.map(([, data]) => data);
		expect(payloads).toEqual([
			expect.objectContaining({ finance_context: true, history: [], save_conversation: false }),
			expect.objectContaining({ finance_context: true, history: [], save_conversation: false }),
			expect.objectContaining({ history: [], save_conversation: true })
		]);
		expect(JSON.stringify(payloads.slice(1))).not.toContain('Sensitive invoice');
	});
});


describe('finance consent changes by another administrator', () => {
	async function propose() {
		writableModules.set(new Set(['finance']));
		await openModule({ financeSharing: true });
		mockApi.listModules.mockResolvedValue(['assistant', 'finance'].map((id) => ({ id, access: { write: true } })));
		mockApi.streamAssistantChat.mockResolvedValueOnce({
			text: 'Review the proposed entry.',
			journal_proposal: { description: 'Private proposal', lines: [] }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Finance mode' }));
		await fireEvent.input(screen.getByRole('textbox'), { target: { value: 'Suggest a journal draft' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await screen.findByText('Private proposal');
		mockApi.getTenant.mockResolvedValue({ chat_agents: [matter], finance_assistant_provider: false });
	}

	it('clears a previously visible proposal after the browser regains focus', async () => {
		await propose();
		await fireEvent(window, new Event('focus'));
		await waitFor(() => expect(screen.queryByText('Private proposal')).not.toBeInTheDocument());
		expect(screen.queryByRole('button', { name: 'Finance mode' })).not.toBeInTheDocument();
	});

	it('rechecks live consent before navigating to the journal even without a focus event', async () => {
		await propose();
		await fireEvent.click(screen.getByRole('button', { name: 'Review in Journal' }));
		await waitFor(() => expect(screen.queryByText('Private proposal')).not.toBeInTheDocument());
		expect(goto).not.toHaveBeenCalled();
		expect(get(journalProposalHandoff)).toBeNull();
	});
});
