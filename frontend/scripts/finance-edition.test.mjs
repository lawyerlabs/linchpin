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
const financeRoute = join(frontend, 'src/routes/finance');
const calendarRoute = join(frontend, 'src/routes/calendar');
const financeModuleDir = join(root, 'ee/finance/frontend');
const calendarModuleDir = join(root, 'ee/calendar/frontend');
const expectedFinanceTarget = '../../../ee/finance/frontend';
const expectedCalendarTarget = '../../../ee/calendar/frontend';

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
const financeLinkExists = () => lstatSync(financeRoute, { throwIfNoEntry: false })?.isSymbolicLink() === true;
const calendarLinkExists = () => lstatSync(calendarRoute, { throwIfNoEntry: false })?.isSymbolicLink() === true;
const ok = (label, fn) => { fn(); console.log(`ok: ${label}`); };
const modules = () => {
  mkdirSync(financeModuleDir, { recursive: true });
  writeFileSync(join(financeModuleDir, '+page.svelte'), '<h1>finance</h1>\n');
  mkdirSync(calendarModuleDir, { recursive: true });
  writeFileSync(join(calendarModuleDir, '+page.svelte'), '<h1>calendar</h1>\n');
};

try {
  ok('default core without module or link is a no-op', () => {
    assert.deepEqual(run(), { ok: true, stderr: '' });
    assert.equal(entryExists(financeRoute), false);
    assert.equal(entryExists(calendarRoute), false);
  });

  ok('ee fails when the module directory is missing and creates no link', () => {
    const result = run('ee');
    assert.equal(result.ok, false);
    assert.match(result.stderr, /Finance frontend module directory missing/);
    assert.equal(entryExists(financeRoute), false);
    assert.equal(entryExists(calendarRoute), false);
  });

  ok('ee fails when the module path is a file', () => {
    mkdirSync(dirname(financeModuleDir), { recursive: true });
    writeFileSync(financeModuleDir, '');
    const result = run('ee');
    assert.equal(result.ok, false);
    assert.match(result.stderr, /Finance frontend module directory missing/);
    assert.equal(entryExists(financeRoute), false);
    assert.equal(entryExists(calendarRoute), false);
    rmSync(financeModuleDir);
  });

  modules();

  ok('missing Calendar module leaves Finance route unchanged', () => {
    rmSync(calendarModuleDir, { recursive: true });
    assert.equal(run('ee').ok, false);
    assert.equal(entryExists(financeRoute), false);
    assert.equal(entryExists(calendarRoute), false);
    modules();
  });

  ok('invalid Calendar route does not remove owned Finance link', () => {
    assert.equal(run('ee').ok, true);
    rmSync(calendarRoute);
    mkdirSync(calendarRoute);
    assert.equal(run('core').ok, false);
    assert.equal(readlinkSync(financeRoute), expectedFinanceTarget);
    rmSync(calendarRoute, { recursive: true });
    assert.equal(run('core').ok, true);
  });

  ok('ee links route to the module with a relative target', () => {
    assert.deepEqual(run('ee'), { ok: true, stderr: '' });
    assert.equal(financeLinkExists(), true);
    assert.equal(calendarLinkExists(), true);
    assert.equal(readlinkSync(financeRoute), expectedFinanceTarget);
    assert.equal(readlinkSync(calendarRoute), expectedCalendarTarget);
    assert.equal(readFileSync(join(financeRoute, '+page.svelte'), 'utf8'), '<h1>finance</h1>\n');
    assert.equal(readFileSync(join(calendarRoute, '+page.svelte'), 'utf8'), '<h1>calendar</h1>\n');
  });

  ok('ee is idempotent when the owned link exists', () => {
    assert.deepEqual(run('ee'), { ok: true, stderr: '' });
    assert.equal(readlinkSync(financeRoute), expectedFinanceTarget);
    assert.equal(readlinkSync(calendarRoute), expectedCalendarTarget);
  });

  ok('core removes only the owned link and keeps the module', () => {
    assert.deepEqual(run('core'), { ok: true, stderr: '' });
    assert.equal(entryExists(financeRoute), false);
    assert.equal(entryExists(calendarRoute), false);
    assert.equal(readFileSync(join(financeModuleDir, '+page.svelte'), 'utf8'), '<h1>finance</h1>\n');
    assert.equal(readFileSync(join(calendarModuleDir, '+page.svelte'), 'utf8'), '<h1>calendar</h1>\n');
  });

  ok('core is idempotent after removal', () => {
    assert.deepEqual(run(), { ok: true, stderr: '' });
    assert.equal(entryExists(financeRoute), false);
    assert.equal(entryExists(calendarRoute), false);
  });

  ok('user-owned real directory at route is rejected and untouched', () => {
    mkdirSync(financeRoute);
    writeFileSync(join(financeRoute, 'keep.svelte'), 'user');
    for (const edition of ['ee', 'core']) {
      const result = run(edition);
      assert.equal(result.ok, false);
      assert.match(result.stderr, /Refusing to touch non-owned Finance route path/);
    }
    assert.equal(readFileSync(join(financeRoute, 'keep.svelte'), 'utf8'), 'user');
    rmSync(financeRoute, { recursive: true });
  });

  ok('user-owned real directory at calendar route is rejected and untouched', () => {
    mkdirSync(calendarRoute);
    writeFileSync(join(calendarRoute, 'keep.svelte'), 'user');
    for (const edition of ['ee', 'core']) {
      const result = run(edition);
      assert.equal(result.ok, false);
      assert.match(result.stderr, /Refusing to touch non-owned Calendar route path/);
    }
    assert.equal(readFileSync(join(calendarRoute, 'keep.svelte'), 'utf8'), 'user');
    rmSync(calendarRoute, { recursive: true });
  });

  ok('foreign symlink at route is rejected and not removed', () => {
    const elsewhere = join(root, 'elsewhere');
    mkdirSync(elsewhere);
    writeFileSync(join(elsewhere, 'x.svelte'), 'x');
    execFileSync('ln', ['-s', elsewhere, financeRoute]);
    for (const edition of ['ee', 'core']) {
      assert.equal(run(edition).ok, false);
    }
    assert.equal(readlinkSync(financeRoute), elsewhere);
    rmSync(financeRoute);
  });

  ok('foreign symlink at calendar route is rejected and not removed', () => {
    const elsewhere = join(root, 'elsewhere-cal');
    mkdirSync(elsewhere);
    writeFileSync(join(elsewhere, 'y.svelte'), 'y');
    execFileSync('ln', ['-s', elsewhere, calendarRoute]);
    for (const edition of ['ee', 'core']) {
      assert.equal(run(edition).ok, false);
    }
    assert.equal(readlinkSync(calendarRoute), elsewhere);
    rmSync(calendarRoute);
  });

  ok('stale owned link with a wrong target is rejected', () => {
    execFileSync('ln', ['-s', '../../../ee/other', financeRoute]);
    assert.equal(run('core').ok, false);
    assert.equal(readlinkSync(financeRoute), '../../../ee/other');
    rmSync(financeRoute);
  });

  ok('stale owned link with a wrong target for calendar is rejected', () => {
    execFileSync('ln', ['-s', '../../../ee/other-cal', calendarRoute]);
    assert.equal(run('core').ok, false);
    assert.equal(readlinkSync(calendarRoute), '../../../ee/other-cal');
    rmSync(calendarRoute);
  });

  ok('unknown edition is rejected', () => {
    assert.equal(run('prod').ok, false);
  });
} finally {
  rmSync(root, { recursive: true, force: true });
}

console.log('ok-all');
