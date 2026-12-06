import { readFileSync } from 'fs';
import { resolve } from 'path';
import { describe, expect, it } from 'vitest';

const srcDir = resolve(process.cwd(), 'src');

function readSrc(relativePath: string): string {
	return readFileSync(resolve(srcDir, relativePath), 'utf-8');
}

describe('Newsreader serif issued-document typography guardrails', () => {
	it('keeps @media print Newsreader font-face intact and adds screen font-face without altering --font-sans', () => {
		const appCss = readSrc('app.css');

		expect(appCss).toMatch(/@media print\s*\{[\s\S]*@font-face[\s\S]*font-family:\s*'Newsreader Variable'/);
		expect(appCss).toMatch(/@media screen\s*\{[\s\S]*@font-face[\s\S]*font-family:\s*'Newsreader Variable'/);
		expect(appCss).toContain('newsreader-latin-opsz-normal.woff2');
		expect(appCss).toContain('newsreader-latin-ext-opsz-normal.woff2');
		expect(appCss).toMatch(/--font-sans:\s*'Geist Variable'/);
		expect(appCss).toMatch(/--font-display:\s*var\(--font-sans\)/);
		expect(appCss).toMatch(/--font-serif:\s*'Newsreader Variable',\s*Georgia,\s*serif/);
	});

	it('never applies Newsreader serif to navigation shell', () => {
		const layout = readSrc('routes/+layout.svelte');
		expect(layout).not.toContain('Newsreader');
	});
});
