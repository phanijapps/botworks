import { test, expect, type Page } from './helpers';
import AxeBuilder from '@axe-core/playwright';

// The memory browse surface over the contract (memory-browse;
// @scenario:memory.search and @scenario:knowledge.entities for the web
// client): the Memory view's Search pane (the agent's recall as cards with
// provenance, "Open session" only for a resolvable session, the history
// expander, the refine prompt), the Graph pane (browse, the root `other`,
// a centred dossier with its neighbourhood list, keyboard traversal, back),
// the entity chip → Graph, and the honest states. Route-mocked daemon.

const NOW = '2026-11-30T12:00:00Z';

const record = (over: Record<string, unknown> = {}) => ({
  id: 'mem_1', kind: 'fact', subject: 'user', content: 'Uses pnpm as the package manager', tags: ['user.tooling'], confidence: 0.95, status: 'active',
  provenance: { source: 'distiller', session_id: 'sess_3f' }, mention_count: 4, created_at: NOW, updated_at: NOW, entities: ['ent_1'], ...over,
});
const HIT = { record: record(), score: 0.42, lanes: ['keyword', 'vector'] };
const HIT2 = { record: record({ id: 'mem_2', kind: 'preference', content: 'Prefers concise answers with code examples', tags: ['user.communication'], provenance: { source: 'agent', agent_id: 'researcher' }, entities: [] }), score: 0.3, lanes: ['keyword'] };
const PNPM = { id: 'ent_1', type: 'tool', ontology_type: 'tool', name: 'pnpm', normalized_name: 'pnpm', aliases: ['pnpm'], confidence: 0.7, mention_count: 3 };
const ACME = { id: 'ent_3', type: 'organization', name: 'Acme', normalized_name: 'acme', confidence: 0.7, mention_count: 1 };
const SUMMARY = { support: 1, basis: { stated: 1 }, first_supported_at: '2026-11-30T12:00:00Z', last_supported_at: '2026-11-30T12:00:00Z', type_status: 'accepted' } as const;
const USES = { id: 'r1', from: 'ent_3', to: 'ent_1', type: 'uses', confidence: 0.9, provenance: { source: 'distiller', session_id: 'seed-session-1' }, created_at: '2026-11-30T12:00:00Z', ...SUMMARY };
const LEGACY = { id: 'r3', from: 'ent_1', to: 'ent_3', type: 'legacy_verb', confidence: 0.3, provenance: { source: 'distiller', session_id: 'seed-session-2' }, created_at: '2026-11-30T12:00:00Z', support: 1, basis: { unrecorded: 1 }, first_supported_at: '2026-11-30T12:00:00Z', last_supported_at: '2026-11-30T12:00:00Z', type_status: 'unregistered' }; // a label the registry never knew
const SPONSORS = { id: 'r2', from: 'ent_3', to: 'ent_1', type: 'sponsors', confidence: 0.5, provenance: { source: 'distiller', session_id: 'seed-session-1' }, created_at: '2026-11-30T12:00:00Z', ...SUMMARY, type_status: 'retired' }; // a parallel edge: two verbs, one neighbour; a retired verb in use

function dossier(entity: Record<string, unknown>, entities: Record<string, unknown>[], relationships: Record<string, unknown>[], records: Record<string, unknown>[] = []) {
  return { entity, records: { items: records }, neighborhood: { entities, relationships } };
}

export async function mockDaemon(page: Page, opts: { health?: 'on' | 'off' | 'down'; records?: 'ok' | 'empty' | 'down' | 'error' } = {}) {
  await page.route((url) => url.pathname.startsWith('/api/') || url.pathname === '/healthz', (route) => route.abort('failed'));
  await page.route('**/api/models', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ provider: 'zai', id: 'glm-5.3' }], refreshed_at: { zai: NOW } }) }));
  await page.route('**/api/chat/default-model', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ model: 'zai/glm-5.3' }) }));
  await page.route('**/api/sessions?limit=100', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ sessions: [
    { id: 'default', type: 'chat', status: 'completed', updated_at: NOW },
    { id: 'sess_3f', type: 'research', status: 'completed', title: 'Tooling notes', updated_at: NOW }, // resolvable → "Open session"
  ], truncated: false }) }));
  await page.route('**/api/wards', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ wards: [] }) }));
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [], next_cursor: 0, truncated: false }) }));
  const health = opts.health ?? 'on';
  if (health === 'down') await page.route((url) => url.pathname === '/healthz', (route) => route.abort('failed'));
  else await page.route((url) => url.pathname === '/healthz', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ service: 'zbotd', status: 'ok', version: 'test', memory: { embeddings: { model: 'bge-small-en-v1.5', producer: health === 'on' ? 'on' : 'off', reason: health === 'on' ? '' : 'cold_cache', pending: 0 } } }) }));
  const records = opts.records ?? 'ok';
  await page.route((url) => url.pathname === '/api/memory/records', (route) => {
    if (records === 'down') return route.abort('failed');
    if (records === 'error') return route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ code: 'invalid_input', message: 'parameter q must be 1–512 characters, not blank' }) });
    const q = new URL(route.request().url()).searchParams.get('q') ?? '';
    if (records === 'empty' || !/package/.test(q)) return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: [] }) });
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: [HIT, HIT2] }) });
  });
  await page.route((url) => url.pathname === '/api/memory/records/mem_1/history', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: [record({ id: 'mem_0', content: 'Uses npm', status: 'superseded', superseded_by: 'mem_1', created_at: '2026-11-01T10:00:00Z' }), record()], truncated: false }) }));
  await page.route((url) => url.pathname === '/api/knowledge/entities', (route) => {
    const u = new URL(route.request().url());
    const items = u.searchParams.get('type') === 'other' ? [] : (u.searchParams.get('q') ?? '').startsWith('ac') ? [ACME] : [PNPM, ACME];
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items }) });
  });
  await page.route((url) => url.pathname === '/api/knowledge/entities/ent_1', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(dossier(PNPM, [PNPM, ACME], [USES, SPONSORS, LEGACY], [record()])) }));
  await page.route((url) => url.pathname === '/api/knowledge/entities/ent_3', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(dossier(ACME, [PNPM, ACME], [USES])) }));
  await page.route((url) => url.pathname === '/api/knowledge/entities/ent_nope', (route) => route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ code: 'not_found', message: 'entity ent_nope does not exist' }) }));
}

export async function openMemory(page: Page) {
  await page.goto('/');
  await page.getByRole('button', { name: 'Memory', exact: true }).click();
  return page.getByRole('region', { name: 'Memory' });
}

test('@scenario:memory.search the Search pane shows the agent\'s recall as cards with provenance, history and the refine prompt', async ({ page }) => {
  await mockDaemon(page);
  const view = await openMemory(page);
  await expect(view.getByTestId('recall-state')).toContainText('semantic recall: on');
  await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package manager');
  const cards = view.getByRole('article');
  await expect(cards).toHaveCount(2);
  await expect(cards.first()).toContainText('fact');
  await expect(cards.first()).toContainText('high confidence (0.95)');
  await expect(cards.first()).toContainText('distilled from sess_3f');
  await expect(cards.first()).toContainText('Open session'); // the session is in the roster
  await expect(cards.first().getByText('keyword')).toBeHidden();
  await cards.first().getByText('Why this matched').click();
  await expect(cards.first().getByText('keyword')).toBeVisible();
  await expect(cards.nth(1)).toContainText('learned by researcher');
  await expect(cards.nth(1).getByRole('button', { name: 'Open session' })).toHaveCount(0); // no session to open
  // the history expander: the chain, oldest first, superseded marked
  await cards.first().getByRole('button', { name: /history/ }).click();
  await expect(cards.first().getByRole('list', { name: 'Revision chain, oldest first' }).getByRole('listitem')).toHaveCount(2); // the whole chain
  await expect(cards.first().getByRole('list', { name: 'Revision chain, oldest first' }).getByRole('listitem').first()).toContainText('Uses npm');
  await expect(cards.first()).toContainText('superseded');
  // "Open session" goes to that session
  await cards.first().getByRole('button', { name: 'Open session' }).click();
  await expect(page.getByRole('button', { name: /Tooling notes/ })).toHaveAttribute('aria-current', 'true');
});

test('@scenario:memory.search filters narrow the recall and a full page says so', async ({ page }) => {
  await mockDaemon(page);
  const view = await openMemory(page);
  const params: string[] = [];
  await page.route((url) => url.pathname === '/api/memory/records', (route) => {
    params.push(new URL(route.request().url()).search);
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: Array.from({ length: 20 }, (_, i) => ({ ...HIT, record: record({ id: `mem_${i}` }) })) }) });
  });
  await view.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package manager');
  await view.locator('summary', { hasText: 'Filters' }).click();
  await view.getByRole('checkbox', { name: 'fact' }).check();
  await view.getByRole('checkbox', { name: 'preference' }).check();
  await expect.poll(() => params.some((p) => p.includes('kinds=fact%2Cpreference'))).toBe(true);
  await expect(view.getByText('Top 20 shown — refine to narrow.')).toBeVisible();
});

test('@scenario:knowledge.entities the Graph pane browses, filters by root, centres, and traverses by keyboard', async ({ page }) => {
  await mockDaemon(page);
  const view = await openMemory(page);
  await view.getByRole('tab', { name: 'Connections' }).click();
  const listing = view.getByRole('list', { name: 'Entities' });
  await expect(listing.getByRole('button')).toHaveCount(2);
  await expect(listing).toContainText('pnpm');
  // the root `other` — how the unclassified entities are found
  await view.getByRole('combobox', { name: 'Root' }).selectOption('other');
  await expect(view.getByText('No entities match the root other.')).toBeVisible();
  await view.getByRole('combobox', { name: 'Root' }).selectOption('');
  // centre on pnpm: header, status line, the neighbour list, the records
  await listing.getByRole('button', { name: /pnpm/ }).click();
  await expect(view.getByRole('heading', { name: 'pnpm', exact: true })).toBeVisible();
  await expect(view.getByText('Centred on pnpm (tool), 1 neighbour')).toBeVisible();
  const neighbours = view.getByRole('list', { name: 'Neighbours' });
  await expect(neighbours.locator('.neighbour')).toHaveCount(1); // ONE neighbour row: both verbs grouped under Acme (its two chips are the evidence entries)
  await expect(neighbours.locator('.chip.rel')).toHaveCount(3); // uses, sponsors (retired), legacy_verb (unregistered)
  await expect(neighbours).toContainText('Acme');
  await expect(neighbours).toContainText('uses, sponsors');
  await expect(view.locator('svg.neighbourhood .node')).toHaveCount(1); // one node per entity
  await expect(view.locator('svg.neighbourhood .edge')).toHaveCount(3); // one edge per relationship
  await expect(view.getByRole('region', { name: 'Records referencing pnpm' })).toContainText('Uses pnpm as the package manager');
  // keyboard only: ↓ into the list, Enter opens Acme (re-centres, focus follows), Backspace goes back
  await page.keyboard.press('ArrowDown');
  await expect(neighbours.locator('.neighbour')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(view.getByRole('heading', { name: 'Acme', exact: true })).toBeVisible();
  await expect(view.getByRole('group', { name: 'Centred entity' })).toBeFocused();
  await expect(view.getByText('Centred on Acme (organization), 1 neighbour')).toBeVisible();
  await page.keyboard.press('Backspace');
  await expect(view.getByRole('heading', { name: 'pnpm', exact: true })).toBeVisible();
  // the SVG mirrors the list and is hidden from assistive technology
  await expect(view.locator('svg.neighbourhood[data-anchor="pnpm"]')).toHaveAttribute('aria-hidden', 'true');
  // back at the root: the listing returns and takes focus
  await view.getByRole('button', { name: '← all entities' }).click();
  await expect(view.getByRole('list', { name: 'Entities' })).toBeVisible();
  await expect(view.getByRole('searchbox', { name: 'Find an entity' })).toBeFocused();
});

test('@scenario:knowledge.entities a record\'s entity chip centres the Graph pane on it', async ({ page }) => {
  await mockDaemon(page);
  const view = await openMemory(page);
  await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package manager');
  await view.getByRole('article').first().getByRole('button', { name: 'ent_1' }).click();
  await expect(view.getByRole('tab', { name: 'Connections' })).toHaveAttribute('aria-selected', 'true');
  await expect(view.getByRole('heading', { name: 'pnpm', exact: true })).toBeVisible();
});

test('the Memory view states are explicit: no match, daemon unreachable, an HTTP error, recall off, unknown', async ({ page }) => {
  await mockDaemon(page, { records: 'empty', health: 'off' });
  let view = await openMemory(page);
  await expect(view.getByTestId('recall-state')).toContainText('semantic recall off (cold_cache)');
  await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('nothing here');
  await expect(view.getByText(/No memories match “nothing here”/)).toBeVisible();
  await view.locator('summary', { hasText: 'Filters' }).click();
  await view.getByRole('checkbox', { name: 'fact' }).check();
  await expect(view.getByText(/No memories match “nothing here” with kinds fact/)).toBeVisible();
  await view.getByRole('status').getByRole('button', { name: 'Clear filters' }).click();
  await expect(view.getByText(/No memories match “nothing here”\./)).toBeVisible();

  await page.unrouteAll({ behavior: 'wait' });
  await mockDaemon(page, { records: 'down', health: 'down' });
  view = await openMemory(page);
  await expect(view.getByTestId('recall-state')).toHaveText('semantic recall: unknown');
  await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package manager');
  await expect(view.getByRole('alert')).toContainText('daemon unreachable');
  await expect(view.getByRole('button', { name: 'retry' })).toBeVisible();
  // a health answer WITHOUT an embeddings status is unknown too — never "off"
  await page.unrouteAll({ behavior: 'wait' });
  await mockDaemon(page);
  await page.route((url) => url.pathname === '/healthz', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ service: 'zbotd', status: 'ok', version: 'test' }) }));
  view = await openMemory(page);
  await expect(view.getByTestId('recall-state')).toHaveText('semantic recall: unknown');
  // a failed refresh keeps the previous results and says so; the stamp did not move
  await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package manager');
  await expect(view.getByRole('article')).toHaveCount(2);
  const stamp = (await view.getByTestId('as-of').textContent()) ?? '';
  await page.route((url) => url.pathname === '/api/memory/records', (route) => route.abort('failed'));
  await view.getByRole('button', { name: 'Refresh' }).click();
  await expect(view.getByRole('alert')).toContainText('Could not refresh — showing the previous results');
  await expect(view.getByRole('article')).toHaveCount(2);
  await expect(view.getByTestId('as-of')).toHaveText(stamp);

  await page.unrouteAll({ behavior: 'wait' });
  await mockDaemon(page, { records: 'error' });
  view = await openMemory(page);
  await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package manager');
  await expect(view.getByRole('alert')).toContainText('parameter q must be 1–512 characters');
  await expect(view.getByRole('alert')).not.toContainText('unreachable');
});

test('a stale answer never renders: the newer query owns the pane', async ({ page }) => {
  await mockDaemon(page);
  const view = await openMemory(page);
  let releaseFirst: () => void = () => {};
  const first = new Promise<void>((r) => { releaseFirst = r; });
  let calls = 0;
  await page.route((url) => url.pathname === '/api/memory/records', async (route) => {
    calls += 1;
    const q = new URL(route.request().url()).searchParams.get('q') ?? '';
    if (calls === 1) { await first; } // the slow earlier answer
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: [{ ...HIT, record: record({ id: `mem_${q}`, content: `result for ${q}` }) }] }) });
  });
  let firstStarted: () => void = () => {};
  const started = new Promise<void>((r) => { firstStarted = r; });
  await page.route((url) => url.pathname === '/api/memory/records', async (route) => {
    calls += 1;
    const q = new URL(route.request().url()).searchParams.get('q') ?? '';
    if (calls === 1) { firstStarted(); await first; } // the slow earlier answer — started, held
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: [{ ...HIT, record: record({ id: `mem_${q}`, content: `result for ${q}` }) }] }) });
  });
  await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('pack');
  await started; // the first request is in flight before the second exists
  await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package');
  await expect(view.getByRole('article')).toContainText('result for package');
  releaseFirst();
  await page.waitForTimeout(300);
  await expect(view.getByRole('article')).toHaveCount(1);
  await expect(view.getByText('result for pack', { exact: true })).toHaveCount(0);
});

test('the Memory row works in the rail and in the drawer, and marks itself current', async ({ page }) => {
  await mockDaemon(page);
  await page.goto('/');
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await page.getByRole('button', { name: 'Memory', exact: true }).click();
  await expect(page.getByRole('region', { name: 'Memory' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Memory', exact: true })).toHaveAttribute('aria-current', 'page');
  // Conversations are reached through Chats from a standalone destination.
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await expect(page.getByRole('list', { name: 'Sessions' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Chats', exact: true }).click();
  await page.getByRole('button', { name: /Tooling notes/ }).click();
  await expect(page.getByRole('region', { name: 'Memory' })).toHaveCount(0);
});

test('the Memory view opens from the drawer on a narrow viewport', async ({ page }) => {
  await mockDaemon(page);
  await page.route('**/api/knowledge/relationships/r1?**', (route) => route.fulfill({ json: REL_DETAIL }));
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/');
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  const drawer = page.getByRole('dialog', { name: 'Workspace navigation' });
  await drawer.getByRole('button', { name: 'Memory', exact: true }).click();
  await expect(page.getByRole('region', { name: 'Memory' })).toBeVisible();
  await expect(drawer).toHaveCount(0); // the drawer closed on navigation
  const view = page.getByRole('region', { name: 'Memory' });
  await view.getByRole('tab', { name: 'Connections' }).click();
  await view.getByRole('list', { name: 'Entities' }).getByRole('button', { name: /pnpm/ }).click();
  await expect(view.locator('svg.neighbourhood')).toHaveCount(0); // no graph above the controls by default
  const row = view.getByRole('list', { name: 'Neighbours' }).getByRole('button', { name: /Acme uses/ });
  await view.getByRole('button', { name: 'uses from Acme — evidence' }).click();
  const sheet = view.getByRole('dialog', { name: 'Connection details' });
  await expect(sheet.getByRole('region', { name: 'Relationship evidence' })).toContainText('Acme → pnpm');
  await sheet.getByRole('button', { name: 'Close the inspector' }).focus();
  await page.keyboard.press('Escape');
  await expect(sheet).toHaveCount(0);
  await expect(row).toBeFocused();
});

test('the Memory view passes axe (both panes, centred) in light and dark', async ({ page }) => {
  await mockDaemon(page);
  for (const scheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
    let view = await openMemory(page);
    await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package manager');
    await expect(view.getByRole('article')).toHaveCount(2);
    let audit = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
    expect(audit.violations.map((v) => v.id), scheme + ' search').toEqual([]);
    await view.getByRole('tab', { name: 'Connections' }).click();
    await view.getByRole('list', { name: 'Entities' }).getByRole('button', { name: /pnpm/ }).click();
    await expect(view.getByRole('heading', { name: 'pnpm', exact: true })).toBeVisible();
    audit = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
    expect(audit.violations.map((v) => v.id), scheme + ' graph').toEqual([]);
    await page.goto('/');
  }
});

test('the search debounces 200 ms and stamps freshness only after the answer lands', async ({ page }) => {
  await mockDaemon(page);
  // count fetch STARTS in-page; hold the answer so the stamp can be watched against it
  await page.addInitScript(() => {
    const w = window as unknown as { __starts: number; __release: () => void };
    w.__starts = 0;
    const orig = window.fetch;
    window.fetch = async (input, init) => {
      if (String(input).includes('/api/memory/records')) {
        w.__starts += 1;
        await new Promise<void>((r) => { w.__release = r; });
      }
      return orig(input, init);
    };
  });
  await page.clock.install({ time: new Date('2026-11-30T11:00:00Z') });
  await page.clock.pauseAt(new Date('2026-11-30T12:00:00Z'));
  await page.goto('/');
  await page.getByRole('button', { name: 'Memory', exact: true }).click();
  const view = page.getByRole('region', { name: 'Memory' });
  const box = view.getByRole('searchbox', { name: 'Search what agents remember' });
  await box.fill('p');
  await box.pressSequentially('ackage', { delay: 0 }); // two inputs within the window
  await page.clock.runFor(199);
  expect(await page.evaluate(() => (window as unknown as { __starts: number }).__starts)).toBe(0); // nothing before the debounce elapses
  await page.clock.runFor(2); // 201 ms: past the debounce, nothing more
  expect(await page.evaluate(() => (window as unknown as { __starts: number }).__starts)).toBe(1); // ONE request for the settled query — counted in-page, synchronously at the fetch call
  await expect(view.getByRole('article')).toHaveCount(0); // its answer is held…
  await expect(view.getByTestId('as-of')).toHaveText(''); // …so nothing is stamped as fresh
  await page.evaluate(() => (window as unknown as { __release: () => void }).__release());
  await expect(view.getByRole('article')).toHaveCount(2); // the default mock's two hits
  await expect(view.getByTestId('as-of')).toHaveText(/as of /); // stamped only now
});

test('an in-flight search is cancelled when its mode becomes inactive; a body-read abort is silent', async ({ page }) => {
  await mockDaemon(page);
  let release: () => void = () => {};
  const held = new Promise<void>((r) => { release = r; });
  let started: () => void = () => {};
  const inFlight = new Promise<void>((r) => { started = r; });
  let failed: string | null | undefined;
  page.on('requestfailed', (req) => { if (req.url().includes('/api/memory/records')) failed = req.failure()?.errorText; });
  await page.route((url) => url.pathname === '/api/memory/records', async (route) => {
    started();
    await held;
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: [HIT] }) }).catch(() => undefined);
  });
  const view = await openMemory(page);
  await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package');
  await inFlight;
  await view.getByRole('tab', { name: 'Connections' }).click(); // Records is hidden mid-flight
  release();
  await expect.poll(() => failed).toBe('net::ERR_ABORTED'); // the browser saw the abort
  // a body-read abort (Response.json rejecting with AbortError) is silent: no alert, no "unreachable"
  await page.unrouteAll({ behavior: 'wait' });
  await mockDaemon(page);
  await page.addInitScript(() => {
    const orig = Response.prototype.json;
    Response.prototype.json = function (this: Response) {
      if (this.url.includes('/api/memory/records')) return Promise.reject(new DOMException('aborted', 'AbortError'));
      return orig.call(this);
    };
  });
  await view.getByRole('tab', { name: 'Records' }).click();
  await page.reload();
  const view2 = await openMemory(page);
  await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package');
  await page.waitForTimeout(400);
  await expect(view2.getByRole('alert')).toHaveCount(0);
  await expect(view2.getByRole('article')).toHaveCount(0);
});

test('the Graph header: Enter on its own buttons acts, a 404 recovers, a full browse page says so', async ({ page }) => {
  await mockDaemon(page);
  const view = await openMemory(page);
  await view.getByRole('tab', { name: 'Connections' }).click();
  await view.getByRole('list', { name: 'Entities' }).getByRole('button', { name: /pnpm/ }).click();
  await view.getByRole('list', { name: 'Neighbours' }).getByRole('button', { name: /Acme uses, sponsors/ }).click();
  // Enter on the header's Back button: the button acts (the header's own Enter-to-list shortcut does not swallow it)
  const back = view.getByRole('group', { name: 'Centred entity' }).getByRole('button', { name: '← back' });
  await back.focus();
  await page.keyboard.press('Enter');
  await expect(view.getByRole('heading', { name: 'pnpm', exact: true })).toBeVisible();
  // a 404 after an in-place refresh recovers through Back
  await page.route((url) => url.pathname === '/api/knowledge/entities/ent_1', (route) => route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ code: 'not_found', message: 'entity ent_1 does not exist' }) }));
  await view.getByRole('button', { name: 'Refresh' }).click();
  await expect(view.getByText('That entity no longer exists.')).toBeVisible();
  await expect(view.getByTestId('as-of')).toBeEmpty();
  await view.getByRole('button', { name: '← all entities' }).click();
  await expect(view.getByRole('list', { name: 'Entities' })).toBeVisible();
  // A full browse response uses two local pages, not a second daemon read.
  let listReads = 0;
  await page.route((url) => url.pathname === '/api/knowledge/entities', (route) => {
    listReads++;
    return route.fulfill({ json: { items: Array.from({ length: 24 }, (_, i) => ({ ...PNPM, id: `ent_${i}`, name: `tool-${i}` })) } });
  });
  await view.getByRole('searchbox', { name: 'Find an entity' }).fill('tool-');
  await expect(view.getByText('Top 24 shown — refine to narrow.')).toBeVisible();
  const entities = view.getByRole('list', { name: 'Entities' }).getByRole('button');
  await expect(entities).toHaveCount(12);
  await expect(entities.first()).toContainText('tool-0');
  await view.getByRole('button', { name: 'Next' }).click();
  await expect(entities).toHaveCount(12);
  await expect(entities.first()).toContainText('tool-12');
  expect(listReads).toBe(1);
});

test('Graph: a failed Back never shows the wrong entity; a late chip lookup never moves the view', async ({ page }) => {
  await mockDaemon(page);
  const view = await openMemory(page);
  await view.getByRole('tab', { name: 'Connections' }).click();
  await view.getByRole('list', { name: 'Entities' }).getByRole('button', { name: /pnpm/ }).click();
  await view.getByRole('list', { name: 'Neighbours' }).getByRole('button', { name: /Acme uses, sponsors/ }).click();
  await expect(view.getByRole('heading', { name: 'Acme', exact: true })).toBeVisible();
  // Explicit refresh clears the workspace cache; the old anchor is no longer retained.
  const refreshed = page.waitForResponse((res) => res.url().endsWith('/api/knowledge/entities/ent_3?depth=1&limit=24'));
  await view.getByRole('button', { name: 'Refresh' }).click();
  await refreshed;
  // Back to pnpm fails (503): the view shows the failure FOR PNPM — never Acme under pnpm's cursor
  await page.route((url) => url.pathname === '/api/knowledge/entities/ent_1', (route) => route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ code: 'unavailable', message: 'memory is unavailable' }) }));
  await view.getByRole('button', { name: '← back' }).click();
  await expect(view.getByRole('alert')).toContainText('memory is unavailable');
  await expect(view.getByRole('heading', { name: 'Acme', exact: true })).toHaveCount(0);
  // retry succeeds: pnpm is centred and the error is gone
  await page.unrouteAll({ behavior: 'wait' });
  await mockDaemon(page);
  await view.getByRole('alert').getByRole('button', { name: 'retry' }).click();
  await expect(view.getByRole('heading', { name: 'pnpm', exact: true })).toBeVisible();
  await expect(view.getByRole('alert')).toHaveCount(0);
  // a late chip lookup: the record chip "Acme" starts a lookup that is HELD; meanwhile the user
  // picks pnpm in the listing; the lookup's late answer must not move the view to Acme
  await view.getByRole('button', { name: '← all entities' }).click();
  let release: () => void = () => {};
  const held = new Promise<void>((r) => { release = r; });
  let started: () => void = () => {};
  const inFlight = new Promise<void>((r) => { started = r; });
  await page.route((url) => url.pathname === '/api/knowledge/entities' && url.searchParams.get('q') === 'Acme', async (route) => {
    started();
    await held;
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: [ACME] }) }).catch(() => undefined);
  });
  await page.route((url) => url.pathname === '/api/memory/records', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: [{ ...HIT, record: record({ entities: ['Acme'] }) }] }) }));
  await view.getByRole('tab', { name: 'Records' }).click();
  await page.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package');
  await view.getByRole('article').first().getByRole('button', { name: 'Acme' }).click(); // the chip → Graph, lookup held
  await inFlight;
  await expect(view.getByRole('tab', { name: 'Connections' })).toHaveAttribute('aria-selected', 'true');
  const aborted = page.waitForEvent('requestfailed', (req) => req.url().includes('q=Acme') && req.failure()?.errorText === 'net::ERR_ABORTED');
  await view.getByRole('list', { name: 'Entities' }).getByRole('button', { name: /pnpm/ }).click(); // the user's newer selection
  await expect(view.getByRole('heading', { name: 'pnpm', exact: true })).toBeVisible();
  await aborted; // the newer navigation ABORTED the held lookup — its late answer cannot arrive
  release();
  await expect(view.getByRole('heading', { name: 'pnpm', exact: true })).toBeVisible();
  await expect(view.getByRole('heading', { name: 'Acme', exact: true })).toHaveCount(0);
});

test('a new name-chip target hides the old dossier and an empty lookup does not keep its trail', async ({ page }) => {
  await mockDaemon(page);
  let release!: () => void;
  let requests = 0;
  const held = new Promise<void>((r) => { release = r; });
  await page.route((url) => url.pathname === '/api/knowledge/entities' && url.searchParams.get('q') === 'Missing', async (route) => {
    requests++;
    await held;
    await route.fulfill({ json: { items: [] } });
  });
  await page.route('**/api/knowledge/relationships/r1?**', (route) => route.fulfill({ json: REL_DETAIL }));
  await page.route((url) => url.pathname === '/api/memory/records', (route) => route.fulfill({ json: { items: [{ ...HIT, record: record({ entities: ['Missing'] }) }] } }));
  const view = await openMemory(page);
  await view.getByRole('tab', { name: 'Connections' }).click();
  await view.getByRole('list', { name: 'Entities' }).getByRole('button', { name: /pnpm/ }).click();
  await view.getByRole('button', { name: 'uses from Acme — evidence' }).click();
  const evidence = view.getByRole('region', { name: 'Relationship evidence' });
  await expect(evidence).toContainText('Acme → pnpm');
  await view.getByRole('tab', { name: 'Records' }).click();
  await view.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package');
  await view.getByRole('button', { name: 'Missing', exact: true }).click();
  try {
    await expect.poll(() => requests).toBe(1);
    await expect(view.getByText('Looking for Missing…')).toBeVisible();
    await expect(view.getByRole('group', { name: 'Centred entity' })).toHaveCount(0);
    await expect(evidence).toHaveCount(0);
    await expect(view.getByTestId('as-of')).toBeEmpty();
  } finally { release(); }
  await expect(view.getByText('No entities match prefix “Missing”.')).toBeVisible();
  expect(requests).toBe(1); // the empty page is reused, not fetched again
  await view.getByRole('searchbox', { name: 'Find an entity' }).fill('');
  await view.getByRole('list', { name: 'Entities' }).getByRole('button', { name: /Acme/ }).click();
  await expect(view.getByRole('heading', { name: 'Acme', exact: true })).toBeVisible();
  await view.getByRole('button', { name: '← all entities' }).click();
  await expect(view.getByRole('list', { name: 'Entities' })).toBeVisible();
  await expect(view.getByRole('group', { name: 'Centred entity' })).toHaveCount(0);
});

const REL_DETAIL = {
  relationship: { ...USES, id: 'r1', type: 'uses', type_status: 'accepted', support: 2, basis: { stated: 1, implied: 1 }, last_supported_at: '2026-11-30T12:00:00Z' },
  type_definition: 'X uses Y as a tool or a dependency.',
  truncated: false,
  contributions: [
    { id: 'distiller:aa', provenance: { source: 'distiller', session_id: 'sess_3f' }, basis: 'stated', asserted_from: 'ent_3', asserted_to: 'ent_1', record_ids: ['mem_1'], records: [{ ...record(), status: 'active' }], created_at: '2026-11-30T12:00:00Z' },
    { id: 'distiller:bb', provenance: { source: 'distiller', session_id: 'sess_7' }, basis: 'implied', asserted_from: 'ent_3', asserted_to: 'ent_1', record_ids: ['mem_2'], records: [{ ...record({ id: 'mem_2', content: 'Acme depends on pnpm', status: 'superseded' }) }], created_at: '2026-11-29T12:00:00Z' },
    // an AGENT's assertion in a known session, for a pending type: recorded under the accepted parent
    { id: 'agent:cc', provenance: { source: 'agent', session_id: 'sess_3f', agent_id: 'root' }, basis: 'agent_assertion', asserted_from: 'ent_3', asserted_to: 'ent_1', record_ids: [], requested_type: 'hangs_out_with', created_at: '2026-11-30T13:00:00Z' },
  ],
};

test('workspace request budget: local paging, known ID navigation, lazy evidence and history, retained revisits and visible refresh', async ({ page }) => {
  await mockDaemon(page);
  const counts = new Map<string, number>();
  page.on('request', (req) => {
    const path = new URL(req.url()).pathname;
    if (!/^\/api\/(memory|knowledge)\//.test(path)) return;
    counts.set(path, (counts.get(path) ?? 0) + 1);
  });
  const recall = '/api/memory/records';
  const entities = '/api/knowledge/entities';
  const dossier = `${entities}/ent_1`;
  const edge = '/api/knowledge/relationships/r1';
  const history = `${recall}/mem_13/history`;
  const get = (path: string) => counts.get(path) ?? 0;
  await page.route((url) => url.pathname === recall, (route) => route.fulfill({ json: { items: Array.from({ length: 20 }, (_, i) => ({ ...HIT, record: record({ id: `mem_${i}` }) })) } }));
  await page.route((url) => url.pathname === history, (route) => route.fulfill({ json: { items: [record({ id: 'mem_13' })], truncated: false } }));
  await page.route((url) => url.pathname === edge, (route) => route.fulfill({ json: REL_DETAIL }));
  const view = await openMemory(page);
  await expect(page.getByRole('button', { name: 'Toggle right sidebar' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Clear conversation' })).toHaveCount(0);
  await expect.poll(() => page.locator('#workspace').evaluate((el) => Math.round(el.getBoundingClientRect().right - (document.querySelector('.workspace-frame')?.getBoundingClientRect().right ?? innerWidth)))).toBe(0);
  const query = view.getByRole('searchbox', { name: 'Search what agents remember' });
  await query.fill('package');
  const cards = view.getByRole('article');
  await expect(cards).toHaveCount(12);
  expect(Object.fromEntries(counts)).toEqual({ [recall]: 1 });
  await view.getByRole('button', { name: 'Next' }).click();
  await expect(cards).toHaveCount(8);
  await view.getByRole('button', { name: 'Previous' }).click();
  await expect(cards).toHaveCount(12);
  await view.getByRole('button', { name: 'Next' }).click();
  expect(get(recall)).toBe(1);
  await cards.nth(1).getByRole('button', { name: /history/ }).click();
  await expect(cards.nth(1).getByText('No corrections', { exact: false })).toBeVisible();
  expect(get(history)).toBe(1);
  await cards.first().getByRole('button', { name: 'ent_1' }).click();
  await expect(view.getByRole('heading', { name: 'pnpm', exact: true })).toBeVisible();
  expect(get(dossier)).toBe(1);
  expect(get(entities)).toBe(0);
  expect(get(edge)).toBe(0);
  const chip = view.getByRole('button', { name: 'uses from Acme — evidence' });
  const panel = view.getByRole('region', { name: 'Relationship evidence' });
  await chip.click();
  await expect(panel).toContainText('Acme → pnpm');
  await panel.getByRole('button', { name: 'Close the inspector' }).click();
  await chip.click();
  await expect(panel).toContainText('Acme → pnpm');
  expect(get(edge)).toBe(1);
  await view.getByRole('tab', { name: 'Records' }).click();
  await expect(query).toHaveValue('package');
  await expect(cards).toHaveCount(8);
  await expect(cards.nth(1).getByText('No corrections', { exact: false })).toBeVisible();
  await view.getByRole('tab', { name: 'Connections' }).click();
  await expect(panel).toContainText('Acme → pnpm');
  expect(Object.fromEntries(counts)).toEqual({ [recall]: 1, [history]: 1, [dossier]: 1, [edge]: 1 });
  await view.getByRole('button', { name: 'Refresh' }).click();
  await expect.poll(() => [get(dossier), get(edge)]).toEqual([2, 2]);
  await expect(panel).toContainText('Acme → pnpm');
  expect(Object.fromEntries(counts)).toEqual({ [recall]: 1, [history]: 1, [dossier]: 2, [edge]: 2 });
  // Refreshing a dossier which no longer contains that edge closes its evidence.
  await page.route((url) => url.pathname === dossier, (route) => route.fulfill({ json: { entity: PNPM, records: { items: [] }, neighborhood: { entities: [PNPM], relationships: [] } } }));
  await view.getByRole('button', { name: 'Refresh' }).click();
  await expect(view.getByText('No relationships link this entity yet.')).toBeVisible();
  await expect(panel).toHaveCount(0);
  await expect(view.getByTestId('as-of')).toContainText('as of ');
});

test('a busy neighborhood still requests only the selected evidence', async ({ page }) => {
  await mockDaemon(page);
  const neighbors = Array.from({ length: 23 }, (_, i) => ({ ...ACME, id: `ent_neighbor_${i}`, name: `Neighbor ${String(i).padStart(2, '0')}` }));
  const edges = neighbors.map((n, i) => ({ ...USES, id: `r${i + 1}`, from: n.id }));
  let dossierReads = 0;
  const records = Array.from({ length: 15 }, (_, i) => record({ id: `mem_${i}`, content: `Referenced record ${i}` }));
  await page.route('**/api/knowledge/entities/ent_1?**', (route) => {
    dossierReads++;
    return route.fulfill({ json: dossier(PNPM, [PNPM, ...neighbors], edges, records) });
  });
  let details = 0;
  await page.route('**/api/knowledge/relationships/**', (route) => {
    details++;
    return route.fulfill({ json: { ...REL_DETAIL, relationship: edges.at(-1) } });
  });
  const view = await openMemory(page);
  await view.getByRole('tab', { name: 'Connections' }).click();
  await view.getByRole('list', { name: 'Entities' }).getByRole('button', { name: /pnpm/ }).click();
  const list = view.getByRole('list', { name: 'Neighbours' });
  await expect(list.locator('li')).toHaveCount(23);
  const referenced = view.getByRole('region', { name: 'Records referencing pnpm' });
  await expect(referenced.getByRole('listitem')).toHaveCount(12);
  await referenced.getByRole('button', { name: 'Next' }).click();
  await expect(referenced.getByRole('listitem')).toHaveCount(3);
  expect(dossierReads).toBe(1);
  expect(details).toBe(0);
  await view.getByRole('button', { name: 'uses from Neighbor 22 — evidence' }).click();
  const evidence = view.getByRole('region', { name: 'Relationship evidence' });
  await expect(evidence).toContainText('Neighbor 22 → pnpm');
  await list.getByRole('button', { name: /Neighbor 00 uses/ }).focus();
  await page.keyboard.press('ArrowRight');
  await expect(list.getByRole('button', { name: 'uses from Neighbor 00 — evidence' })).toBeFocused();
  await evidence.getByRole('button', { name: 'Close the inspector' }).click();
  await expect(list.getByRole('button', { name: /Neighbor 22 uses/ })).toBeFocused();
  expect(details).toBe(1);
});

test('resizing with evidence in flight moves the presentation without restarting its GET', async ({ page }) => {
  await mockDaemon(page);
  let reads = 0;
  let release!: () => void;
  const held = new Promise<void>((resolve) => { release = resolve; });
  await page.route('**/api/knowledge/relationships/r1?**', async (route) => {
    reads++;
    await held;
    await route.fulfill({ json: REL_DETAIL }).catch(() => undefined);
  });
  const view = await openMemory(page);
  await view.getByRole('tab', { name: 'Connections' }).click();
  await view.getByRole('list', { name: 'Entities' }).getByRole('button', { name: /pnpm/ }).click();
  await view.getByRole('button', { name: 'uses from Acme — evidence' }).click();
  try {
    await expect.poll(() => reads).toBe(1);
    await expect(view.getByRole('dialog', { name: 'Connection details' })).toHaveCount(0);
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(view.getByRole('dialog', { name: 'Connection details' })).toBeVisible();
    await expect(view.getByText('Loading the relationship…')).toBeVisible();
  } finally { release(); }
  await expect(view.getByRole('dialog', { name: 'Connection details' })).toContainText('Acme → pnpm');
  expect(reads).toBe(1);
});

test('retrying a failed record history does not refresh recall', async ({ page }) => {
  await mockDaemon(page);
  let recall = 0;
  let history = 0;
  await page.route((url) => url.pathname === '/api/memory/records', (route) => {
    recall++;
    return route.fulfill({ json: { items: [HIT] } });
  });
  await page.route('**/api/memory/records/mem_1/history', (route) => {
    history++;
    if (history === 1) return route.fulfill({ status: 503, json: { code: 'alaya_unavailable', message: 'History is temporarily unavailable' } });
    return route.fulfill({ json: { items: [record()], truncated: false } });
  });
  const view = await openMemory(page);
  await view.getByRole('searchbox', { name: 'Search what agents remember' }).fill('package');
  await view.getByRole('button', { name: /history/ }).click();
  await view.getByRole('alert').getByRole('button', { name: 'Retry history' }).click();
  await expect(view.getByText('No corrections', { exact: false })).toBeVisible();
  expect([recall, history]).toEqual([1, 2]);
});

const REL_DETAIL_HELD = { ...REL_DETAIL, relationship: { ...REL_DETAIL.relationship, id: 'r1', type: 'uses', type_status: 'unregistered' } }; // a late answer that must never render

test('@scenario:knowledge.relationship the inspector shows an edge\'s evidence, status and contributions; a legacy edge is honest; a late answer never renders', async ({ page }) => {
  await mockDaemon(page);
  let release: () => void = () => {};
  const held = new Promise<void>((r) => { release = r; });
  let heldRequests = 0;
  await page.route((url) => url.pathname === '/api/knowledge/relationships/r1', async (route) => {
    if (heldRequests < 2) { // the first TWO selections' answers are held (the late ones)
      heldRequests++;
      await held;
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(REL_DETAIL_HELD) }).catch(() => undefined);
    }
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(REL_DETAIL) });
  });
  await page.route((url) => url.pathname === '/api/knowledge/relationships/r2', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ relationship: { ...SPONSORS, basis: { unrecorded: 1 }, support: 1 }, type_definition: 'X sponsors Y.', truncated: false, contributions: [] }) }));
  await page.route((url) => url.pathname === '/api/knowledge/relationships/r3', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ relationship: LEGACY, type_definition: '', truncated: false, contributions: [] }) }));
  const view = await openMemory(page);
  await view.getByRole('tab', { name: 'Connections' }).click();
  await view.getByRole('list', { name: 'Entities' }).getByRole('button', { name: /pnpm/ }).click();
  await expect(view.getByRole('heading', { name: 'pnpm', exact: true })).toBeVisible();
  const inspector = view.getByRole('region', { name: 'Relationship evidence' });
  const acmeRow = view.getByRole('list', { name: 'Neighbours' }).getByRole('button', { name: /Acme uses, sponsors/ });
  // a CLICK-ONLY selection before any keyboard use: the answer is held; Escape from
  // the inspector's own Close button returns the focus to the row that holds the chip
  await view.getByRole('button', { name: 'uses from Acme — evidence' }).click();
  await expect(inspector.getByRole('status')).toHaveText('Loading the relationship…');
  await inspector.getByRole('button', { name: 'Close the inspector' }).focus();
  await page.keyboard.press('Escape');
  await expect(inspector).toHaveCount(0);
  await expect(acmeRow).toBeFocused(); // the click set the focus-return row
  // a second selection: its answer is HELD too; the status says loading
  await view.getByRole('button', { name: 'uses from Acme — evidence' }).click();
  await expect(inspector.getByRole('status')).toHaveText('Loading the relationship…');
  // rapid re-selection by keyboard: → on the row, → to the second chip, Enter
  await acmeRow.focus();
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Enter');
  await expect(inspector.getByRole('status')).toHaveText(/Selected: sponsors \(retired\) — support 1 session/);
  release(); // the two HELD answers arrive now — neither must render
  await page.waitForTimeout(300);
  await expect(inspector.getByText('retired — in use, cannot assign')).toBeVisible();
  await expect(inspector.getByText('unregistered')).toHaveCount(0);
  await expect(inspector.getByText('Evidence not recorded')).toBeVisible();
  await expect(inspector.getByRole('button', { name: 'Review relation types' })).toBeVisible(); // the registry link through the app
  await expect(view.getByRole('button', { name: 'sponsors from Acme — evidence' })).toHaveAttribute('aria-pressed', 'true');
  // Escape from the inspector returns to the row it was opened from
  await page.keyboard.press('Escape');
  await expect(inspector).toHaveCount(0);
  await expect(acmeRow).toBeFocused();
  // the registry link opens Settings on Advanced (through the app)
  await view.getByRole('button', { name: 'sponsors from Acme — evidence' }).click();
  await inspector.getByRole('button', { name: 'Review relation types' }).click();
  const settings = page.getByRole('dialog', { name: 'Settings', exact: true });
  await expect(settings).toBeVisible();
  await expect(settings.getByRole('button', { name: /Advanced/ })).toHaveAttribute('aria-current', 'page'); // opened on Advanced, where the registry lives
  await settings.getByRole('heading', { level: 1 }).first().click();
  await page.keyboard.press('Escape');
  await expect(settings).toBeHidden();
  await inspector.getByRole('button', { name: 'Close the inspector' }).click();
  // the first edge: the evidence, both contributions, the records, Open session only for a resolvable session
  await view.getByRole('button', { name: 'uses from Acme — evidence' }).click();
  await expect(inspector.getByRole('status')).toHaveText(/Selected: uses \(accepted\) — support 2 sessions/);
  await expect(inspector.getByText('X uses Y as a tool or a dependency.')).toBeVisible();
  await expect(inspector.getByText('stated ×1, implied ×1')).toBeVisible();
  await expect(inspector.getByText('Acme depends on pnpm')).toBeVisible();
  await expect(inspector.getByText(/historical \(superseded\)/)).toBeVisible();
  await expect(inspector.getByText('requested hangs_out_with, recorded under uses')).toBeVisible(); // the pending attribution
  await expect(inspector.getByText(/asserted by root/)).toBeVisible();
  await expect(inspector.getByText(/in sess_3f/)).toBeVisible();
  await expect(inspector.getByRole('button', { name: 'Open session' })).toHaveCount(2); // sess_3f (twice — distilled and asserted) is in the roster, sess_7 is not
  await expect(view.locator('svg.neighbourhood .edge.selected')).toHaveCount(1);
  // an UNREGISTERED label, rendered: honest, with the registry link and no definition
  await view.getByRole('button', { name: 'legacy_verb to Acme — evidence' }).click();
  await expect(inspector.getByRole('status')).toHaveText(/Selected: legacy_verb \(unregistered\) — support 1 session/);
  await expect(inspector.getByText('unregistered').first()).toBeVisible();
  await expect(inspector.getByRole('button', { name: 'Review relation types' })).toBeVisible();
  // axe while the inspector is OPEN (real timers)
  const audit = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
  expect(audit.violations.map((v) => v.id)).toEqual([]);
  // Escape from INSIDE the inspector (after keyboard selection): the focus returns to the row
  await inspector.getByRole('button', { name: 'Close the inspector' }).focus();
  await page.keyboard.press('Escape');
  await expect(inspector).toHaveCount(0);
  await expect(acmeRow).toBeFocused();
});
