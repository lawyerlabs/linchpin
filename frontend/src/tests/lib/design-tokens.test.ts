import { existsSync, readdirSync, readFileSync } from 'fs';
import { join, resolve } from 'path';
import { describe, expect, it } from 'vitest';

// Guardrails for the UI transition (docs/plans/2026-12-01-ui-transition-plan.md): colours and
// sizes in the new UI layer come from design tokens, and SVAR widgets keep no Willow default colour.

const root = process.cwd();
const read = (relativePath: string) => readFileSync(resolve(root, relativePath), 'utf-8');

const RAW_COLOUR = /#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?|oklch|oklab|lab|lch)\(|\b(?:white|black)\b/i;

type Block = { selector: string; body: string };

function blocks(css: string): Block[] {
	const withoutComments = css.replace(/\/\*[\s\S]*?\*\//g, '');
	return [...withoutComments.matchAll(/([^{}]+)\{([^{}]*)\}/g)].map((m) => ({
		// Drop at-rule statements (@import, @source ...;) that precede the selector.
		selector: m[1].split(';').pop()!.trim().replace(/\s+/g, ' '),
		body: m[2]
	}));
}

function declarations(body: string): [string, string][] {
	return [...body.matchAll(/(--[a-z0-9-]+)\s*:\s*([^;]+)/gi)].map((m) => [m[1], m[2].trim()]);
}

describe('LegalX token block', () => {
	it('defines each raw colour once; every other role aliases a base token', () => {
		const rootBlock = blocks(read('src/tailwind.css')).find((b) => b.selector === ':root');
		expect(rootBlock).toBeDefined();
		const raw = declarations(rootBlock!.body).filter(([, value]) => RAW_COLOUR.test(value));
		const byValue = new Map<string, string[]>();
		for (const [name, value] of raw) byValue.set(value.toLowerCase(), [...(byValue.get(value.toLowerCase()) ?? []), name]);
		const duplicates = [...byValue.entries()].filter(([, names]) => names.length > 1);
		// White is shared by two independent roles: the page background and text on coloured fills.
		expect(duplicates).toEqual([['#ffffff', ['--background', '--primary-foreground']]]);
	});
});

describe('SVAR theme', () => {
	// SvarRoot's theme wrapper, and the wrapper SVAR portals popups into at <body> level.
	const THEME_SCOPE = ':is(.svar-root .wx-willow-theme, body > .wx-willow-theme)';
	const ROOT_SCOPE = ':is(.svar-root, body > .wx-willow-theme)';
	const ourSelector = (scope: string) =>
		scope.includes('.wx-willow-theme') ? scope.replace('.wx-willow-theme', THEME_SCOPE) : `${ROOT_SCOPE} ${scope}`;
	const themeFiles = ['src/lib/styles/svar-theme.css', 'src/lib/styles/svar-icons.css'];

	it.each(themeFiles)('%s uses tokens only: no raw colours or length literals', (file) => {
		const css = read(file).replace(/\/\*[\s\S]*?\*\//g, '');
		const offending = css
			.split('\n')
			.filter((line) => RAW_COLOUR.test(line) || /(?<![\w.-])(?!1px|2px)\d*\.?\d+(px|rem|em)\b/.test(line));
		// 1px/2px are border and outline widths; 1em sizes an icon to its text.
		expect(offending.filter((line) => !/\b1em\b/.test(line))).toEqual([]);
	});

	it('overrides every raw colour that an installed SVAR widget sets for the Willow theme', () => {
		const themeBlocks = blocks(read('src/lib/styles/svar-theme.css'));
		const declared = (selector: string) =>
			new Set(themeBlocks.filter((b) => b.selector === selector).flatMap((b) => declarations(b.body).map(([n]) => n)));

		const svar = resolve(root, 'node_modules/@svar-ui');
		const missing: string[] = [];
		const walk = (dir: string) => {
			for (const entry of readdirSync(dir, { withFileTypes: true })) {
				const path = join(dir, entry.name);
				if (entry.isDirectory()) {
					if (entry.name !== 'node_modules') walk(path);
					continue;
				}
				if (!/\.(svelte|css)$/.test(entry.name)) continue;
				const source = readFileSync(path, 'utf-8');
				const css = entry.name.endsWith('.svelte') ? (source.match(/<style[^>]*>([\s\S]*?)<\/style>/)?.[1] ?? '') : source;
				for (const block of blocks(css)) {
					// Only the light Willow theme and unthemed component scopes apply to this app.
					if (/dark|material|print|bw-theme/.test(block.selector)) continue;
					const rawVars = declarations(block.body).filter(([n, v]) => n.startsWith('--wx-') && RAW_COLOUR.test(v));
					if (rawVars.length === 0) continue;
					const scope = block.selector.replace(/:global\(([^)]*)\)/g, '$1');
					const ours = declared(ourSelector(scope));
					for (const [name] of rawVars) {
						if (!ours.has(name)) missing.push(`${scope} { ${name} }  (${path.slice(svar.length + 1)})`);
					}
				}
			}
		};
		for (const pkg of readdirSync(svar)) {
			for (const dir of ['dist', 'src']) {
				const path = join(svar, pkg, dir);
				if (pkg.startsWith('svelte-') && existsSync(path)) walk(path);
			}
		}
		expect([...new Set(missing)].sort()).toEqual([]);
	});
});
