import { defineConfig, devices } from '@playwright/test';

// Isolated capture config for frontend/e2e/demo/capture-showcase.spec.ts.
// Deliberately has NO auth-setup dependency: that project logs in the shared demo users,
// and the capture runs against a throwaway API + Postgres with its own tenant and user.
// See frontend/scripts/capture-showcase.md. Do not add auth-setup or shared-stack projects here.
const baseURL = process.env.BASE_URL || 'http://127.0.0.1:5184';

export default defineConfig({
	testDir: './e2e/demo',
	testMatch: 'capture-showcase.spec.ts',
	fullyParallel: false,
	workers: 1,
	retries: 0,
	timeout: 240000,
	reporter: [['list']],
	use: {
		baseURL,
		actionTimeout: 15000,
		navigationTimeout: 30000,
		trace: 'off',
		screenshot: 'off',
		video: 'off'
	},
	projects: [
		{
			name: 'showcase-chromium',
			use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 900 }, storageState: { cookies: [], origins: [] } }
		}
	]
});
