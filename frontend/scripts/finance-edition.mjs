// Link or unlink first-party EE frontends at src/routes/finance and src/routes/calendar.
// Usage: finance-edition.mjs [core|ee]   (default: core)
// Only symlinks pointing at our ee modules are ever removed; any other entry at the route paths fails closed.
import { lstat, readlink, rm, symlink } from 'node:fs/promises';
import { dirname, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const frontend = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const edition = process.argv[2] ?? 'core';

if (!['core', 'ee'].includes(edition)) throw new Error('usage: finance-edition.mjs [core|ee]');

const modules = [
	{
		name: 'Finance',
		moduleDir: resolve(frontend, '../ee/finance/frontend'),
		route: resolve(frontend, 'src/routes/finance')
	},
	{
		name: 'Calendar',
		moduleDir: resolve(frontend, '../ee/calendar/frontend'),
		route: resolve(frontend, 'src/routes/calendar')
	}
];

// Validate every route and required module before changing either edition link.
const links = [];
for (const mod of modules) {
	const target = relative(dirname(mod.route), mod.moduleDir);
	const stat = await lstat(mod.route).catch((error) => {
		if (error.code === 'ENOENT') return null;
		throw error;
	});
	const ownedLink = stat?.isSymbolicLink() && (await readlink(mod.route)) === target;
	if (stat && !ownedLink) throw new Error(`Refusing to touch non-owned ${mod.name} route path: ${mod.route}`);
	if (edition === 'ee') {
		const moduleStat = await lstat(mod.moduleDir).catch(() => null);
		if (!moduleStat?.isDirectory()) throw new Error(`${mod.name} frontend module directory missing: ${mod.moduleDir}`);
	}
	links.push({ ...mod, target, ownedLink });
}
for (const { route, target, ownedLink } of links) {
	if (edition === 'core' && ownedLink) await rm(route);
	if (edition === 'ee' && !ownedLink) await symlink(target, route, 'dir');
}
