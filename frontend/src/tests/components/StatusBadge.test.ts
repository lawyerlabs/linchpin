import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render, screen } from '@testing-library/svelte';
import StatusBadge, { type StatusConfig } from '#lib/components/StatusBadge.svelte';

const statusConfig: Record<string, StatusConfig> = {
	PAID: { variant: 'success', label: 'Paid' },
	OVERDUE: { variant: 'destructive', label: 'Overdue' }
};

describe('StatusBadge', () => {
	afterEach(() => {
		cleanup();
	});

	it('renders the configured label as a shadcn badge with the status variant', () => {
		render(StatusBadge, { status: 'PAID', config: statusConfig });

		const badge = screen.getByText('Paid');
		expect(badge).toHaveAttribute('data-slot', 'badge');
		expect(badge).toHaveClass('text-success');
	});

	it('uses the destructive variant for overdue', () => {
		render(StatusBadge, { status: 'OVERDUE', config: statusConfig });

		expect(screen.getByText('Overdue')).toHaveClass('text-destructive');
	});

	it('falls back to the raw status with the secondary variant when no config is available', () => {
		render(StatusBadge, { status: 'ARCHIVED', config: statusConfig });

		const badge = screen.getByText('ARCHIVED');
		expect(badge).toHaveAttribute('data-slot', 'badge');
		expect(badge).toHaveClass('bg-secondary');
	});
});
