import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render, screen } from '@testing-library/svelte';
import SkeletonRows from '#lib/components/SkeletonRows.svelte';

describe('SkeletonRows', () => {
	afterEach(() => cleanup());

	it('renders rows x columns skeletons with an accessible busy status', () => {
		const { container } = render(SkeletonRows, { rows: 3, columns: 2 });

		const status = screen.getByRole('status');
		expect(status).toHaveAttribute('aria-busy', 'true');
		expect(status).toHaveTextContent('Loading...');
		expect(container.querySelectorAll('[data-slot="skeleton"]')).toHaveLength(6);
	});

	it('defaults to five single-column rows', () => {
		const { container } = render(SkeletonRows);
		expect(container.querySelectorAll('[data-slot="skeleton"]')).toHaveLength(5);
	});
});
