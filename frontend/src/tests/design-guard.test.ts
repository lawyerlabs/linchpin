import { describe, it, expect } from 'vitest';
// Plain Node module — import with explicit path; vitest resolves .mjs fine
import { countLine } from '../../scripts/design-guard.mjs';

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
});
