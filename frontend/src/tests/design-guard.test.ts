import { describe, it, expect } from 'vitest';
// Plain Node module — import with explicit path; vitest resolves .mjs fine
import { countLine, styleLiteralCounts, maskTokenBlocks } from '../../scripts/design-guard.mjs';

describe('countLine – hex', () => {
  it('counts colour hex in CSS value position', () => {
    expect(countLine('color: #ff0000;', false).hex).toBe(1);
    expect(countLine('background: #abc;', false).hex).toBe(1);
    expect(countLine('border: 2px solid #aabbcc;', false).hex).toBe(1);
  });
  it('ignores bare hex not in a style context', () => {
    // a URL fragment should not match (no preceding : ( [ " ` space)
    expect(countLine('href="https://example.com/path#section"', false).hex).toBe(0);
    // but preceded by a space it would match — that's acceptable (we count conservatively)
  });
  it('ignores GitHub issue/PR refs like (#342)', () => {
    expect(countLine('/** Agent model assignments (#342). */', false).hex).toBe(0);
    expect(countLine('// Workflow board (#127 Stage 2)', false).hex).toBe(0);
  });
  it('counts short hex in class attr', () => {
    expect(countLine("class='text-[#f00]'", false).hex).toBe(1);
  });
});

describe('countLine – rgb', () => {
  it('counts rgb/rgba/hsl/oklch literals', () => {
    expect(countLine('color: rgb(255 0 0);', false).rgb).toBe(1);
    expect(countLine('color: rgba(0,0,0,.5);', false).rgb).toBe(1);
    expect(countLine('color: hsl(120 100% 50%);', false).rgb).toBe(1);
    expect(countLine('color: oklch(60% .2 240);', false).rgb).toBe(1);
  });
  it('does not count var()-wrapped colour functions', () => {
    expect(countLine('color: var(--color-primary);', false).rgb).toBe(0);
  });
  it('counts multiple on one line', () => {
    expect(countLine('color: rgb(0,0,0); background: rgba(1,1,1,0.5);', false).rgb).toBe(2);
  });
});

describe('countLine – palette', () => {
  it('counts raw Tailwind palette classes', () => {
    expect(countLine('class="bg-blue-500"', false).palette).toBe(1);
    expect(countLine('class="text-red-200 border-slate-100"', false).palette).toBe(2);
  });
  it('does not count semantic/custom classes', () => {
    expect(countLine('class="bg-primary text-muted"', false).palette).toBe(0);
  });
});

describe('countLine – arbitrary', () => {
  it('counts Tailwind arbitrary values', () => {
    expect(countLine('class="mt-[12px] p-[8px]"', false).arbitrary).toBe(2);
    expect(countLine('w-[calc(100%-2rem)]', false).arbitrary).toBe(1);
  });
  it('zero when none', () => {
    expect(countLine('class="mt-4 p-2"', false).arbitrary).toBe(0);
  });
});

describe('countLine – rawControl (routes only)', () => {
  it('counts raw control elements when isRoute=true', () => {
    expect(countLine('<button type="submit">', true).rawControl).toBe(1);
    expect(countLine('<input id="x" />', true).rawControl).toBe(1);
  });
  it('does not count when isRoute=false', () => {
    expect(countLine('<button type="submit">', false).rawControl).toBe(0);
  });
  it('counts select and textarea', () => {
    expect(countLine('<select name="x"><textarea>', true).rawControl).toBe(2);
  });
  it('ignores ui/ components, which are capitalised', () => {
    expect(countLine('<Button type="submit"><Input id="x" /><NativeSelect><Textarea>', true).rawControl).toBe(0);
  });
  it('counts a raw tag whose attributes wrap to the next line', () => {
    expect(countLine('\t<input', true).rawControl).toBe(1);
  });
});

// helper: sum all counts from styleLiteralCounts
function slTotal(text: string, isSvelte = false) {
  return (styleLiteralCounts(text, isSvelte) as number[]).reduce((a, b) => a + b, 0);
}

describe('styleLiteralCounts – plain CSS', () => {
  it('counts px length', () => {
    expect(slTotal('padding: 16px;')).toBe(1);
  });
  it('counts rem length', () => {
    expect(slTotal('margin-top: 1.5rem;')).toBe(1);
  });
  it('counts em length', () => {
    expect(slTotal('font-size: 0.875em;')).toBe(1);
  });
  it('does not count 0', () => {
    expect(slTotal('margin: 0;')).toBe(0);
  });
  it('does not count hairline 1px border', () => {
    expect(slTotal('border: 1px solid var(--color-border);')).toBe(0);
    expect(slTotal('border-bottom: 1px solid #ccc;')).toBe(0);
  });
  it('does count non-hairline px on border (e.g. 2px)', () => {
    expect(slTotal('border: 2px solid var(--color-border);')).toBe(1);
  });
  it('counts raw font-weight number', () => {
    expect(slTotal('font-weight: 600;')).toBe(1);
    expect(slTotal('font-weight: 400;')).toBe(1);
  });
  it('does not count named font-weight', () => {
    expect(slTotal('font-weight: bold;')).toBe(0);
    expect(slTotal('font-weight: var(--fw-normal);')).toBe(0);
  });
  it('counts raw z-index', () => {
    expect(slTotal('z-index: 100;')).toBe(1);
    expect(slTotal('z-index: -1;')).toBe(1);
  });
  it('counts transition/animation duration', () => {
    expect(slTotal('transition: opacity 200ms ease;')).toBe(1);
    expect(slTotal('animation-duration: 0.3s;')).toBe(1);
  });
  it('does not count 0s duration', () => {
    expect(slTotal('transition: none 0s;')).toBe(0);
  });
  it('does not count values wrapped in var()', () => {
    expect(slTotal('padding: var(--spacing-4);')).toBe(0);
    expect(slTotal('transition: opacity var(--duration-fast) ease;')).toBe(0);
    expect(slTotal('z-index: var(--z-modal);')).toBe(0);
  });
  it('does not count var() with a raw fallback', () => {
    // the fallback is inside var() — excluded by stripVar
    expect(slTotal('padding: var(--spacing, 16px);')).toBe(0);
  });
  it('ignores /* comments */', () => {
    expect(slTotal('/* padding: 16px; */')).toBe(0);
  });
  it('counts multiple declarations on separate lines', () => {
    const css = 'padding: 16px;\nmargin: 1rem;';
    expect(slTotal(css)).toBe(2);
  });
});

describe('styleLiteralCounts – svelte <style> blocks', () => {
  const wrap = (css: string) => `<script>let x=1;</script>\n<div />\n<style>\n${css}\n</style>`;

  it('only counts inside <style>', () => {
    expect(slTotal(wrap('padding: 12px;'), true)).toBe(1);
  });
  it('does not count literals outside <style>', () => {
    // "16px" in template markup, not in style
    expect(slTotal('<div style="padding: 0">text 16px wide</div>\n<style>\n</style>', true)).toBe(0);
  });
  it('counts multiple hits in style block', () => {
    expect(slTotal(wrap('font-size: 0.875rem;\nz-index: 50;'), true)).toBe(2);
  });
  it('hairline 1px border exemption works in svelte', () => {
    expect(slTotal(wrap('border: 1px solid var(--color-border);'), true)).toBe(0);
  });
  it('does not count value inside var()', () => {
    expect(slTotal(wrap('transition: color var(--t-fast);'), true)).toBe(0);
  });
});

describe('maskTokenBlocks', () => {
  const css = [
    ':root {',
    '  --color-x: #fff;',
    '  --gap: 12px;',
    '}',
    '.btn {',
    '  padding: 12px;',
    '}',
    '.dark {',
    '  --bg: #000;',
    '}',
    '@theme inline {',
    '  --radius: 8px;',
    '}',
    '.card { margin: 1rem; }',
  ].join('\n');

  it('blanks :root, .dark and @theme blocks but keeps other rules and line numbers', () => {
    const out = maskTokenBlocks(css).split('\n');
    expect(out).toHaveLength(14);
    expect(out[1]).toBe('');
    expect(out[8]).toBe('');
    expect(out[11]).toBe('');
    expect(out[5]).toBe('  padding: 12px;');
    expect(out[13]).toBe('.card { margin: 1rem; }');
  });
  it('leaves only non-token literals to count', () => {
    expect(slTotal(maskTokenBlocks(css))).toBe(2);
  });
  it('blanks @font-face blocks (font-weight ranges are font metadata)', () => {
    expect(slTotal(maskTokenBlocks('@font-face {\n  font-weight: 100 900;\n}\n.x { font-weight: 600; }'))).toBe(1);
  });
  it('blanks .public-interface and the :where([data-slot]:not(.plugin-slot…) rescale var blocks', () => {
    const css2 = [
      '.public-interface {',
      '  --public-gap: 12px;',
      '}',
      ':where([data-slot]:not(.plugin-slot, [data-slot="x"])) {',
      '  --spacing: calc(0.25rem * 16 / 14);',
      '}',
      ':where([data-slot]) .y { gap: 4px; }',
    ].join('\n');
    expect(slTotal(maskTokenBlocks(css2))).toBe(1);
  });
  it('handles nested braces inside a token block', () => {
    const nested = ':root {\n  --a: 1px;\n  @media (x) {\n    --b: 2px;\n  }\n}\n.x { gap: 4px; }';
    expect(slTotal(maskTokenBlocks(nested))).toBe(1);
  });
});

describe('styleLiteralCounts – inline style attributes and directives', () => {
  it('counts static style="…" literals', () => {
    expect(slTotal('<div style="padding: 12px; color: red">x</div>', true)).toBe(1);
    expect(slTotal('<div style="z-index: 5; font-weight: 700">x</div>', true)).toBe(2);
  });
  it('ignores style attribute values using var() or 0', () => {
    expect(slTotal('<div style="padding: var(--space-3); margin: 0">x</div>', true)).toBe(0);
  });
  it('skips interpolated style attributes', () => {
    expect(slTotal('<div style="width: {w}px">x</div>', true)).toBe(0);
  });
  it('counts static style: directives', () => {
    expect(slTotal('<div style:width="12px">x</div>', true)).toBe(1);
    expect(slTotal("<div style:min-width={'20rem'}>x</div>", true)).toBe(1);
    expect(slTotal('<div style:z-index={50}>x</div>', true)).toBe(1);
  });
  it('skips dynamic style: directives', () => {
    expect(slTotal('<div style:width={desktopWidth}>x</div>', true)).toBe(0);
    expect(slTotal('<div style:min-width={gridWidth + "px"}>x</div>', true)).toBe(0);
    expect(slTotal('<div style:height={`min(${h}px, 65vh)`}>x</div>', true)).toBe(0);
  });
  it('ignores token-valued style: directives', () => {
    expect(slTotal('<div style:width="var(--w)">x</div>', true)).toBe(0);
  });
});
