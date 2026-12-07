import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render } from '@testing-library/svelte';
import ReadOnlyList from '#lib/components/grid/ReadOnlyList.svelte';
import type { Component } from 'svelte';

/** Minimal item shape for the generic T extends { id: string } constraint. */
type Row = { id: string; name: string; email: string };

const rows: Row[] = [
	{ id: '1', name: 'Alice', email: 'alice@example.com' },
	{ id: '2', name: 'Bob',   email: 'bob@example.com' },
];

/** Columns used in the contacts list (simplified to two relevant columns). */
const columns = [
	{ id: 'name',  header: 'Name',  width: 190 },
	{ id: 'email', header: 'Email', width: 210, hideBelow: 'sm' as const },
];

function matchMediaFactory(matchesFor: (query: string) => boolean) {
	return vi.fn().mockImplementation((query: string) => ({
		matches: matchesFor(query),
		media: query,
		onchange: null,
		addListener: vi.fn(),
		removeListener: vi.fn(),
		addEventListener: vi.fn(),
		removeEventListener: vi.fn(),
		dispatchEvent: vi.fn(),
	}));
}

describe('ReadOnlyList – column visibility', () => {
	const originalMatchMedia = window.matchMedia;
	afterEach(() => {
		cleanup();
		window.matchMedia = originalMatchMedia;
	});

	it('renders all columns on wide viewport (matchMedia reports no narrow match)', () => {
		// Default setup.ts mock: matches=false for every query → not below sm → email visible.
		const { container } = render(ReadOnlyList as unknown as Component, {
			label: 'Contacts',
			items: rows,
			columns,
			cell: (() => {}) as never,
		});

		// SVAR Grid sets min-width on the wrapper to gridWidth px.
		// With email visible: gridWidth = 190 + 210 + 18 = 418px.
		const wrapper = container.querySelector('[style*="min-width"]') as HTMLElement | null;
		expect(wrapper).not.toBeNull();
		const minWidth = parseInt(wrapper!.style.minWidth, 10);
		// 418 = name + email + base; 208 = name only + base — just name would be 208.
		expect(minWidth).toBeGreaterThan(300);
	});

	it('excludes hideBelow:sm columns when viewport is below sm (639px)', () => {
		// MediaQuery wraps the query in parens: 'max-width: 639px' → '(max-width: 639px)'.
		window.matchMedia = matchMediaFactory((q) => q === '(max-width: 639px)');

		const { container } = render(ReadOnlyList as unknown as Component, {
			label: 'Contacts narrow',
			items: rows,
			columns,
			cell: (() => {}) as never,
		});

		// gridWidth with only 'name' column: 190 + 18 = 208px.
		const wrapper = container.querySelector('[style*="min-width"]') as HTMLElement | null;
		expect(wrapper).not.toBeNull();
		const minWidth = parseInt(wrapper!.style.minWidth, 10);
		expect(minWidth).toBeLessThan(300);
	});
});
