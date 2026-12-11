import adapter from '@sveltejs/adapter-node';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';
import { fileURLToPath } from 'node:url';

const libDir = fileURLToPath(new URL('./src/lib', import.meta.url));
const nm = fileURLToPath(new URL('./node_modules', import.meta.url));

export default defineConfig({
	plugins: [
		tailwindcss(),
		sveltekit({ preprocess: vitePreprocess(), adapter: adapter() })
	],
	// ee modules are linked in from outside this package; resolve their deps from here.
	resolve: {
		alias: [
			{ find: /^#lib\/(.*)$/, replacement: `${libDir}/$1` },
			{ find: '@svar-ui/svelte-calendar', replacement: `${nm}/@svar-ui/svelte-calendar` }
		],
		dedupe: ['decimal.js']
	},
	server: { fs: { allow: ['.', '..'] } }
});
