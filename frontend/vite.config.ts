import adapter from '@sveltejs/adapter-node';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';
import { fileURLToPath } from 'node:url';

const libDir = fileURLToPath(new URL('./src/lib', import.meta.url));

export default defineConfig({
	plugins: [
		tailwindcss(),
		sveltekit({ preprocess: vitePreprocess(), adapter: adapter() })
	],
	// ee/finance/frontend is linked in from outside this package; resolve its deps from here.
	resolve: {
		alias: [{ find: /^#lib\/(.*)$/, replacement: `${libDir}/$1` }],
		dedupe: ['decimal.js']
	}
});
