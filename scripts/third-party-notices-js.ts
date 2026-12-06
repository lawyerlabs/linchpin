// Writes license notices for every npm package bundled into a `bun build --metafile` output, to
// stdout. Fails if a bundled package has no license file.
// Usage: bun scripts/third-party-notices-js.ts meta.json node_modules > notices.txt
import { readdirSync } from 'node:fs';
import { join } from 'node:path';

const [metaPath, modulesDir] = process.argv.slice(2);
const meta = JSON.parse(await Bun.file(metaPath).text()) as { inputs: Record<string, unknown> };
const packages = new Map<string, string>();
for (const input of Object.keys(meta.inputs)) {
	// The innermost node_modules segment names the package that owns the file.
	const match = [...input.matchAll(/node_modules\/((?:@[^/]+\/)?[^/]+)\//g)].pop();
	if (match) {
		const dir = input.slice(0, match.index! + match[0].length - 1);
		packages.set(dir, match[1]);
	}
}
let out = '';
for (const [packageDir, name] of [...packages].sort()) {
	const dir = join(modulesDir, packageDir.replace(/^.*?node_modules\//, ''));
	const pkg = JSON.parse(await Bun.file(join(dir, 'package.json')).text());
	const file = readdirSync(dir).filter((f) => /^(licen[cs]e|copying)/i.test(f)).sort()[0];
	if (!file) {
		console.error(`third-party-notices-js: no license file for ${name}@${pkg.version}`);
		process.exit(1);
	}
	out += `\n${'='.repeat(80)}\n${name}@${pkg.version} (${pkg.license ?? 'see text'})\n${'='.repeat(80)}\n\n`;
	out += await Bun.file(join(dir, file)).text();
}
process.stdout.write(out);
