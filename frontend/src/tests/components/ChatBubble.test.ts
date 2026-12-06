import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { goto } from '$app/navigation';
import { HttpError, StreamError } from '#lib/errors.ts';

const mockApi = vi.hoisted(() => ({
	search: vi.fn(), getTenant: vi.fn(), listChatHistory: vi.fn(), getChatHistory: vi.fn(), deleteChatHistory: vi.fn(),
	streamAIChat: vi.fn()
}));

vi.mock('#lib/api.ts', () => ({ api: mockApi }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => ({
	page: { url: new URL('http://localhost/matters?tenant=tenant-1') }
}));

import ChatBubble from '#lib/components/ChatBubble.svelte';

const matter = { id: 'matter', name: 'Matter Assistant', description: 'Help with matters and tasks', starters: ['Find open tasks'], enabled: true, available: true };
const guide = { ...matter, id: 'guide', name: 'Workspace Guide' };
const feedback = { ...matter, id: 'feedback', name: 'Product Feedback' };

beforeEach(() => {
	mockApi.getTenant.mockResolvedValue({ chat_agents: [matter, guide, feedback] });
});
afterEach(cleanup);

type StreamOptions = { onDelta: (text: string) => void; signal: AbortSignal };

/** Resolves streamAIChat with `reply`, streaming its text first. */
function replyWith(reply: Record<string, unknown> & { text: string }) {
	mockApi.streamAIChat.mockImplementation(async (_t: string, _b: unknown, opts: StreamOptions) => {
		opts.onDelta(reply.text);
		return reply;
	});
}

async function openAndSend(message: string) {
	render(ChatBubble);
	await fireEvent.click(screen.getByRole('button', { name: 'AI Assistant' }));
	await waitFor(() => expect(screen.getByRole('textbox')).toBeEnabled());
	await fireEvent.input(await screen.findByRole('textbox'), { target: { value: message } });
	await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
}

describe('ChatBubble streaming', () => {
	beforeEach(() => {
		vi.clearAllMocks();
		localStorage.clear();
	});
	afterEach(cleanup);

	it('renders the reply as it streams and re-enables input when done', async () => {
		let opts!: StreamOptions;
		let finish!: (reply: unknown) => void;
		mockApi.streamAIChat.mockImplementation((_t: string, _b: unknown, o: StreamOptions) => {
			opts = o;
			return new Promise((resolve) => (finish = resolve));
		});

		await openAndSend('how many open tasks?');

		expect(mockApi.streamAIChat).toHaveBeenCalledWith(
			'tenant-1',
			{ agent: 'matter', message: 'how many open tasks?', history: [], page_context: 'matters' },
			expect.objectContaining({ signal: expect.any(AbortSignal) })
		);
		const log = screen.getByRole('log', { name: 'Chat messages' });
		expect(log).toHaveAttribute('aria-busy', 'true');
		expect(screen.getByRole('textbox')).toBeDisabled();
		expect(screen.getByRole('button', { name: 'Stop reply' })).toBeInTheDocument();

		opts.onDelta('You have ');
		expect(await screen.findByText('You have')).toBeInTheDocument();
		opts.onDelta('3 tasks.');
		expect(await screen.findByText('You have 3 tasks.')).toBeInTheDocument();

		finish({ text: 'You have 3 tasks.' });
		expect(await screen.findByRole('button', { name: 'Send' })).toBeInTheDocument();
		expect(screen.getByRole('textbox')).toBeEnabled();
		expect(log).toHaveAttribute('aria-busy', 'false');
		expect(screen.getByText('You have 3 tasks.')).toBeInTheDocument();
	});

	it('uses the final reply text over the streamed text', async () => {
		mockApi.streamAIChat.mockImplementation(async (_t: string, _b: unknown, o: StreamOptions) => {
			o.onDelta('Let me check. ');
			o.onDelta('Done.');
			return { text: 'Done.' };
		});

		await openAndSend('check');

		expect(await screen.findByText('Done.')).toBeInTheDocument();
		expect(screen.queryByText(/Let me check/)).toBeNull();
	});

	it('stops an in-flight reply, keeps the partial text and re-enables input', async () => {
		let signal!: AbortSignal;
		mockApi.streamAIChat.mockImplementation((_t: string, _b: unknown, o: StreamOptions) => {
			signal = o.signal;
			o.onDelta('Partial answer');
			return new Promise((_resolve, reject) => {
				o.signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
			});
		});

		await openAndSend('long question');
		await screen.findByText('Partial answer');
		await fireEvent.click(screen.getByRole('button', { name: 'Stop reply' }));

		expect(signal.aborted).toBe(true);
		expect(await screen.findByText('Stopped.')).toBeInTheDocument();
		expect(screen.getByText('Partial answer')).toBeInTheDocument();
		expect(screen.getByRole('textbox')).toBeEnabled();
		expect(screen.queryByRole('button', { name: 'Stop reply' })).toBeNull();
	});

	it.each([
		[new HttpError('AI agent not configured', 501), 'The AI assistant is not set up on this server.'],
		[new HttpError('forbidden', 403), "You don't have permission to use the AI assistant in this workspace."],
		[
			new HttpError('invalid chat request: history exceeds 20 messages', 400),
			'The assistant could not accept this request: invalid chat request: history exceeds 20 messages'
		],
		[new HttpError('request body too large', 413), 'This conversation is too long to send.'],
		[new HttpError('agent error', 500), 'The assistant could not answer right now.'],
		[new StreamError('The assistant took too long to answer. Try a narrower request.'), 'The assistant took too long to answer.'],
		[new TypeError('Failed to fetch'), 'Could not reach the server.']
	])('explains %s', async (err, expected) => {
		mockApi.streamAIChat.mockRejectedValue(err);

		await openAndSend('hi');

		expect(await screen.findByText(new RegExp(expected.replace(/[.?]/g, '\\$&')))).toBeInTheDocument();
		expect(screen.queryByText('Sorry, something went wrong.')).toBeNull();
		expect(screen.getByRole('textbox')).toBeEnabled();
	});

	it('does not send failed replies back as history', async () => {
		mockApi.streamAIChat.mockRejectedValueOnce(new HttpError('agent error', 500));
		await openAndSend('first');
		await screen.findByText(/could not answer right now/);

		replyWith({ text: 'ok' });
		await fireEvent.input(await screen.findByRole('textbox'), { target: { value: 'second' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));

		await waitFor(() => expect(mockApi.streamAIChat).toHaveBeenCalledTimes(2));
		expect(mockApi.streamAIChat.mock.calls[1][1].history).toEqual([{ role: 'user', content: 'first' }]);
	});

	it.each([
		['/matters', '/matters?tenant=tenant-1'],
		['/matters?status=open', '/matters?status=open&tenant=tenant-1'],
		['/tasks?tenant=someone-else', '/tasks?tenant=tenant-1']
	])('navigates to %s keeping the current tenant', async (path, expected) => {
		replyWith({ text: 'Opening it.', navigate: { path, label: 'Go' } });

		await openAndSend('open it');

		await waitFor(() => expect(goto).toHaveBeenCalledWith(expected));
	});

	it.each(['https://evil.example/x', '//evil.example/x', 'matters', '/\\evil.example'])(
		'ignores navigation to %s',
		async (path) => {
			replyWith({ text: 'Opening it.', navigate: { path, label: 'Go' } });

			await openAndSend('open it');

			await screen.findByText('Opening it.');
			expect(goto).not.toHaveBeenCalled();
		}
	);
});

it('retries a failed question without adding a duplicate user turn', async () => {
	mockApi.streamAIChat.mockRejectedValueOnce(new TypeError('Failed to fetch'));
	await openAndSend('Show open tasks');
	const retry = await screen.findByRole('button', { name: 'Retry' });

	mockApi.streamAIChat.mockResolvedValueOnce({ text: 'No open tasks.' });
	await fireEvent.click(retry);

	expect(await screen.findByText('No open tasks.')).toBeInTheDocument();
	expect(screen.getAllByText('Show open tasks')).toHaveLength(1);
	expect(mockApi.streamAIChat).toHaveBeenLastCalledWith(
		'tenant-1',
		expect.objectContaining({ message: 'Show open tasks', history: [] }),
		expect.anything()
	);
});

it('aborts an in-flight reply when the workspace-keyed component is replaced', async () => {
	let stream!: StreamOptions;
	let finish!: (reply: { text: string; navigate: { path: string } }) => void;
	mockApi.streamAIChat.mockImplementationOnce((_tenant, _body, options: StreamOptions) => {
		stream = options;
		return new Promise((resolve) => { finish = resolve; });
	});
	const { unmount } = render(ChatBubble, { props: { open: true } });
	await waitFor(() => expect(screen.getByRole('textbox')).toBeEnabled());
	await fireEvent.input(await screen.findByRole('textbox'), { target: { value: 'Prior workspace question' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
	const navigationCount = vi.mocked(goto).mock.calls.length;

	unmount();
	expect(stream.signal.aborted).toBe(true);
	render(ChatBubble, { props: { open: true } });
	stream.onDelta('Old reply');
	finish({ text: 'Old reply', navigate: { path: '/matters' } });
	await Promise.resolve();

	expect(screen.queryByText('Old reply')).not.toBeInTheDocument();
	expect(screen.queryByText('Prior workspace question')).not.toBeInTheDocument();
	expect(goto).toHaveBeenCalledTimes(navigationCount);
});

it('searches a larger roster and restores a conversation with its original agent', async () => {
	mockApi.getTenant.mockResolvedValue({ chat_agents: [
		matter,
		...Array.from({ length: 6 }, (_, i) => ({ ...guide, id: 'other-' + i, name: 'Agent ' + i })),
		guide,
		{ ...feedback, enabled: false }
	] });
	replyWith({ text: 'Matter reply' });
	await openAndSend('Question about matters');
	await screen.findByText('Matter reply');

	await fireEvent.click(screen.getByRole('button', { name: 'Choose an agent' }));
	await fireEvent.input(await screen.findByRole('searchbox'), { target: { value: 'Workspace Guide' } });
	expect(screen.queryByRole('button', { name: 'Product Feedback' })).toBeNull();
	await fireEvent.click(await screen.findByRole('button', { name: 'Workspace Guide' }));
	expect(screen.queryByText('Matter reply')).toBeNull();

	await fireEvent.click(screen.getByRole('button', { name: 'Chat history' }));
	await fireEvent.click(await screen.findByRole('button', { name: /^Question about matters/ }));
	expect(await screen.findByText('Matter reply')).toBeInTheDocument();
	expect(screen.getByRole('button', { name: 'Choose an agent' })).toHaveTextContent('Matter Assistant');
});

it('hands off feedback without chat context and retries the reviewed payload', async () => {
	replyWith({ text: 'Workspace answer' });
	await openAndSend('Private workspace question');
	await screen.findByText('Workspace answer');
	await fireEvent.click(screen.getByRole('button', { name: 'Draft feedback' }));
	expect(screen.queryByText('Private workspace question')).toBeNull();

	replyWith({ text: 'Review your draft', feedback_preview: 'A control is hard to find.', feedback_id: 'a91023d6-ecc8-4a2a-af6f-9866f0f6392e', feedback_reply_address: 'person@example.test' });
	await fireEvent.input(screen.getByRole('textbox'), { target: { value: 'Issue with navigation' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
	const preview = await screen.findByRole('textbox', { name: 'Feedback text' });
	expect(screen.getByRole('checkbox', { name: 'Include person@example.test for a reply' })).not.toBeChecked();
	expect(mockApi.streamAIChat).toHaveBeenLastCalledWith('tenant-1', expect.objectContaining({
		agent: 'feedback', history: [], page_context: undefined
	}), expect.anything());
	expect(mockApi.streamAIChat.mock.calls.filter(([, body]) => body.send_feedback)).toHaveLength(0);

	await fireEvent.input(preview, { target: { value: 'Reviewed feedback text' } });
	mockApi.streamAIChat.mockRejectedValueOnce(new Error('network error'));
	await fireEvent.click(screen.getByRole('button', { name: 'Send feedback' }));
	await screen.findByRole('alert');
	const originalSend = mockApi.streamAIChat.mock.lastCall?.[1];
	expect(originalSend).toMatchObject({
		message: 'Reviewed feedback text', send_feedback: true, feedback_id: expect.any(String), feedback_reply: false
	});
	mockApi.streamAIChat.mockResolvedValueOnce({ text: 'Feedback sent.' });
	await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
	expect(await screen.findByText('Feedback sent.')).toBeInTheDocument();
	expect(mockApi.streamAIChat.mock.lastCall?.[1]).toEqual(originalSend);
});

it('restores private history after remount and deletes the selected conversation', async () => {
	mockApi.getTenant.mockResolvedValue({ chat_agents: [guide], chat_retention_days: 30 });
	const saved = { id: 'saved-thread', agent: 'guide', updated_at: '2026-12-04T08:00:00Z', title: 'A previous question' };
	mockApi.listChatHistory.mockResolvedValue([saved]);
	mockApi.getChatHistory.mockResolvedValue([
		{ role: 'user', content: saved.title }, { role: 'assistant', content: 'A previous answer' }
	]);
	mockApi.deleteChatHistory.mockResolvedValue({ success: true });
	render(ChatBubble, { props: { open: true } });
	await screen.findByRole('heading', { name: 'Workspace Guide' });
	await fireEvent.click(screen.getByRole('button', { name: 'Chat history' }));
	await fireEvent.click(await screen.findByRole('button', { name: /^A previous question/ }));
	expect(await screen.findByText('A previous answer')).toBeInTheDocument();
	expect(mockApi.getChatHistory).toHaveBeenCalledWith('tenant-1', saved.id);
	replyWith({ text: 'A second answer', conversation_id: saved.id });
	await fireEvent.input(screen.getByRole('textbox'), { target: { value: 'Follow up' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
	await screen.findByText('A second answer');
	expect(mockApi.streamAIChat.mock.lastCall?.[1]).toMatchObject({ save_conversation: true, conversation_id: saved.id });
	await fireEvent.click(screen.getByRole('button', { name: 'Chat history' }));
	const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true);
	try {
		const remove = await screen.findByRole('button', { name: /^Delete conversation/ });
		await fireEvent.click(remove);
		expect(mockApi.deleteChatHistory).not.toHaveBeenCalled();
		await fireEvent.click(remove);
		await waitFor(() => expect(mockApi.deleteChatHistory).toHaveBeenCalledWith('tenant-1', saved.id));
		expect(screen.queryByText('A previous answer')).toBeNull();
	} finally { confirm.mockRestore(); }
});

it('toggles with Ctrl/⌘ J but not while typing in a field outside the panel', async () => {
	render(ChatBubble);
	const strip = screen.getByRole('button', { name: 'AI Assistant' });
	expect(strip).toHaveAttribute('aria-expanded', 'false');

	await fireEvent.keyDown(window, { key: 'j', ctrlKey: true });
	expect(strip).toHaveAttribute('aria-expanded', 'true');
	await waitFor(() => expect(screen.getByRole('textbox')).toBeEnabled());

	// Typing inside the panel still toggles.
	await fireEvent.keyDown(screen.getByRole('textbox'), { key: 'j', metaKey: true });
	expect(strip).toHaveAttribute('aria-expanded', 'false');

	const outside = document.createElement('input');
	document.body.append(outside);
	await fireEvent.keyDown(outside, { key: 'j', ctrlKey: true });
	expect(strip).toHaveAttribute('aria-expanded', 'false');
	outside.remove();
});

it('shows the page it reads, suggests for that page, and stops sharing it on request', async () => {
	replyWith({ text: 'ok' });
	render(ChatBubble, { props: { open: true } });
	expect(await screen.findByText('Reading: Matters')).toBeInTheDocument();
	const group = screen.getByRole('group', { name: 'Suggested for this page' });
	await fireEvent.click(within(group).getAllByRole('button')[0]);
	expect(screen.getByRole('textbox')).not.toHaveValue('');
	expect(screen.getByRole('textbox')).toHaveAttribute('placeholder', 'Ask about Matters…');

	await fireEvent.click(screen.getByRole('button', { name: 'Stop sharing this page with the assistant' }));
	expect(screen.queryByText('Reading: Matters')).toBeNull();
	// Falls back to the agent's own starters.
	expect(screen.getByRole('button', { name: 'Find open tasks' })).toBeInTheDocument();
	await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
	await waitFor(() => expect(mockApi.streamAIChat.mock.lastCall?.[1]).toMatchObject({ page_context: undefined }));

	await fireEvent.click(screen.getByRole('button', { name: 'New chat' }));
	expect(await screen.findByText('Reading: Matters')).toBeInTheDocument();
});

it('formats assistant replies as sanitized markdown and leaves user text as typed', async () => {
	replyWith({ text: '**2 overdue** <img src=x onerror="alert(1)">' });
	await openAndSend('**literal**');
	expect((await screen.findByText('2 overdue')).tagName).toBe('STRONG');
	expect(screen.getByText('**literal**')).toBeInTheDocument();
	expect(document.querySelector('#chat-panel img')).toBeNull();
});

it('attaches records from search, sends them once, and clears the chips', async () => {
	Element.prototype.scrollIntoView ??= () => {};
	mockApi.search.mockResolvedValue({
		matters: [{ id: 'mat-1', name: 'Lease review', client_name: 'Acme', contact_id: 'c-1' }],
		contacts: [], tasks: []
	});
	replyWith({ text: 'ok' });
	render(ChatBubble, { props: { open: true } });
	await waitFor(() => expect(screen.getByRole('textbox')).toBeEnabled());

	await fireEvent.click(screen.getByRole('button', { name: 'Attach a record' }));
	await fireEvent.input(await screen.findByPlaceholderText('Search records…'), { target: { value: 'Lease' } });
	await waitFor(() => expect(mockApi.search).toHaveBeenCalledWith('tenant-1', 'Lease'));
	await fireEvent.click(await screen.findByText('Lease review'));
	const chips = screen.getByRole('list', { name: 'Attached records' });
	expect(within(chips).getByText('Lease review')).toBeInTheDocument();

	await fireEvent.input(screen.getByRole('textbox'), { target: { value: 'Draft a reminder' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
	await waitFor(() => expect(mockApi.streamAIChat.mock.lastCall?.[1]).toMatchObject({
		attachments: [{ type: 'matter', id: 'mat-1', label: 'Lease review' }]
	}));
	await screen.findByText('ok');
	expect(screen.queryByRole('button', { name: 'Remove Lease review' })).toBeNull();

	const sent = mockApi.streamAIChat.mock.calls.length;
	await fireEvent.input(screen.getByRole('textbox'), { target: { value: 'Next' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
	await waitFor(() => expect(mockApi.streamAIChat).toHaveBeenCalledTimes(sent + 1));
	const followUp = mockApi.streamAIChat.mock.lastCall?.[1];
	expect(followUp.attachments).toBeUndefined();
	// The earlier turn keeps its record reference for follow-ups.
	expect(followUp.history[0]).toMatchObject({ role: 'user', attachments: [{ type: 'matter', id: 'mat-1' }] });
});

it('trims long record labels to the server limit by code point', async () => {
	Element.prototype.scrollIntoView ??= () => {};
	const long = '😀'.repeat(250);
	mockApi.search.mockResolvedValue({ matters: [{ id: 'mat-2', name: long, client_name: 'Acme', contact_id: 'c-1' }], contacts: [], tasks: [] });
	replyWith({ text: 'ok' });
	render(ChatBubble, { props: { open: true } });
	await waitFor(() => expect(screen.getByRole('textbox')).toBeEnabled());
	await fireEvent.click(screen.getByRole('button', { name: 'Attach a record' }));
	await fireEvent.input(await screen.findByPlaceholderText('Search records…'), { target: { value: 'Lease' } });
	await fireEvent.click(await screen.findByText('😀'.repeat(200)));
	await fireEvent.input(screen.getByRole('textbox'), { target: { value: 'hi' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
	await waitFor(() => expect(Array.from(mockApi.streamAIChat.mock.lastCall?.[1].attachments[0].label as string)).toHaveLength(200));
});

it('offers / commands, filters them, runs one by keyboard, and closes on Escape without clearing', async () => {
	render(ChatBubble, { props: { open: true } });
	const box = await screen.findByRole('textbox');
	await waitFor(() => expect(box).toBeEnabled());

	await fireEvent.input(box, { target: { value: '/' } });
	const list = screen.getByRole('listbox', { name: 'Commands' });
	expect(within(list).getAllByRole('option')).toHaveLength(2);

	const sent = mockApi.streamAIChat.mock.calls.length;
	await fireEvent.input(box, { target: { value: '/n' } });
	expect(within(screen.getByRole('listbox', { name: 'Commands' })).getAllByRole('option')).toHaveLength(1);
	await fireEvent.keyDown(box, { key: 'Enter' });
	expect(screen.queryByRole('listbox', { name: 'Commands' })).toBeNull();
	expect(box).toHaveValue('');
	expect(mockApi.streamAIChat).toHaveBeenCalledTimes(sent);

	await fireEvent.input(box, { target: { value: '/' } });
	await fireEvent.keyDown(box, { key: 'ArrowDown' });
	expect(box).toHaveAttribute('aria-activedescendant', 'chat-command-1');
	await fireEvent.keyDown(box, { key: 'Escape' });
	expect(screen.queryByRole('listbox', { name: 'Commands' })).toBeNull();
	expect(box).toHaveValue('/');
	expect(screen.getByRole('button', { name: 'AI Assistant' })).toHaveAttribute('aria-expanded', 'true');
});

it('runs an exact command typed then sent with the button, and runs options on click', async () => {
	render(ChatBubble, { props: { open: true } });
	const box = await screen.findByRole('textbox');
	await waitFor(() => expect(box).toBeEnabled());
	const sent = mockApi.streamAIChat.mock.calls.length;
	await fireEvent.input(box, { target: { value: '/new' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
	expect(mockApi.streamAIChat).toHaveBeenCalledTimes(sent);

	await fireEvent.input(box, { target: { value: '/' } });
	await fireEvent.click(screen.getByRole('option', { name: /\/new/ }));
	expect(mockApi.streamAIChat).toHaveBeenCalledTimes(sent);
});

it('hides /feedback when the feedback agent is off', async () => {
	mockApi.getTenant.mockResolvedValue({ chat_agents: [matter, { ...feedback, enabled: false }] });
	render(ChatBubble, { props: { open: true } });
	const box = await screen.findByRole('textbox');
	await waitFor(() => expect(box).toBeEnabled());
	await fireEvent.input(box, { target: { value: '/' } });
	expect(screen.queryByRole('option', { name: /\/feedback/ })).toBeNull();
	expect(screen.getByRole('option', { name: /\/new/ })).toBeInTheDocument();
});
