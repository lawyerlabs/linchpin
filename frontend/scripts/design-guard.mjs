#!/usr/bin/env node
/**
 * Design value ratchet guard.
 *
 * Counts hardcoded design values in src/**\/*.{svelte,ts,css} and either:
 *   --write  writes frontend/design-guard-baseline.json
 *   default  compares against baseline, exits 1 if any file/category exceeds it
 *
 * Export `countLine` for unit tests.
 */

import { readFileSync, writeFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

// Lazy: evaluated only when running as a script, not when imported by vitest.
function getRoot() { return fileURLToPath(new URL('../', import.meta.url)); }

// Files / dirs excluded from scanning
const EXCLUDE_FILES = new Set(['src/lib/styles/tokens.css']);
// Hold tokens next to ordinary rules: only their :root / .dark / @theme blocks are excluded.
const TOKEN_BLOCK_FILES = new Set(['src/app.css', 'src/tailwind.css', 'src/lib/styles/public-interface.css']);
const EXCLUDE_DIRS = [
  'src/routes/dev',
  'src/lib/paraglide',
  'src/lib/components/ui',
  'src/tests',
];

// ── Category patterns ───────────────────────────────────────────────────────

// hex: colour literals in CSS/style/class contexts; preceded by :, space, (, [, or quote
// hex colour literals; \(#\d+\) is an issue/PR ref, not a colour
const HEX_RE = /(?:^|[:( "'`[])#(?!\d+[)\s])([0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3,4})(?![-\w])/g;

// rgb/hsl/oklch functions NOT wrapped in var()
// negative lookahead: not preceded by var(
const COLOR_FN_RE = /(?<!var\(\s*)(?:rgba?|hsla?|oklch)\s*\(/g;

// raw Tailwind palette classes
const PALETTE_COLORS = 'slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose';
const PALETTE_RE = new RegExp(
  `(?:^|[\\s"'\`({])(?:bg|text|border|ring|fill|stroke|from|to|via)-(?:${PALETTE_COLORS})-\\d{2,3}(?=[\\s"'\`)}]|$)`,
  'g'
);

// Tailwind arbitrary values in class strings: `-[...]`
const ARBITRARY_RE = /-\[[^\]]+\]/g;

// raw HTML control elements in route svelte files. Case-sensitive: `<Button>`/`<Input>` are
// ui/ components, not raw controls. `$` catches a tag whose attributes wrap to the next line.
const RAW_CONTROL_RE = /<(button|input|select|textarea)(?=[\s>/]|$)/g;

/** Count matches per category for a single line.
 *  @returns {Record<string,number>}
 */
export function countLine(line, isRoute) {
  const counts = { hex: 0, rgb: 0, palette: 0, arbitrary: 0, rawControl: 0 };

  // reset lastIndex for global regexes
  counts.hex      = (line.match(HEX_RE) ?? []).length;
  counts.rgb      = (line.match(COLOR_FN_RE) ?? []).length;
  counts.palette  = (line.match(PALETTE_RE) ?? []).length;
  counts.arbitrary = (line.match(ARBITRARY_RE) ?? []).length;
  if (isRoute) {
    counts.rawControl = (line.match(RAW_CONTROL_RE) ?? []).length;
  }
  return counts;
}

// ── styleLiteral: raw lengths / font-weight / z-index / durations in CSS ─────

const DURATION_RE = /(?<![\w.#])(\d*\.?\d+)m?s(?![\w-])/gi;

/** Remove var(...) calls, fallbacks included, tracking paren depth. */
function stripVar(v) {
  for (let i = v.indexOf('var('); i !== -1; i = v.indexOf('var(')) {
    let depth = 0, j = i + 3;
    for (; j < v.length; j++) {
      if (v[j] === '(') depth++;
      else if (v[j] === ')' && --depth === 0) break;
    }
    v = v.slice(0, i) + ' ' + v.slice(j + 1);
  }
  return v;
}

/** Does `prop: value` hold a raw length, font-weight, z-index or duration (outside var())? */
function hasStyleLiteral(prop, value) {
  const v = stripVar(value);
  // 1px is allowed for hairline borders; 0 is never a design value.
  const hairline = /^(border|outline)/.test(prop);
  for (const [, n, unit = ''] of v.matchAll(/(?<![\w.#])(\d*\.?\d+)(px|rem|em)(?![\w-])/gi)) {
    if (parseFloat(n) !== 0 && !(hairline && n === '1' && unit.toLowerCase() === 'px')) return true;
  }
  if (prop === 'font-weight' && /^\s*\d{3}(?![\d.])/.test(v)) return true;
  if (prop === 'z-index' && /^\s*-?\d+\s*(!important)?\s*$/.test(v)) return true;
  if (/^(transition|animation)(-|$)/.test(prop)) {
    for (const [, n] of v.matchAll(DURATION_RE)) if (parseFloat(n) !== 0) return true;
  }
  return false;
}

/** Strip `/* *\/` comments from one line; `st.inComment` carries multi-line comments across calls. */
function stripComments(seg, st) {
  let clean = '';
  for (let i = 0; i < seg.length;) {
    if (st.inComment) {
      const e = seg.indexOf('*/', i);
      if (e < 0) break;
      st.inComment = false;
      i = e + 2;
    } else {
      const s = seg.indexOf('/*', i);
      if (s < 0) { clean += seg.slice(i); break; }
      clean += seg.slice(i, s);
      st.inComment = true;
      i = s + 2;
    }
  }
  return clean;
}

// @font-face descriptors (font-weight ranges) describe the font file, not a design value.
// `.public-interface` holds the --public-* vars; the `:where([data-slot]:not(.plugin-slot, …` block holds the 16px rescale vars.
const TOKEN_BLOCK_RE = /^\s*(?:(?::root|\.dark|\.public-interface)(?:\s*,\s*(?::root|\.dark|\.public-interface))*|@theme\b[^{]*|@font-face|:where\(\[data-slot\]:not\(\.plugin-slot,[^{]*)\s*\{/;

/**
 * Blank the lines of `:root {}`, `.dark {}`, `@theme {}` (token definitions) and `@font-face {}` blocks, keeping line numbers.
 * Used for app.css and tailwind.css, which hold tokens next to ordinary rules.
 */
export function maskTokenBlocks(text) {
  const st = { inComment: false };
  let depth = 0, from = null;
  return text.split('\n').map((line) => {
    const code = stripComments(line, st);
    let masked = from !== null;
    if (from === null && TOKEN_BLOCK_RE.test(code)) { from = depth; masked = true; }
    depth += (code.match(/{/g) ?? []).length - (code.match(/}/g) ?? []).length;
    if (from !== null && depth <= from) from = null;
    return masked ? '' : line;
  }).join('\n');
}

/** A `style:` directive expression that is a plain string or number literal, e.g. `{'12px'}` or `{5}`. */
const STATIC_EXPR_RE = /^\s*(?:(['"`])([^'"`$]*)\1|(-?\d+(?:\.\d+)?))\s*$/;

/** Count raw literals in static `style="…"` attributes and `style:prop` directives on one markup line. */
function inlineStyleCount(line) {
  let n = 0;
  for (const [, , css] of line.matchAll(/(?<![\w-])style=(["'])(.*?)\1/g)) {
    for (const decl of css.split(';')) {
      const m = /^\s*([a-z-]+|--[\w-]+)\s*:\s*(.*)$/i.exec(decl);
      if (m && !m[2].includes('{') && hasStyleLiteral(m[1].toLowerCase(), m[2])) n++;
    }
  }
  for (const [, prop, dq, sq, expr] of line.matchAll(/(?<![\w-])style:([\w-]+)=(?:"([^"]*)"|'([^']*)'|\{([^}]*)\})/g)) {
    let value = dq ?? sq;
    if (value?.includes('{')) continue; // interpolated, not static
    if (value === undefined) {
      const m = STATIC_EXPR_RE.exec(expr);
      if (!m) continue;
      value = m[2] ?? m[3];
    }
    if (hasStyleLiteral(prop.toLowerCase(), value)) n++;
  }
  return n;
}

/**
 * Count declarations with a raw style literal, per line.
 * For .svelte also counts static inline `style` attributes and `style:` directives in the markup.
 * Scans <style> blocks when isSvelte, the whole text otherwise (.css). Ignores /* comments *\/.
 * Multi-line values (e.g. box-shadow lists) count once, on the first offending line.
 * @returns {number[]} one count per line of `text`
 */
export function styleLiteralCounts(text, isSvelte) {
  const st = { inStyle: !isSvelte, inComment: false, prop: null, counted: false };
  return text.split('\n').map((line) => {
    let seg = line;
    if (isSvelte) {
      if (!st.inStyle) {
        const m = /<style(?:\s[^>]*)?>/.exec(line);
        if (!m) return inlineStyleCount(line);
        st.inStyle = true;
        st.prop = null;
        seg = line.slice(m.index + m[0].length);
      }
      const end = seg.indexOf('</style>');
      if (end >= 0) { seg = seg.slice(0, end); st.inStyle = false; }
    }
    const clean = stripComments(seg, st);
    let n = 0;
    const parts = clean.split(/([;{}])/);
    for (let j = 0; j < parts.length; j += 2) {
      const chunk = parts[j];
      const m = /^\s*(--[\w-]+|[a-z-]+)\s*:\s*(.*)$/i.exec(chunk);
      if (m) { st.prop = m[1].toLowerCase(); st.counted = false; }
      else if (!st.prop || !chunk.trim()) { if (parts[j + 1]) st.prop = null; continue; }
      if (!st.counted && hasStyleLiteral(st.prop, m ? m[2] : chunk)) { n++; st.counted = true; }
      if (parts[j + 1]) st.prop = null; // ; { } ends the declaration; no delimiter means it continues
    }
    return n;
  });
}

// ── File walk ────────────────────────────────────────────────────────────────

function walk(dir, ROOT, results = []) {
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    const rel  = relative(ROOT, full).replace(/\\/g, '/');
    if (statSync(full).isDirectory()) {
      if (EXCLUDE_DIRS.some(d => rel === d || rel.startsWith(d + '/'))) continue;
      walk(full, ROOT, results);
    } else if (/\.(svelte|ts|css)$/.test(entry)) {
      if (!EXCLUDE_FILES.has(rel)) results.push(full);
    }
  }
  return results;
}

function scanFiles(lineHits = {}) {
  const ROOT = getRoot();
  const SRC  = join(ROOT, 'src');
  const counts = {};
  for (const file of walk(SRC, ROOT)) {
    const rel     = relative(ROOT, file).replace(/\\/g, '/');
    const isRoute = rel.startsWith('src/routes/');
    const isCss   = file.endsWith('.css');
    const isSvelte = file.endsWith('.svelte');
    const raw     = readFileSync(file, 'utf8');
    const text    = TOKEN_BLOCK_FILES.has(rel) ? maskTokenBlocks(raw) : raw;
    const lines   = text.split('\n');
    const totals  = { hex: 0, rgb: 0, palette: 0, arbitrary: 0, rawControl: 0, styleLiteral: 0 };
    lines.forEach((line, i) => {
      const lc = countLine(line, isRoute);
      for (const k of ['hex','rgb','palette','arbitrary','rawControl']) {
        totals[k] += lc[k];
        if (lc[k]) ((lineHits[rel] ??= {})[k] ??= []).push(i + 1);
      }
    });
    if (isCss || isSvelte) {
      const slCounts = styleLiteralCounts(text, isSvelte);
      slCounts.forEach((n, i) => {
        totals.styleLiteral += n;
        if (n) ((lineHits[rel] ??= {}).styleLiteral ??= []).push(i + 1);
      });
    }
    const any = Object.values(totals).some(v => v > 0);
    if (any) counts[rel] = totals;
  }
  return counts;
}

// ── Category totals ──────────────────────────────────────────────────────────

function categoryTotals(counts) {
  const totals = { hex: 0, rgb: 0, palette: 0, arbitrary: 0, rawControl: 0, styleLiteral: 0 };
  for (const fc of Object.values(counts)) {
    for (const k of Object.keys(totals)) totals[k] += fc[k];
  }
  return totals;
}

// ── Modes ────────────────────────────────────────────────────────────────────

function writeBaseline() {
  const counts = scanFiles();
  writeFileSync(join(getRoot(), 'design-guard-baseline.json'), JSON.stringify(counts, null, 2) + '\n');
  const totals = categoryTotals(counts);
  console.log('design-guard: baseline written');
  console.log('  category totals:', totals);
  console.log('  files with hits:', Object.keys(counts).length);
}

function compare() {
  let baseline;
  try {
    baseline = JSON.parse(readFileSync(join(getRoot(), 'design-guard-baseline.json'), 'utf8'));
  } catch {
    console.error('design-guard: no baseline found — run with --write first');
    process.exit(1);
  }

  const lineHits = {};
  const current  = scanFiles(lineHits);
  const totals   = categoryTotals(current);
  console.log('design-guard: category totals:', totals);
  console.log('design-guard: per-file counts:');
  for (const [file, fc] of Object.entries(current)) {
    console.log(`  ${file}`, JSON.stringify(Object.fromEntries(Object.entries(fc).filter(([, v]) => v))));
  }

  const violations = [];
  let   dropped    = false;

  // Check every current file against baseline
  for (const [file, fc] of Object.entries(current)) {
    const base = baseline[file] ?? {};
    for (const [cat, count] of Object.entries(fc)) {
      const baseCount = base[cat] ?? 0;
      if (count > baseCount) {
        violations.push({ file, cat, count, baseCount, lines: lineHits[file][cat] });
      } else if (count < baseCount) {
        dropped = true;
      }
    }
  }

  if (violations.length > 0) {
    console.error('\ndesign-guard: VIOLATIONS — hardcoded design values increased:\n');
    for (const { file, cat, count, baseCount, lines } of violations) {
      console.error(`  ${file}  [${cat}]  ${baseCount} → ${count}  (lines ${lines.join(', ')})`);
    }
    console.error('\nFix: replace hardcoded values with design tokens, then run --write if baseline needs updating.');
    process.exit(1);
  }

  // Files that vanished or reached 0 are absent from `current`, so check the baseline side too.
  for (const [file, bc] of Object.entries(baseline)) {
    for (const [cat, n] of Object.entries(bc)) if ((current[file]?.[cat] ?? 0) < n) dropped = true;
  }
  if (dropped) {
    console.log('\ndesign-guard: counts dropped below baseline — run --write to lower the baseline.');
  }

  console.log('design-guard: OK');
}

// ── Main ─────────────────────────────────────────────────────────────────────

if (process.argv[1]?.endsWith('design-guard.mjs')) {
  if (process.argv.includes('--write')) {
    writeBaseline();
  } else {
    compare();
  }
}
