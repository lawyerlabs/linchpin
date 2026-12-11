import { fileURLToPath } from 'node:url';
import { configDefaults, defineConfig } from 'vitest/config';
import { svelte } from '@sveltejs/vite-plugin-svelte';

const srcDir = fileURLToPath(new URL('./src', import.meta.url));
const appMocksDir = fileURLToPath(new URL('./src/tests/mocks/app', import.meta.url));

export default defineConfig({
	plugins: [svelte({ configFile: false })],
	test: {
		include: ['src/**/*.{test,spec}.{js,ts}'],
		// src/routes/finance is the ee edition link; its tests run under vitest.finance.config.ts.
		// src/routes/calendar is the ee edition link; its tests run under vitest.calendar.config.ts.
		exclude: [...configDefaults.exclude, 'src/routes/finance/**', 'src/routes/calendar/**'],
		globals: true,
		environment: 'jsdom',
		setupFiles: ['./src/tests/setup.ts'],
		// CI shares a 6-vCPU VM between three runners. One worker per CPU plus 5s timeouts made
		// full-page component tests time out there; local runs keep the defaults.
		...(process.env.CI && { maxWorkers: 2, testTimeout: 20000 }),
		coverage: {
			provider: 'v8',
			reporter: ['text', 'json', 'html'],
			include: ['src/lib/**/*.ts', 'src/routes/**/*.ts'],
			exclude: [
				'node_modules/**',
				'src/tests/**',
				'src/lib/paraglide/**',
				'**/*.d.ts',
				'**/*.config.{js,ts}'
			]
		}
	},
	resolve: {
		conditions: ['browser'],
		alias: {
			'$app/state': appMocksDir + '/state.svelte.ts',
			$app: appMocksDir,
			'/src': srcDir
		}
	}
});
