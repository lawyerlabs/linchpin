import { dev } from '$app/env';
import { error } from '@sveltejs/kit';

// Dev-only SVAR widget sample (plan Phase 2). Never served in production builds.
export function load() {
	if (!dev) error(404, 'Not found');
}
