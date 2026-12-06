import { defineEnvVars } from '@sveltejs/kit/env';

export const variables = defineEnvVars({
	PUBLIC_DEMO_MODE: { public: true, schema: (input) => input },
	PUBLIC_API_URL: { public: true, schema: (input) => input },
	// "false" on self-hosted servers: the root address opens the app instead of the public landing page.
	PUBLIC_LANDING_PAGE: { public: true, schema: (input) => input },
	// Operator's DigitalOcean affiliate sign-up link, shown with a commission note on the AI provider screen. Unset hides it.
	PUBLIC_DO_AFFILIATE_URL: { public: true, schema: (input) => input }
});
