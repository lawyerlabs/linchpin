import { redirect } from '@sveltejs/kit';
import { browser } from '$app/env';
import { PUBLIC_LANDING_PAGE } from '$app/env/public';
import { api } from '#lib/api.ts';

// The landing page markets the hosted service and links to it. A firm's own server sets PUBLIC_LANDING_PAGE=false,
// so its address opens the app instead: sign-in (where the first person creates the owner account), or the dashboard
// for staff already signed in. Sign-in state lives in the browser, so the server always sends visitors to sign-in.
export function load() {
	if (PUBLIC_LANDING_PAGE !== 'false') return;
	redirect(307, browser && api.isAuthenticated ? '/dashboard' : '/login');
}
