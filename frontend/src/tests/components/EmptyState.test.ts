import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import Inbox from '@lucide/svelte/icons/inbox';
import EmptyState from '#lib/components/EmptyState.svelte';

describe('EmptyState', () => {
	afterEach(() => cleanup());

	it('renders icon, title, description and a button action', async () => {
		const onclick = vi.fn();
		const { container } = render(EmptyState, {
			icon: Inbox,
			title: 'No invoices yet',
			description: 'Create your first invoice.',
			action: { label: 'New invoice', onclick }
		});

		expect(screen.getByText('No invoices yet')).toBeInTheDocument();
		expect(screen.getByText('Create your first invoice.')).toBeInTheDocument();
		expect(container.querySelector('svg')).toHaveAttribute('aria-hidden', 'true');

		await fireEvent.click(screen.getByRole('button', { name: 'New invoice' }));
		expect(onclick).toHaveBeenCalledTimes(1);
	});

	it('renders a link action and a secondary snippet', () => {
		const secondary = createRawSnippet(() => ({ render: () => '<a href="/help">Learn more</a>' }));
		render(EmptyState, {
			title: 'No contacts',
			action: { label: 'Add contact', href: '/contacts/new' },
			secondary
		});

		expect(screen.getByRole('link', { name: 'Add contact' })).toHaveAttribute('href', '/contacts/new');
		expect(screen.getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', '/help');
	});

	it('renders no action area without action or secondary, and a compact variant without a border', () => {
		const { container } = render(EmptyState, { title: 'Nothing here', compact: true });

		expect(screen.queryByRole('button')).toBeNull();
		expect(container.querySelector('[data-slot="empty-content"]')).toBeNull();
		expect(container.querySelector('[data-slot="empty"]')).toHaveClass('border-0');
	});

	it('exposes no heading role by default', () => {
		render(EmptyState, { title: 'No invoices yet' });
		expect(screen.queryByRole('heading')).toBeNull();
	});

	it('exposes the title as a heading at the given level', () => {
		render(EmptyState, { title: 'No invoices yet', headingLevel: 3 });
		expect(screen.getByRole('heading', { name: 'No invoices yet', level: 3 })).toBeInTheDocument();
	});
});
