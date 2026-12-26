import { expect, test } from './helpers' // the hermetic preferences daemon: a spec that skips the helpers reaches the LIVE daemon through the dev proxy;
import type { Page } from '@playwright/test';

// The knowledge map window (knowledge-graph D): the force-directed graph as
// the desktop opens it (#botworks-graph=<token>). The payload is stubbed the
// way the sibling specs stub their routes — the window is a read-only view
// over GET /api/knowledge/graph, the entity dossier, the type and the
// relationship detail. What is asserted is what an operator sees: nodes and
// edges drawn, search selecting, the inspector's detail set, filters
// hiding, the export firing.

const entity = (id: string, name: string, type: string, over: Record<string, unknown> = {}) => ({
  id, type, name, normalized_name: name.toLowerCase(), confidence: 0.5, mention_count: 1, realm: 'user', ontology_type: type, ...over,
});
const edge = (id: string, from: string, to: string, type: string, over: Record<string, unknown> = {}) => ({
  id, from, to, type, confidence: 0.9, provenance: { source: 'distiller', session_id: 's1' }, created_at: '2026-12-20T00:00:00Z',
  support: 2, basis: { stated: 2 }, first_supported_at: '2026-12-19T00:00:00Z', last_supported_at: '2026-12-20T00:00:00Z', type_status: 'accepted', realm: 'user', ...over,
});
const acme = entity('ent_acme', 'Acme', 'organization', { aliases: ['Acme Corp'], visible_in: ['user'] });
const pnpm = entity('ent_pnpm', 'pnpm', 'tool');
const vim = entity('ent_vim', 'Vim', 'tool');
const lone = entity('ent_lone', 'Lone', 'place', { realm: 'ward:market-watcher' });

const payload = () => ({
  items: [
    { ...acme, degree_in: 0, degree_out: 2, records: 2 },
    { ...pnpm, degree_in: 1, degree_out: 1, records: 1 },
    { ...vim, degree_in: 2, degree_out: 0, records: 1 },
    { ...lone, degree_in: 0, degree_out: 0, records: 0 },
  ],
  relationships: [edge('r1', 'ent_acme', 'ent_pnpm', 'uses'), edge('r2', 'ent_acme', 'ent_vim', 'uses', { confidence: 0.7, basis: { implied: 1 } })],
  stats: { entities: 4, relationships: 2, isolated: 1, by_type: { organization: 1, tool: 2, place: 1 }, by_realm: { user: 3, 'ward:market-watcher': 1 }, by_basis: { stated: 1, implied: 1 }, proposals_pending: 1, dead_lettered_sessions: 6 },
});

// `hold` keeps the graph's answer until the test releases it — the LIVE ordering:
// against a real daemon the fetch answers AFTER the window has been measured,
// which is the sequence the first renderer got wrong (it drew every node at
// the origin). A stub that answers instantly never exercises it.
async function openWindow(page: Page, hold?: { promise: Promise<void>; release: () => void }, beforeGoto?: () => Promise<void>) {
  // The window's reads: the graph, then (on selection) the dossier, the type and the relationship.
  await page.route((url) => url.pathname === '/healthz', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ status: 'ok' }) }));
  await page.route((url) => url.pathname.startsWith('/api/') && !url.pathname.endsWith('/healthz'), (route) => route.fulfill({ status: 200, contentType: 'application/json', body: '{}' }));
  await page.route((url) => url.pathname === '/api/knowledge/graph', async (route) => {
    if (hold) await hold.promise;
    const limit = Number(new URL(route.request().url()).searchParams.get('limit') ?? '0');
    const p = payload();
    if (limit > 0) p.items = p.items.slice(0, limit); // the daemon keeps the most connected; stats stay full
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(p) });
  });
  await page.route((url) => url.pathname.startsWith('/api/knowledge/entities/'), (route) => {
    const id = decodeURIComponent(route.request().url().split('/api/knowledge/entities/')[1].split('?')[0]);
    if (id.endsWith('/duplicates')) return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: [] }) }); // no candidate unless a test says so
    if (route.request().method() !== 'GET') return route.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ code: 'internal', message: 'the window never merges unless a test stubs it' }) });
    const node = payload().items.find((n) => n.id === id) ?? acme;
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({
      entity: node,
      records: { items: [{ id: 'mem_1', kind: 'fact', subject: 'user', content: 'Acme uses pnpm for every repository', confidence: 0.9, status: 'active', provenance: { source: 'distiller', session_id: 's1' }, mention_count: 2, created_at: '2026-12-19T00:00:00Z', updated_at: '2026-12-20T00:00:00Z' }] },
      neighborhood: { entities: [pnpm, vim], relationships: payload().relationships },
    }) });
  });
  await page.route((url) => url.pathname.startsWith('/api/knowledge/types/'), (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({
      type: { id: 'entity:organization', kind: 'entity', key: 'organization', name: 'organization', definition: 'A company, team, institution or other group.', aliases: ['org'], parent_key: '', status: 'accepted', origin: 'seed', support: 0, usage: 1, revision: 1, created_at: '2026-12-20T00:00:00Z', updated_at: '2026-12-20T00:00:00Z' },
      proposals: [],
    }) })
  );
  await page.route((url) => url.pathname.startsWith('/api/knowledge/relationships/'), (route) => {
    const e = payload().relationships[0];
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({
      relationship: e, type_definition: 'X uses Y as a tool or a dependency.', truncated: false,
      contributions: [{ id: 'c1', provenance: { source: 'distiller', session_id: 's1' }, basis: 'stated', asserted_from: 'ent_acme', asserted_to: 'ent_pnpm', record_ids: ['mem_1'], created_at: '2026-12-20T00:00:00Z' }],
    }) });
  });
  // A test's own stubs register here — after the window's, because the last registered route wins.
  if (beforeGoto) await beforeGoto();
  await page.goto('/#botworks-graph=test-token');
}

test('@scenario:knowledge.graph the knowledge map window draws the graph, searches, inspects, filters and exports', async ({ page }) => {
  await openWindow(page);
  // The route itself, as the web client calls it: the full payload, the bound, the typed 400 over it.
  const route = await page.evaluate(async () => {
    const full = await fetch('/api/knowledge/graph').then((r) => r.json());
    const bounded = await fetch('/api/knowledge/graph?limit=2').then((r) => r.json());
    return { full: full.items.length, bounded: bounded.items.length, statsFull: full.stats.entities };
  });
  expect(route).toEqual({ full: 4, bounded: 2, statsFull: 4 });
  const map = page.getByRole('group', { name: 'Knowledge graph map' });
  await expect(map).toBeVisible();
  // The stats strip over the FULL graph, honest about the dead letters.
  await expect(page.getByText('4 entities · 2 relationships · 3 types · 1 isolated · 6 sessions dead-lettered')).toBeVisible();

  // Four nodes as focusable, named buttons; two edges with the audit trail as their dash (stated solid, implied dashed).
  const nodes = map.locator('[data-node]');
  await expect(nodes).toHaveCount(4);
  await expect(nodes.first()).toHaveAttribute('aria-label', /Acme — organization — 2 relationships, 2 records/);
  const edges = map.locator('path.edge');
  await expect(edges).toHaveCount(2);
  await expect(edges.nth(0)).not.toHaveAttribute('stroke-dasharray', /.+/);
  await expect(edges.nth(1)).toHaveAttribute('stroke-dasharray', '6 3');

  // The legend: a type with its count, a chip that filters.
  const legend = page.getByRole('complementary', { name: 'Legend and filters' });
  await expect(legend.getByRole('button', { name: /tool\s*2/ })).toBeVisible();
  // An empty set means "all"; the first press filters TO that type, the second clears it.
  await legend.getByRole('button', { name: /tool\s*2/ }).click();
  await expect(nodes).toHaveCount(2); // only the tools
  await expect(map.locator('path.edge')).toHaveCount(0); // both fixture edges run through Acme: gone with it
  await legend.getByRole('button', { name: /tool\s*2/ }).click();
  await expect(nodes).toHaveCount(4);
  await page.getByLabel('Hide isolated').check();
  await expect(nodes).toHaveCount(3); // the lone place goes
  await page.getByLabel('Hide isolated').uncheck();
  await expect(nodes).toHaveCount(4);

  // Search by alias selects; the inspector shows graphify's detail set.
  const search = page.getByRole('searchbox', { name: 'Find an entity' });
  await search.fill('corp');
  await page.getByRole('option').filter({ hasText: 'Acme' }).first().click({ timeout: 5000 });
  const inspector = page.getByRole('complementary', { name: 'Acme' });
  await expect(inspector).toBeVisible();
  await expect(inspector.getByText('A company, team, institution or other group.')).toBeVisible(); // the type's definition
  await expect(inspector.getByText('2 out · 0 in')).toBeVisible();
  await expect(inspector.getByRole('heading', { name: 'Connected to' })).toBeVisible();
  await expect(inspector.getByRole('button', { name: /pnpm/ })).toBeVisible(); // the neighbour row, not the record that mentions it
  await expect(inspector.getByText('Acme uses pnpm for every repository')).toBeVisible(); // a record behind it
  // The relationship opens: the verb, its definition, the contributions.
  await inspector.getByRole('button', { name: /^uses/ }).first().click({ timeout: 5000 });
  await expect(page.getByRole('complementary', { name: /Relationship uses/ })).toBeVisible({ timeout: 5000 }).catch(async (e) => {
    const all = await page.locator('aside').evaluateAll((els) => els.map((el) => `${el.className}::${el.getAttribute('aria-label')}`));
    throw new Error(`edge panel did not appear; asides: ${all.join(' | ')} — ${e.message}`);
  });
  const rel = page.getByRole('complementary', { name: /Relationship uses/ });
  await expect(rel.getByText('X uses Y as a tool or a dependency.')).toBeVisible();
  await expect(rel.getByText(/2 sessions · 2 stated/)).toBeVisible();
  await expect(rel.getByText(/never a probability/)).toBeVisible();

  // Escape closes the inspector; the export downloads an SVG.
  await page.keyboard.press('Escape');
  await expect(inspector).toHaveCount(0);
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Export the map as SVG' }).click();
  expect((await download).suggestedFilename()).toBe('botworks-knowledge-graph.svg');
});

test('the map reads with the keyboard: arrows move between nodes, Enter opens, Escape clears', async ({ page }) => {
  await openWindow(page);
  const nodes = page.getByRole('group', { name: 'Knowledge graph map' }).locator('[data-node]');
  await expect(nodes).toHaveCount(4);
  await nodes.first().focus();
  await expect(nodes.first()).toBeFocused();
  await page.keyboard.press('ArrowRight'); // somewhere to the right
  const focused = page.locator('[data-node]:focus');
  await expect(focused).toHaveCount(1);
  await expect(focused).not.toHaveAttribute('data-id', 'ent_acme');
  await page.keyboard.press('Enter');
  const inspector = page.locator('aside.inspector');
  await expect(inspector).toHaveCount(1);
  await page.keyboard.press('Escape');
  await expect(inspector).toHaveCount(0);
});

test('the graph answering after the window is measured still lays out and fits — the live ordering the first renderer got wrong', async ({ page }) => {
  let release!: () => void;
  const promise = new Promise<void>((resolve) => { release = resolve; });
  await openWindow(page, { promise, release });
  // The window is up with its viewport laid out, and still waiting for the graph:
  // the stage (and the map) mounts only once the payload exists.
  await expect(page.getByText('Reading the graph…')).toBeVisible();
  const size = await page.locator('.window').evaluate((el) => [el.clientWidth, el.clientHeight]);
  expect(size[0]).toBeGreaterThan(400); // the window has its size BEFORE the payload arrives
  release(); // now the daemon answers — as the real one does, after the measure
  const map = page.getByRole('group', { name: 'Knowledge graph map' });
  await expect(map).toBeVisible();
  const nodes = map.locator('[data-node]');
  await expect(nodes).toHaveCount(4);
  // Laid out, not stacked at the origin: the nodes' translate coordinates differ.
  await expect.poll(async () => {
    const at = await nodes.evaluateAll((els) => els.map((g) => g.getAttribute('transform')));
    return new Set(at).size;
  }, { timeout: 10000 }).toBe(4);
  // Fitted into view: the group carries a non-identity transform once the layout has a shape.
  await expect.poll(async () => (await page.locator('svg[role=application] > g').getAttribute('transform')) ?? '', { timeout: 10000 }).toContain('scale(');
});

// @scenario:knowledge.merge — the operator's merge, from the inspector (B1 v3): the rows that
// answer to an entity's spellings are listed with the spelling they share; "Merge into this…"
// asks for a confirmation (a row is deleted); the confirm folds the duplicate INTO the
// selected entity — the request carries the selected id as the survivor — and the outcome is
// reported. A refusal is reported too, never swallowed.
test('@scenario:knowledge.merge the inspector lists an entity\'s duplicates and merges one into it, after a confirmation', async ({ page }) => {
  const twin = entity('ent_acme_twin', 'Acme Corporation', 'organization', { aliases: ['Acme'], visible_in: ['user'] });
  let merged: { path: string; body: unknown } | undefined;
  let refuse = false;
  await openWindow(page, undefined, async () => {
    await page.route((url) => url.pathname.endsWith('/duplicates'), (route) =>
      route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: [{ entity: twin, shared: ['Acme'] }] }) }));
    await page.route('**/merge', (route) => {
      merged = { path: new URL(route.request().url()).pathname, body: route.request().postDataJSON() };
      if (refuse) return route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ code: 'conflict', message: 'the folded row changed under the merge' }) });
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ into: 'ent_acme', folded: 'ent_acme_twin', records: 3, edges: 1, dropped_edges: 1, aliases: 0 }) });
    });
  });
  const search = page.getByRole('searchbox', { name: 'Find an entity' });
  await search.fill('corp');
  await page.getByRole('option').filter({ hasText: 'Acme' }).first().click({ timeout: 5000 });
  const inspector = page.getByRole('complementary', { name: 'Acme' });
  const duplicates = inspector.getByRole('region', { name: 'Possible duplicates' });
  await expect(duplicates.getByText('Acme Corporation')).toBeVisible();
  await expect(duplicates.getByText('shares Acme')).toBeVisible();
  // Nothing is sent without a confirmation.
  await duplicates.getByRole('button', { name: 'Merge into this…' }).click();
  expect(merged).toBeUndefined();
  await duplicates.getByRole('button', { name: 'Confirm: fold Acme Corporation into Acme' }).click();
  await expect(inspector.getByRole('status')).toHaveText('Merged Acme Corporation into this: 3 records, 1 edge, 1 dropped (it joined the two) moved.');
  expect(merged).toEqual({ path: '/api/knowledge/entities/ent_acme_twin/merge', body: { into: 'ent_acme' } });
  // A refusal is reported, not swallowed.
  refuse = true;
  await duplicates.getByRole('button', { name: 'Merge into this…' }).click();
  await duplicates.getByRole('button', { name: 'Confirm: fold Acme Corporation into Acme' }).click();
  await expect(inspector.getByRole('status')).toHaveText('Not merged: the folded row changed under the merge');
});

test('the galaxy grammar: a realm is a sun, a type a ring, a body its records with its marks; Field is a toggle away; the state filter keeps what is in a state', async ({ page }) => {
  // Vim gains the dream's marks: one stale record (of one) and two open proposals naming it.
  await openWindow(page, undefined, async () => {
    const p = payload();
    Object.assign(p.items.find((n) => n.id === 'ent_vim')!, { stale_records: 1, proposed_records: 2 });
    await page.route((url) => url.pathname === '/api/knowledge/graph', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(p) }));
  });
  const map = page.getByRole('group', { name: 'Knowledge graph map' });
  // Orbits is what the window opens in: two systems — the user realm and the ward — each a sun with its rings.
  await expect(page.getByRole('button', { name: 'Orbits' })).toHaveAttribute('aria-pressed', 'true');
  const guides = map.locator('g.guides');
  await expect(guides.locator('g.system')).toHaveCount(2);
  await expect(guides.getByText('user', { exact: true })).toBeVisible();
  await expect(guides.getByText('ward · market-watcher')).toBeVisible();
  await expect(guides.locator('circle.ring-guide')).toHaveCount(3);
  await expect(guides.locator('circle.ring-guide.dashed')).toHaveCount(0); // nothing untyped in this fixture
  const nodes = map.locator('[data-node]');
  await expect(nodes).toHaveCount(4);
  // A body is its records: Acme (two) is larger than Lone (none).
  const radius = (id: string) => map.locator(`[data-node][data-id="${id}"] circle.dot`).getAttribute('r').then((v) => Number(v));
  expect(await radius('ent_acme')).toBeGreaterThan(await radius('ent_lone'));
  // The two tools sit on one ring round the user sun — read from the DOM's own numbers.
  const sun = await guides.locator('g.system').first().locator('circle.core').evaluate((el) => ({ x: Number(el.getAttribute('cx')), y: Number(el.getAttribute('cy')) }));
  const at = (id: string) => map.locator(`[data-node][data-id="${id}"]`).getAttribute('transform').then((t) => (t ?? '').match(/translate\(([-\d.]+),([-\d.]+)\)/)!.slice(1).map(Number) as [number, number]);
  const dist = async (id: string) => { const [x, y] = await at(id); return Math.hypot(x - sun.x, y - sun.y); };
  expect(Math.abs((await dist('ent_vim')) - (await dist('ent_pnpm')))).toBeLessThan(0.5);
  expect(await dist('ent_acme')).toBeLessThan(await dist('ent_vim')); // the organization ring is inside the tool ring
  // The marks: a stale record is a ring filled to its share (whole here: one of one); an open proposal a ring above the body.
  const vim = map.locator('[data-node][data-id="ent_vim"]');
  await expect(vim).toHaveClass(/stale/);
  await expect(vim).toHaveClass(/proposed/);
  await expect(vim.locator('circle.stale-arc')).toHaveCount(1);
  await expect(vim.locator('circle.proposal')).toHaveCount(1);
  // The default realm is not named in a body's label (only a ward is); the states follow the legend's order.
  await expect(vim).toHaveAttribute('aria-label', 'Vim — tool — 2 relationships, 1 record — Proposal open, Has stale records');
  await expect(map.locator('[data-node][data-id="ent_lone"]')).toHaveAttribute('aria-label', 'Lone — place in ward:market-watcher — 0 relationships, 0 records — Isolated');
  // Field is a toggle away: the systems go, the bodies stay.
  await page.getByRole('button', { name: 'Field' }).click();
  await expect(guides).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Orbits' })).toHaveAttribute('aria-pressed', 'false');
  await expect(nodes).toHaveCount(4);
  await page.getByRole('button', { name: 'Orbits' }).click();
  await expect(guides.locator('g.system')).toHaveCount(2);
  // The state filter keeps a body that is in the chosen state.
  const legend = page.locator('aside.legend');
  await legend.getByRole('button', { name: 'Isolated' }).click();
  await expect(nodes).toHaveCount(1);
  await expect(map.locator('[data-node][data-id="ent_lone"]')).toBeVisible();
  await legend.getByRole('button', { name: 'Isolated' }).click();
  await legend.getByRole('button', { name: 'Has stale records' }).click();
  await expect(nodes).toHaveCount(1);
  await expect(vim).toBeVisible();
  await legend.getByRole('button', { name: 'Has stale records' }).click();
  await expect(nodes).toHaveCount(4);
  // A mouse click on a body selects it — and the inspector says where the body is on the map. (The background used to sit
  // ABOVE the bodies and swallowed every click; selection only ever worked through search and the keyboard.)
  await map.locator('[data-node][data-id="ent_acme"]').click();
  await expect(page.locator('aside.inspector')).toContainText('user › organization ring');
  // A click on empty canvas clears the selection — the background's own job.
  const corner = await map.boundingBox();
  await page.mouse.click(corner!.x + 12, corner!.y + 12);
  await expect(page.locator('aside.inspector')).toHaveCount(0);
});
