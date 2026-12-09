// Exercise finance-edition.mjs on a fixture repo tree; the real src/routes is never touched.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { cpSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, readlinkSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptDir = dirname(fileURLToPath(import.meta.url));
const root = mkdtempSync(join(process.env.TMPDIR ?? tmpdir(), 'finance-edition-'));
const frontend = join(root, 'frontend');
const route = join(frontend, 'src/routes/finance');
const moduleDir = join(root, 'ee/finance/frontend');
const expectedTarget = '../../../ee/finance/frontend';

cpSync(join(scriptDir, 'finance-edition.mjs'), join(frontend, 'scripts/finance-edition.mjs'), { recursive: true });
mkdirSync(join(frontend, 'src/routes'), { recursive: true });

const run = (edition) => {
  try {
    execFileSync(process.execPath, [join(frontend, 'scripts/finance-edition.mjs'), ...(edition ? [edition] : [])], { stdio: 'pipe' });
    return { ok: true, stderr: '' };
  } catch (error) {
    return { ok: false, stderr: String(error.stderr) };
  }
};
const entryExists = (path) => lstatSync(path, { throwIfNoEntry: false }) !== undefined;
const linkExists = () => lstatSync(route, { throwIfNoEntry: false })?.isSymbolicLink() === true;
const ok = (label, fn) => { fn(); console.log(`ok: ${label}`); };
const module = () => {
  mkdirSync(moduleDir, { recursive: true });
  writeFileSync(join(moduleDir, '+page.svelte'), '<h1>finance</h1>\n');
};

try {
  ok('default core without module or link is a no-op', () => {
    assert.deepEqual(run(), { ok: true, stderr: '' });
    assert.equal(entryExists(route), false);
  });

  ok('ee fails when the module directory is missing and creates no link', () => {
    const result = run('ee');
    assert.equal(result.ok, false);
    assert.match(result.stderr, /module directory missing/);
    assert.equal(entryExists(route), false);
  });

  ok('ee fails when the module path is a file', () => {
    mkdirSync(dirname(moduleDir), { recursive: true });
    writeFileSync(moduleDir, '');
    const result = run('ee');
    assert.equal(result.ok, false);
    assert.match(result.stderr, /module directory missing/);
    assert.equal(entryExists(route), false);
    rmSync(moduleDir);
  });

  module();

  ok('ee links route to the module with a relative target', () => {
    assert.deepEqual(run('ee'), { ok: true, stderr: '' });
    assert.equal(linkExists(), true);
    assert.equal(readlinkSync(route), expectedTarget);
    assert.equal(readFileSync(join(route, '+page.svelte'), 'utf8'), '<h1>finance</h1>\n');
  });

  ok('ee is idempotent when the owned link exists', () => {
    assert.deepEqual(run('ee'), { ok: true, stderr: '' });
    assert.equal(readlinkSync(route), expectedTarget);
  });

  ok('core removes only the owned link and keeps the module', () => {
    assert.deepEqual(run('core'), { ok: true, stderr: '' });
    assert.equal(entryExists(route), false);
    assert.equal(readFileSync(join(moduleDir, '+page.svelte'), 'utf8'), '<h1>finance</h1>\n');
  });

  ok('core is idempotent after removal', () => {
    assert.deepEqual(run(), { ok: true, stderr: '' });
    assert.equal(entryExists(route), false);
  });

  ok('user-owned real directory at route is rejected and untouched', () => {
    mkdirSync(route);
    writeFileSync(join(route, 'keep.svelte'), 'user');
    for (const edition of ['ee', 'core']) {
      const result = run(edition);
      assert.equal(result.ok, false);
      assert.match(result.stderr, /non-owned Finance route path/);
    }
    assert.equal(readFileSync(join(route, 'keep.svelte'), 'utf8'), 'user');
    rmSync(route, { recursive: true });
  });

  ok('foreign symlink at route is rejected and not removed', () => {
    const elsewhere = join(root, 'elsewhere');
    mkdirSync(elsewhere);
    writeFileSync(join(elsewhere, 'x.svelte'), 'x');
    execFileSync('ln', ['-s', elsewhere, route]);
    for (const edition of ['ee', 'core']) {
      assert.equal(run(edition).ok, false);
    }
    assert.equal(readlinkSync(route), elsewhere);
    rmSync(route);
  });

  ok('stale owned link with a wrong target is rejected', () => {
    execFileSync('ln', ['-s', '../../../ee/other', route]);
    assert.equal(run('core').ok, false);
    assert.equal(readlinkSync(route), '../../../ee/other');
    rmSync(route);
  });

  ok('unknown edition is rejected', () => {
    assert.equal(run('prod').ok, false);
  });
} finally {
  rmSync(root, { recursive: true, force: true });
}

console.log('ok-all');
