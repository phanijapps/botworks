// The UI's build runs on Vite's Rust pipeline — Rolldown, Oxc, Lightning
// CSS — and nothing from the JS pipeline is left in the tree (17). This
// reads what pnpm actually resolved: the lockfile's package keys, not
// its text (a dependency's optional peer RANGE may still mention
// esbuild; an installed package may not). A stray dependency that brings
// esbuild or Rollup back fails here, naming it.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { execFileSync } from 'node:child_process';

const ui = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
const pkg = JSON.parse(readFileSync(join(ui, 'package.json'), 'utf8'));
const lockfile = readFileSync(join(ui, 'pnpm-lock.yaml'), 'utf8');

// Every package pnpm installed, by name: the `packages:` and
// `snapshots:` keys of lockfileVersion 9 — two-space indented, optional
// quotes, `name@version` with optional peer suffixes.
function installedPackages(lock: string): Set<string> {
  const names = new Set<string>();
  for (const line of lock.split('\n')) {
    const m = /^ {2}'?(\/?@?[^@'\s(:]+)@[^:'(\s]+/.exec(line);
    if (m) names.add(m[1].replace(/^\//, ''));
  }
  return names;
}

const installed = installedPackages(lockfile);

test('the tree carries the Rust pipeline only', () => {
  for (const name of ['rolldown', 'lightningcss']) {
    assert.ok(installed.has(name), `${name} is not installed — the Rust pipeline is incomplete`);
  }
  // `@rollup/*` too: a unplugin-style plugin can pull Rollup's helpers in without Rollup itself.
  const strays = [...installed].filter((n) => n === 'esbuild' || n === 'rollup' || n.startsWith('@rollup/'));
  assert.deepEqual(strays, [], `the JS pipeline is back in the tree: ${strays.join(', ')}`);
});

test('package.json declares the toolchain within its majors', () => {
  const deps = { ...pkg.dependencies, ...pkg.devDependencies };
  // A range's base version: ^, ~ or exact (the repo's convention is ^).
  const base = (range: string) => /^[\^~]?v?(\d+)\.(\d+)(?:\.(\d+))?/.exec(range)?.slice(1).map(Number) ?? [];
  assert.equal(base(deps.vite)[0], 8, `vite: ${deps.vite}`);
  assert.equal(base(deps['@sveltejs/vite-plugin-svelte'])[0], 7, `plugin: ${deps['@sveltejs/vite-plugin-svelte']}`);
  // The plugin's peer floor for Svelte is 5.46.4; the declared range must start at or above it.
  const floor = [5, 46, 4];
  const have = base(deps.svelte);
  assert.ok(have.length >= 2, `svelte: ${deps.svelte}`);
  const below = have.some((v, i) => v < floor[i] && have.slice(0, i).every((x, j) => x === floor[j]));
  assert.ok(!below, `svelte ${deps.svelte} is below the plugin's floor 5.46.4`);
});

test('the build names its toolchain', () => {
  const out = execFileSync(process.execPath, [join(ui, 'node_modules', 'vite', 'bin', 'vite.js'), '--version'], { cwd: ui, encoding: 'utf8' }).trim();
  const major = Number(/(\d+)\./.exec(out)?.[1]);
  assert.ok(major >= 8, `vite --version said ${out}`);
});
