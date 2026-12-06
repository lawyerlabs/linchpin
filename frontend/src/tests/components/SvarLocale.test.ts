import { render, screen } from '@testing-library/svelte';
import { expect, it } from 'vitest';
import SvarLocaleHarness from './fixtures/SvarLocaleHarness.svelte';

it('shares application locale overrides with a nested SVAR widget', () => {
	render(SvarLocaleHarness);
	expect(screen.getByRole('button', { name: 'Add matter filter' })).toBeInTheDocument();
});
