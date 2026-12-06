import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { goto } from '$app/navigation';
import { HttpError, StreamError } from '#lib/errors.ts';

const mockApi = vi.hoisted(() => ({
	getTenant: vi.fn(), streamAIChat: vi.fn()
}));

vi.mock('#lib/api.ts', () => ({ api: mockApi }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => ({
	page: { url: new URL('http://localhost/matters?tenant=tenant-1') }
}));

import ChatBubble from '#lib/components/ChatBubble.svelte';

const guide = { id: 'guide', name: 'Workspace Guide', description: 'Find your way around', starters: ['How do I invite a team member?'], enabled: true, available: true };
const matter = { ...guide, id: 'matter', name: 'Matter Assistant' };

beforeEach(() => {
	mockApi.getTenant.mockResolvedValue({ chat_agents: [matter, guide] });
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
			{ agent: 'guide', message: 'how many open tasks?', history: [], page_context: 'matters' },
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

it('shows the page it reads, offers Guide starters, and stops sharing the page on request', async () => {
	replyWith({ text: 'ok' });
	render(ChatBubble, { props: { open: true } });
	expect(await screen.findByText('Reading: Matters')).toBeInTheDocument();
	await fireEvent.click(screen.getByRole('button', { name: 'How do I invite a team member?' }));
	expect(screen.getByRole('textbox')).toHaveValue('How do I invite a team member?');
	expect(screen.getByRole('textbox')).toHaveAttribute('placeholder', 'Ask about Matters…');

	await fireEvent.click(screen.getByRole('button', { name: 'Stop sharing this page with the assistant' }));
	expect(screen.queryByText('Reading: Matters')).toBeNull();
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

it('talks only to the Guide and offers no module chat controls', async () => {
	replyWith({ text: 'ok' });
	await openAndSend('hello');
	await screen.findByText('ok');
	expect(mockApi.streamAIChat.mock.lastCall?.[1]).toEqual({ agent: 'guide', message: 'hello', history: [], page_context: 'matters' });
	for (const name of ['Chat history', 'Choose an agent', 'Attach a record', 'Draft feedback']) {
		expect(screen.queryByRole('button', { name })).toBeNull();
	}
});

it('shows the no-agents state when the Guide is disabled', async () => {
	mockApi.getTenant.mockResolvedValue({ chat_agents: [matter, { ...guide, enabled: false }] });
	render(ChatBubble, { props: { open: true } });
	expect(await screen.findByText('There are no chat agents available in this workspace.')).toBeInTheDocument();
	expect(screen.getByRole('textbox')).toBeDisabled();
});
