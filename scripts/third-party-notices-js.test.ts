import { expect, test } from 'bun:test';
import { mkdirSync, mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const script = join(import.meta.dir, 'third-party-notices-js.ts');

function pkg(root: string, name: string, version: string, license?: string, licenseFile?: string) {
	const dir = join(root, 'node_modules', name);
	mkdirSync(dir, { recursive: true });
	writeFileSync(join(dir, 'package.json'), JSON.stringify({ name, version, license }));
	if (licenseFile) writeFileSync(join(dir, licenseFile), `${name} license text`);
	return dir;
}

function run(root: string, inputs: string[]) {
	writeFileSync(join(root, 'meta.json'), JSON.stringify({ inputs: Object.fromEntries(inputs.map((p) => [p, { bytes: 1 }])) }));
	return Bun.spawnSync(['bun', script, 'meta.json', 'node_modules'], { cwd: root });
}

test('inventories scoped packages and emits their license text', () => {
	const root = mkdtempSync(join(tmpdir(), 'notices-js-'));
	pkg(root, '@scope/pkg', '1.2.3', 'MIT', 'LICENSE');
	pkg(root, 'plain', '0.1.0', 'ISC', 'LICENSE.md');
	pkg(join(root, 'node_modules/plain'), 'nested', '2.0.0', 'MIT', 'LICENSE');
	const res = run(root, [
		'node_modules/@scope/pkg/dist/index.js',
		'node_modules/plain/index.js',
		'node_modules/plain/node_modules/nested/index.js',
		'src/app.ts',
	]);
	const out = res.stdout.toString();
	expect(res.exitCode).toBe(0);
	expect(out).toContain('@scope/pkg@1.2.3 (MIT)');
	expect(out).toContain('@scope/pkg license text');
	expect(out).toContain('plain@0.1.0 (ISC)');
	expect(out).toContain('nested@2.0.0 (MIT)');
});

test('fails when a bundled package has no license file', () => {
	const root = mkdtempSync(join(tmpdir(), 'notices-js-'));
	pkg(root, '@scope/nolicense', '9.9.9', 'MIT');
	const res = run(root, ['node_modules/@scope/nolicense/index.js']);
	expect(res.exitCode).toBe(1);
	expect(res.stderr.toString()).toContain('no license file for @scope/nolicense@9.9.9');
	expect(res.stdout.toString()).toBe('');
});
