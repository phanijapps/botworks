// The web half of two-sided client conformance (cli-foundation D-L4 /
// tasks 2.5): every manifest id that lists the web client is tagged
// `@scenario:<id>` in at least one Playwright test title, and every tag
// names a manifest id. The Go half is
// daemon/apiconformance/scenarios_test.go (every id has a
// scenario). The manifest is the contract's companion:
// contracts/conformance-scenarios.json.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const manifestPath = join(here, '..', '..', '..', '..', 'contracts', 'conformance-scenarios.json');

type Manifest = { scenarios: { id: string; clients: string[] }[]; gaps: { id: string }[] };
const manifest = JSON.parse(readFileSync(manifestPath, 'utf8')) as Manifest;

/** Every `@scenario:<id>` tag in every Playwright test title. */
function tags(): { id: string; file: string; title: string }[] {
  const out: { id: string; file: string; title: string }[] = [];
  for (const f of readdirSync(join(here, '..')).filter((n) => n.endsWith('.spec.ts'))) {
    const src = readFileSync(join(here, '..', f), 'utf8');
    for (const m of src.matchAll(/\btest\(\s*(['"`])((?:\\.|(?!\1).)+)\1/g)) {
      for (const t of m[2].matchAll(/@scenario:([a-z0-9.\-]+)/g)) out.push({ id: t[1], file: f, title: m[2] });
    }
  }
  return out;
}

test('the manifest parses, ids are unique, and no scenario lists an unknown client', () => {
  const ids = manifest.scenarios.map((s) => s.id);
  assert.equal(new Set(ids).size, ids.length, 'duplicate scenario ids');
  for (const s of manifest.scenarios) for (const c of s.clients) assert.ok(['cli', 'web'].includes(c), `${s.id}: unknown client ${c}`);
  const gids = manifest.gaps.map((g) => g.id);
  assert.equal(new Set(gids).size, gids.length, 'duplicate gap ids');
});

test('every web scenario id is tagged @scenario:<id> in at least one Playwright title', () => {
  const tagged = new Set(tags().map((t) => t.id));
  const web = manifest.scenarios.filter((s) => s.clients.includes('web')).map((s) => s.id);
  const missing = web.filter((id) => !tagged.has(id));
  assert.deepEqual(missing, [], `web scenarios without a Playwright tag: ${missing.join(', ')} — add '@scenario:<id>' to a test title`);
});

test('every @scenario tag names a manifest id', () => {
  const known = new Set(manifest.scenarios.map((s) => s.id));
  const unknown = tags().filter((t) => !known.has(t.id));
  assert.deepEqual(unknown.map((t) => `${t.id} (${t.file})`), [], 'tags naming no manifest id');
});

test('cli-only scenarios are exactly the ones the web client cannot exercise', () => {
  const cliOnly = manifest.scenarios.filter((s) => s.clients.includes('cli') && !s.clients.includes('web')).map((s) => s.id).sort();
  // These scenarios are exercised only by the CLI. Backend-only scenarios have no clients.
  // memory.dream: the daemon route is proven by the Go scenario; the web client has no
  // "Dream now" affordance yet, so it claims no web coverage (a reviewer found it did).
  // chat.cached-tokens: a usage count on the answer row, proven through the generated
  // client; the UI does not show it yet (S0 records it — docs/architecture/design/
  // skills-decision-model-s0.md). chat.skill-load: a verb behind the shell tool, proven through
  assert.deepEqual(cliOnly, ['chat.cached-tokens', 'chat.send.provider-failure', 'chat.skill-load', 'chat.skill-read', 'chat.skill-run', 'chat.skill-suggest', 'events.unknown-session', 'health', 'research.skill-load', 'sessions.cursor', 'sessions.get', 'transcript.paging', 'wards.list']);
});
