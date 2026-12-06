import { describe, expect, it } from 'vitest';
import { renderMarkdown } from '#lib/utils/markdown.ts';

const render = (text: string) => renderMarkdown(text, 'tenant-1');

describe('renderMarkdown', () => {
	it('formats prose, lists and tables', () => {
		const html = render('**3 invoices** are overdue:\n\n- INV-1\n- INV-2\n\n| A | B |\n|---|---|\n| 1 | 2 |');
		expect(html).toContain('<strong>3 invoices</strong>');
		expect(html).toContain('<li>INV-1</li>');
		expect(html).toContain('<td>1</td>');
	});

	it.each([
		['<script>alert(1)</script>hi', '<script'],
		['<img src=x onerror="alert(1)">', '<img'],
		['<a href="#" onclick="alert(1)">x</a>', 'onclick'],
		['<iframe src="https://evil.example"></iframe>', '<iframe'],
		['<div style="position:fixed">x</div>', 'style'],
		['![pixel](https://evil.example/p.png)', '<img'],
		['[x](javascript:alert(1))', 'javascript:'],
		['[x](data:text/html,<script>alert(1)</script>)', 'data:'],
		['<svg><use href="x"/></svg>', '<svg']
	])('strips %s', (input, banned) => {
		expect(render(input).toLowerCase()).not.toContain(banned);
	});

	it('keeps the tenant on in-app links', () => {
		expect(render('[Open](/invoices?status=draft&tenant=other)')).toContain('href="/invoices?status=draft&amp;tenant=tenant-1"');
	});

	it('opens https links in a new tab without opener', () => {
		const html = render('[Docs](https://example.test/a)');
		expect(html).toContain('href="https://example.test/a"');
		expect(html).toContain('target="_blank"');
		expect(html).toContain('rel="noopener noreferrer nofollow"');
	});

	it.each(['http://example.test', '//evil.example/x', 'invoices', 'mailto:a@b.test'])('drops the href of %s', (href) => {
		const html = render(`[x](${href})`);
		expect(html).toContain('<a>x</a>');
	});
});

it('uses the tenant of each call for in-app links', () => {
	expect(renderMarkdown('[a](/journal)', 'one')).toContain('tenant=one');
	expect(renderMarkdown('[a](/journal)', 'two')).toContain('tenant=two');
});
