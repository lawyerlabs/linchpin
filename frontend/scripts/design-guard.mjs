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
const EXCLUDE_FILES = new Set([
  'src/lib/styles/tokens.css',
  'src/tailwind.css',
  'src/app.css',
]);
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

// raw HTML control elements in route svelte files
const RAW_CONTROL_RE = /<(button|input|select|textarea)[\s>]/gi;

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
  const counts = {}; // { relPath: { hex, rgb, palette, arbitrary, rawControl } }
  for (const file of walk(SRC, ROOT)) {
    const rel     = relative(ROOT, file).replace(/\\/g, '/');
    const isRoute = rel.startsWith('src/routes/');
    const lines   = readFileSync(file, 'utf8').split('\n');
    const totals  = { hex: 0, rgb: 0, palette: 0, arbitrary: 0, rawControl: 0 };
    lines.forEach((line, i) => {
      const lc = countLine(line, isRoute);
      for (const k of Object.keys(totals)) {
        totals[k] += lc[k];
        if (lc[k]) ((lineHits[rel] ??= {})[k] ??= []).push(i + 1);
      }
    });
    // only record files with at least one hit
    const any = Object.values(totals).some(v => v > 0);
    if (any) counts[rel] = totals;
  }
  return counts;
}

// ── Category totals ──────────────────────────────────────────────────────────

function categoryTotals(counts) {
  const totals = { hex: 0, rgb: 0, palette: 0, arbitrary: 0, rawControl: 0 };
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
