import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import PageHeader from '#lib/components/PageHeader.svelte';

describe('PageHeader', () => {
	afterEach(() => cleanup());

	it('renders title, description and back link in the shared hero', () => {
		const { container } = render(PageHeader, {
			title: 'Invoices',
			description: 'Review billing.',
			backHref: '/dashboard',
			backLabel: 'Back to dashboard'
		});

		expect(screen.getByRole('heading', { name: 'Invoices' })).toBeInTheDocument();
		expect(screen.getByText('Review billing.')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: /Back to dashboard/i })).toHaveAttribute('href', '/dashboard');
		expect(container.querySelector('.workflow-hero')).not.toBeNull();
	});

	it('omits the description paragraph when none is given', () => {
		const { container } = render(PageHeader, { title: 'Invoices' });
		expect(container.querySelector('h1 + p')).toBeNull();
	});

	it('renders an actions snippet', async () => {
		const onclick = vi.fn();
		const actions = createRawSnippet(() => ({
			render: () => '<button type="button">Custom control</button>',
			setup: (el) => {
				el.addEventListener('click', onclick);
			}
		}));

		render(PageHeader, { title: 'Invoices', actions });

		await fireEvent.click(screen.getByRole('button', { name: 'Custom control' }));
		expect(onclick).toHaveBeenCalledTimes(1);
	});

	it('renders an actions array as buttons', async () => {
		const onclick = vi.fn();
		render(PageHeader, { title: 'Invoices', actions: [{ label: 'Save', onclick }] });

		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onclick).toHaveBeenCalledTimes(1);
	});
});
