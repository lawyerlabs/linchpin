#!/usr/bin/env node
// Converts a COMPLETED capture run (PNG + capture-run.json) to WebP and writes manifest.json.
// Refuses to publish unless every expected PNG is recorded in capture-run.json with a matching
// SHA-256 and dimensions. No fallback to old metadata, old timestamps, or old assets.
// Uses the system ffmpeg/ffprobe (libwebp); no npm dependencies.
// Usage: node scripts/build-showcase-assets.mjs --src <capture dir> [--out static/showcase]
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, readFileSync, readdirSync, writeFileSync, mkdirSync, rmSync } from 'node:fs';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const frontend = path.join(here, '..');
const arg = (flag, fallback) => {
	const i = process.argv.indexOf(flag);
	return i > -1 ? path.resolve(process.argv[i + 1]) : fallback;
};
const OUT = arg('--out', path.join(frontend, 'static', 'showcase'));
const SRC = arg('--src', '');
if (!SRC) throw new Error('--src <capture dir> is required (no default: stale folders must not be reused)');
const run = (cmd, args) => execFileSync(cmd, args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim();
const sha256 = (file) => createHash('sha256').update(readFileSync(file)).digest('hex');

// Expected workflows per viewport. Route templates are sanitized: no IDs.
const WORKFLOWS = [
	['matter-workspace', '/matters/:matterId?tenant=:tenantId', 'Lease negotiation matter page with key date 2027-03-02 and an Outstanding reviews link'],
	['workflow-board', '/boards?tenant=:tenantId&board=:boardId', 'Drafting, Review and Approved workflow board with the Review lease rider task'],
	['task-review', '/boards?tenant=:tenantId&matter=:matterId&pending_review=true&board=:boardId&task=:taskId', 'Task review sheet showing sample draft v1 text with an Approve draft action'],
	['workspace-search', '/matters?tenant=:tenantId', 'Search workspace dialog filtered by "Lease" showing the Lease negotiation matter result'],
	['document-review', '/files?tenant=:tenantId', 'Files list with the sample-lease-rider.txt upload']
];
// Desktop: all five workflows. Mobile: only the accepted pair; the rest are recorded as omissions.
const MOBILE_ACCEPTED = new Set(['matter-workspace', 'task-review']);
const VIEWPORTS = {
	desktop: { suffix: '', width: 1440, height: 900 },
	mobile: { suffix: '-mobile', width: 390, height: 844 }
};
// Phone list board shows the Review column via the real column picker; desktop shows kanban columns.
const ALT_OVERRIDE = {
	'workflow-board-mobile': 'Phone list view of the Review column with the Review lease rider task row, selected through the column picker'
};

const metaFile = path.join(SRC, 'capture-run.json');
if (!existsSync(metaFile)) throw new Error(`missing ${metaFile}; run the capture spec to completion first`);
const meta = JSON.parse(readFileSync(metaFile, 'utf8'));
if (meta.status !== 'complete') throw new Error(`capture-run.json status is "${meta.status}", not "complete"`);
if (!meta.git?.head || typeof meta.git.dirty !== 'boolean' || !meta.capturedAt) {
	throw new Error('capture must record its revision, working-tree status, and timestamp');
}
if (!meta.screenshots) throw new Error('capture-run.json has no screenshots map');

const omittedNames = new Set((meta.omitted ?? []).map((o) => o.name));
for (const o of meta.omitted ?? []) {
	if (!o.reason) throw new Error(`omitted asset ${o.name} has no recorded reason`);
}

// Every workflow/viewport pair not in the accepted set must be an explicit omission with a reason.
for (const [name] of WORKFLOWS) {
	const mobileKey = name + VIEWPORTS.mobile.suffix;
	if (!MOBILE_ACCEPTED.has(name) && !omittedNames.has(mobileKey)) {
		throw new Error(`${mobileKey} is neither accepted nor listed in omitted; refusing a silent gap`);
	}
}

// Build the expected set and verify each recorded PNG against disk, hash, and dimensions.
const expected = [];
for (const vpKey of Object.keys(VIEWPORTS)) {
	const vp = VIEWPORTS[vpKey];
	for (const [name, route, alt] of WORKFLOWS) {
		if (vpKey === 'mobile' && !MOBILE_ACCEPTED.has(name)) continue;
		expected.push({ key: name + vp.suffix, route, alt, vp });
	}
}
const entries = [];
const omitted = meta.omitted ?? [];
for (const { key, route, alt, vp } of expected) {
	if (omittedNames.has(key)) {
		throw new Error(`required accepted capture ${key} cannot be omitted`);
	}
	const rec = meta.screenshots[key];
	if (!rec) throw new Error(`capture-run.json has no record for ${key}; not publishing a partial set`);
	if (rec.width !== vp.width || rec.height !== vp.height) {
		throw new Error(`${key} recorded ${rec.width}x${rec.height}, expected ${vp.width}x${vp.height}`);
	}
	const png = path.join(SRC, rec.file);
	if (!existsSync(png)) throw new Error(`missing PNG ${png}`);
	if (sha256(png) !== rec.sha256) throw new Error(`${key} PNG sha256 does not match capture-run.json`);
	const dim = run('ffprobe', ['-v', 'error', '-select_streams', 'v:0', '-show_entries', 'stream=width,height', '-of', 'csv=p=0', png]).split(',');
	if (Number(dim[0]) !== vp.width || Number(dim[1]) !== vp.height) {
		throw new Error(`${key} PNG is ${dim[0]}x${dim[1]}, expected ${vp.width}x${vp.height}`);
	}
	entries.push({ key, route, alt: ALT_OVERRIDE[key] ?? alt, vp, png, rec });
}

// Convert only after every entry is verified, so a failed check writes nothing.
mkdirSync(OUT, { recursive: true });
const published = [];
for (const e of entries) {
	const webp = path.join(OUT, e.key + '.webp');
	run('ffmpeg', ['-y', '-loglevel', 'error', '-i', e.png, '-frames:v', '1', '-c:v', 'libwebp', '-quality', '92', webp]);
	const dim = run('ffprobe', ['-v', 'error', '-select_streams', 'v:0', '-show_entries', 'stream=width,height', '-of', 'csv=p=0', webp]).split(',');
	published.push({
		file: `frontend/static/showcase/${e.key}.webp`,
		viewport: { width: e.vp.width, height: e.vp.height },
		route: e.route,
		alt: e.alt,
		width: Number(dim[0]),
		height: Number(dim[1]),
		sha256: sha256(webp),
		sourceSha256: e.rec.sha256
	});
}

// Remove any WebP left by an earlier run whose name is not in this publish set.
const keep = new Set(published.map((p) => path.basename(p.file)));
for (const f of readdirSyncSafe(OUT)) {
	if (f.endsWith('.webp') && !keep.has(f)) rmSync(path.join(OUT, f));
}

const manifest = {
	viewports: { desktop: VIEWPORTS.desktop, mobile: VIEWPORTS.mobile },
	captureRevision: `${meta.git.head} (branch ${meta.git.branch}, working tree ${meta.git.dirty ? 'DIRTY' : 'clean'} at capture)`,
	capturedAt: meta.capturedAt,
	sampleDate: meta.sampleDate,
	dataSetup:
		'Throwaway user and tenant created via the API against an isolated Postgres container and API container started for this capture only. Synthetic records: contact "Sample Client Ltd", matters "Lease negotiation" and "Incorporation", a Drafting/Review/Approved task board, one task with draft v1, one draft invoice, one uploaded text document. No route mocks, no DOM modification, no shared demo stack.',
	disclosure:
		'All figures and records are sample data created by the capture spec, not a public demo dataset and not real client data. Synthetic IDs may be visible in pixels; manifest route templates contain no IDs.',
	omitted,
	screenshots: published
};
writeFileSync(path.join(OUT, 'manifest.json'), JSON.stringify(manifest, null, 2) + '\n');
console.log(JSON.stringify({ written: published.map((p) => p.file), omitted: omitted.map((o) => o.name), revision: manifest.captureRevision }, null, 2));

function readdirSyncSafe(dir) {
	return existsSync(dir) ? readdirSync(dir) : [];
}
