import { dev } from '$app/env';
import { error } from '@sveltejs/kit';

// Dev-only component sample (plan Phase 1). Never served in production builds.
export function load() {
	if (!dev) error(404, 'Not found');
}
