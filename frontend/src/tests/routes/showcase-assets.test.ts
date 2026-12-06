import { createHash } from 'node:crypto';
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

// Checks published manifest entries against disk, including both phone images used by the landing.
const dir = join(process.cwd(), 'static/showcase');
const DESKTOP_FILES = [
	'matter-workspace.webp',
	'workflow-board.webp',
	'task-review.webp',
	'workspace-search.webp',
	'document-review.webp'
];

function webpSize(buf: Buffer): { width: number; height: number } {
	expect(buf.subarray(0, 4).toString('ascii')).toBe('RIFF');
	expect(buf.subarray(8, 12).toString('ascii')).toBe('WEBP');
	expect(buf.subarray(12, 16).toString('ascii')).toBe('VP8 ');
	return {
		width: buf.readUInt16LE(26) & 0x3fff,
		height: buf.readUInt16LE(28) & 0x3fff
	};
}

describe('showcase capture assets', () => {
	const manifest = JSON.parse(readFileSync(join(dir, 'manifest.json'), 'utf8')) as {
		screenshots: { file: string; width: number; height: number; sha256: string }[];
	};
	const entries = new Map(manifest.screenshots.map((s) => [s.file.split('/').pop() as string, s]));

	it('includes all five desktop captures at 1440x900', () => {
		for (const file of DESKTOP_FILES) {
			const entry = entries.get(file);
			expect(entry, `${file} in manifest`).toBeDefined();
			expect(entry).toMatchObject({ width: 1440, height: 900 });
		}
	});

	it('includes both accepted phone captures at 390x844', () => {
		for (const file of ['matter-workspace-mobile.webp', 'task-review-mobile.webp']) {
			expect(entries.get(file), `${file} in manifest`).toMatchObject({ width: 390, height: 844 });
		}
	});

	for (const [file, shot] of entries) {
		it(`${file} exists with matching hash and dimensions`, () => {
			const path = join(dir, file);
			expect(existsSync(path)).toBe(true);
			const buf = readFileSync(path);
			expect(createHash('sha256').update(buf).digest('hex')).toBe(shot.sha256);
			expect(webpSize(buf)).toEqual({ width: shot.width, height: shot.height });
		});
	}
});
