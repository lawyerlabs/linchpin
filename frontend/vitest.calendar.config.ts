import { fileURLToPath } from 'node:url';
import { defineConfig, mergeConfig } from 'vitest/config';
import baseConfig from './vitest.config.ts';

// ee Calendar UI tests only. Vitest concatenates include arrays, so the core src/** glob must be
// overridden after merge. ee files live outside this package, so the #lib alias and svar-ui calendar alias are mapped here.
const libDir = fileURLToPath(new URL('./src/lib', import.meta.url));
const nm = fileURLToPath(new URL('./node_modules', import.meta.url));
const merged = mergeConfig(
	baseConfig,
	defineConfig({
		resolve: {
			alias: [
				{ find: /^#lib\/(.*)$/, replacement: `${libDir}/$1` },
				{ find: '@testing-library/svelte', replacement: `${nm}/@testing-library/svelte` },
				{ find: '@svar-ui/svelte-calendar', replacement: `${nm}/@svar-ui/svelte-calendar` },
				{ find: /^decimal\.js$/, replacement: `${nm}/decimal.js/decimal.mjs` }
			]
		},
		server: { fs: { allow: ['.', '..'] } }
	})
);
export default defineConfig({
	...merged,
	test: { ...merged.test, include: ['../ee/calendar/frontend/**/*.test.ts'] }
});
