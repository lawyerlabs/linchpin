import type { ComponentProps } from 'svelte';
import type { Kanban } from '@svar-ui/svelte-kanban';

// Test-only handoff between a mocked SVAR Kanban wrapper and the test: the real component and the onmovecard prop.
type MoveEvent = Parameters<NonNullable<ComponentProps<typeof Kanban>['onmovecard']>>[0];

export const kanbanMoveCapture: {
	Inner: unknown;
	onmovecard: ((ev: MoveEvent) => void) | null;
} = { Inner: null, onmovecard: null };
