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

// Shared WCAG contrast helper (WCAG 2.1 relative luminance).
function relativeLuminance(hex: string): number {
	const h = hex.replace('#', '');
	const [r, g, b] = [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16) / 255);
	const lin = (c: number) => (c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4));
	return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}
function contrastRatio(a: string, b: string): number {
	const l1 = relativeLuminance(a), l2 = relativeLuminance(b);
	return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
}

describe('Linchpin token block', () => {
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

	const brand = () => {
		const rootBlock = blocks(read('src/tailwind.css')).find((b) => b.selector === ':root');
		expect(rootBlock).toBeDefined();
		const decls = new Map(declarations(rootBlock!.body));
		return (name: string) => decls.get(name) ?? '';
	};

	it('--control-border has >=3:1 contrast vs white and vs muted; --input uses it', () => {
		const token = brand();
		expect(token('--input')).toBe('var(--control-border)');
		expect(token('--control-border')).toMatch(/^#[0-9a-f]{6}$/i);
		expect(contrastRatio(token('--control-border'), token('--background'))).toBeGreaterThanOrEqual(3);
		expect(contrastRatio(token('--control-border'), token('--muted'))).toBeGreaterThanOrEqual(3);
	});

	it('disabled primary button uses explicit muted colours (>=3:1), not opacity alone', () => {
		const token = brand();
		const src = read('src/lib/components/ui/button/button.svelte');
		const defaultVariant = src.match(/default: "([^"]*)"/)?.[1] ?? '';
		for (const cls of ['disabled:bg-muted', 'disabled:text-muted-foreground', 'disabled:opacity-100']) {
			expect(defaultVariant).toContain(cls);
		}
		expect(contrastRatio(token('--muted-foreground'), token('--muted'))).toBeGreaterThanOrEqual(3);
	});

	it('--radius has one source: --radius-base in tokens.css; no other file redefines --radius-base', () => {
		const rootDecls = (file: string) =>
			blocks(read(file)).filter((b) => b.selector === ':root').flatMap((b) => declarations(b.body));
		const files = ['src/lib/styles/tokens.css', 'src/tailwind.css', 'src/app.css'];
		const bases = files.flatMap((f) => rootDecls(f).filter(([n]) => n === '--radius-base').map(([, v]) => `${f}=${v}`));
		expect(bases).toEqual(['src/lib/styles/tokens.css=0.5rem']);
		const radii = files.flatMap((f) => rootDecls(f).filter(([n]) => n === '--radius').map(([, v]) => v));
		expect(radii).toEqual(['var(--radius-base)']);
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
