// Link or unlink the first-party Finance frontend at src/routes/finance.
// Usage: finance-edition.mjs [core|ee]   (default: core)
// Only a symlink pointing at our ee module is ever removed; any other entry at the route path fails closed.
import { lstat, readlink, rm, symlink } from 'node:fs/promises';
import { dirname, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const frontend = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const moduleDir = resolve(frontend, '../ee/finance/frontend');
const route = resolve(frontend, 'src/routes/finance');
const target = relative(dirname(route), moduleDir);
const edition = process.argv[2] ?? 'core';

if (!['core', 'ee'].includes(edition)) throw new Error('usage: finance-edition.mjs [core|ee]');

const stat = await lstat(route).catch((error) => {
  if (error.code === 'ENOENT') return null;
  throw error;
});
const ownedLink = stat?.isSymbolicLink() && (await readlink(route)) === target;

if (stat && !ownedLink) throw new Error(`Refusing to touch non-owned Finance route path: ${route}`);

if (edition === 'core') {
  if (ownedLink) await rm(route);
} else {
  const moduleStat = await lstat(moduleDir).catch(() => null);
  if (!moduleStat?.isDirectory()) throw new Error(`Finance frontend module directory missing: ${moduleDir}`);
  if (!ownedLink) await symlink(target, route, 'dir');
}
