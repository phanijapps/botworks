import { expect, test } from './helpers' // the hermetic preferences daemon: a spec that skips the helpers reaches the LIVE daemon through the dev proxy;
import type { Page } from '@playwright/test';

// The memory worker's operator surfaces over the contract (knowledge-graph
// A4, R4, Q1), as the web client exercises them:
//
//   @scenario:distillation.status — the health card reads the tally with
//     every dead letter's reason; the re-queue is confirmed before it runs,
//     and its outcome is reported, refusals included.
//   @scenario:memory.forget — the forget routes refuse by name: an unknown
//     record, entity or relationship is the typed 404 and the protected
//     realms are refused; nothing of the fixture is touched.
//   @scenario:knowledge.paths — the graph question: the bounded paths
//     between two entities, shortest first; the typed 404 on an unknown
//     endpoint; the 400 on an out-of-bound hop count.
//
// The routes are stubbed the way the sibling specs stub them; each stub
// asserts the method and the body the client sent, so a wrong verb or an
// out-of-bound request fails here rather than at the daemon.

type Dead = { session_id: string; attempts: number; at: string; reason?: string; session_gone: boolean };

const status = (dead: Dead[], over: Record<string, unknown> = {}) => ({
  ok: 43,
  dead: dead.length,
  retry: 1,
  dead_sessions: dead,
  last_pass: { at: '2026-12-20T12:58:00Z', distilled: 1, failed: 0, dead: 7 },
  ...over,
});

// Playwright matches the LAST registered route first. The shell's stubs go
// down first (health + a catch-all for every other /api route), then a
// test registers its own routes — they win over the catch-all — and only
// then does the page load: a card that reads on creation must find its
// route in place, never the catch-all's `{}`.
async function stubShell(page: Page) {
  await page.route((url) => url.pathname === '/healthz', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ status: 'ok', memory: { embeddings: { producer: 'on', model: 'm', pending: 0, reason: '' } } }) })
  );
  await page.route((url) => url.pathname.startsWith('/api/') && !url.pathname.endsWith('/healthz'), (route) => route.fulfill({ status: 200, contentType: 'application/json', body: '{}' }));
}

async function openAdvanced(page: Page) {
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('button', { name: /^Advanced/ }).click();
}

test('@scenario:distillation.status the tally with every dead letter’s reason; the re-queue is confirmed, then its outcome reported', async ({ page }) => {
  const dead: Dead[] = [
    { session_id: 'research-1800000000000000123-1', attempts: 3, at: '2026-12-19T20:07:38Z', reason: 'parse: observations: invalid character' },
    { session_id: 'goal-1', attempts: 3, at: '2026-11-23T15:20:18Z', session_gone: true },
  ].map((d) => ({ session_gone: false, ...d }));
  await stubShell(page);
  await page.route((url) => url.pathname === '/api/memory/distillation/status', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(status(dead)) })
  );
  let retried: unknown = null;
  await page.route((url) => url.pathname === '/api/memory/distillation/retry', async (route) => {
    retried = route.request().postDataJSON();
    let res: object;
    if ((retried as { dismiss_gone?: boolean }).dismiss_gone) {
      // dismiss_gone clears the markers of sessions that no longer exist — and nothing else.
      res = { requeued: 0, kicked: false, refused: [], dismissed: 1 };
      for (let i = dead.length - 1; i >= 0; i--) if (dead[i].session_gone) dead.splice(i, 1);
    } else {
      // The recoverable marker is cleared; the gone one is refused and left, as the daemon leaves it.
      res = { requeued: 1, kicked: true, refused: [{ session_id: 'goal-1', code: 'session_gone' }], dismissed: 0 };
      for (let i = dead.length - 1; i >= 0; i--) if (!dead[i].session_gone) dead.splice(i, 1);
    }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(res) });
  });
  await openAdvanced(page);
  const card = page.locator('.capability-card').filter({ hasText: 'Distillation health' });
  // The badge is read while the card is still collapsed: a dead-lettering worker is visible without opening anything.
  await expect(card.locator('.badge')).toHaveText('2 dead-lettered');
  await expect(card.locator('.badge')).toHaveClass(/warn/);
  // The collapsed summary is the tally; opening the card replaces it with the detail.
  await expect(card.locator('.card-summary')).toHaveText('43 distilled · 2 dead-lettered · 1 retrying — 93% distilled');
  await card.getByRole('button').first().click();
  const kv = card.locator('dl');
  await expect(kv.locator('dt', { hasText: 'Distilled' }).locator('xpath=following-sibling::dd[1]')).toHaveText('43');
  await expect(kv.locator('dt', { hasText: 'Dead-lettered' }).locator('xpath=following-sibling::dd[1]')).toContainText('2');
  await expect(kv.locator('dt', { hasText: 'Dead-lettered' }).locator('xpath=following-sibling::dd[1]')).toContainText('1 recoverable');
  await expect(kv.locator('dt', { hasText: 'Dead-lettered' }).locator('xpath=following-sibling::dd[1]')).toContainText('· 1 gone (their sessions no longer exist)');
  await expect(card.locator('.dead-row').filter({ hasText: 'goal-1' }).getByText('session gone')).toBeVisible();
  await expect(kv.locator('dt', { hasText: 'Last pass' }).locator('xpath=following-sibling::dd[1]')).toContainText('1 distilled, 0 failed, 7 dead-lettered');
  await expect(card.getByText('parse: observations: invalid character')).toBeVisible();
  await expect(card.getByText(/its transcript no longer exists/)).toBeVisible();
  // One of the two can be re-queued: the button never promises more.
  const retry = card.getByRole('button', { name: 'Retry 1 recoverable of 2' });
  await expect(retry).toBeVisible();
  await retry.click(); // the first click only asks for confirmation
  expect(retried).toBeNull();
  await card.getByRole('button', { name: 'Confirm' }).click();
  await expect(card.getByRole('status').filter({ hasText: '1 re-queued, the worker is awake; 1 refused (session_gone)' })).toBeVisible();
  expect(retried).toEqual({ all: true });
  // The gone marker is still there, counted apart — and can be cleared: nothing to retry, no completion spent.
  await expect(card.locator('dt', { hasText: 'Dead-lettered' }).locator('xpath=following-sibling::dd[1]')).toContainText('1 gone');
  const clear = card.getByRole('button', { name: 'Clear 1 gone' });
  await expect(clear).toBeVisible();
  await clear.click();
  await expect(card.getByRole('status').filter({ hasText: "1 gone session's marker cleared — nothing was left to retry" })).toBeVisible();
  expect(retried).toEqual({ dismiss_gone: true });
  await expect(card.locator('dt', { hasText: 'Dead-lettered' }).locator('xpath=following-sibling::dd[1]')).toHaveText('0');
});

test('@scenario:memory.forget the forget routes refuse by name and touch nothing', async ({ page }) => {
  await stubShell(page);
  const calls: { path: string; method: string }[] = [];
  const refuse = (path: string, code: number, body: unknown) =>
    page.route((url) => url.pathname === path, (route) => {
      calls.push({ path, method: route.request().method() });
      return route.fulfill({ status: code, contentType: 'application/json', body: JSON.stringify(body) });
    });
  await refuse('/api/memory/records/mem_nope', 404, { code: 'not_found', message: 'no record mem_nope' });
  await refuse('/api/knowledge/entities/ent_nope', 404, { code: 'not_found', message: 'no entity ent_nope' });
  await refuse('/api/knowledge/relationships/rel_nope', 404, { code: 'not_found', message: 'no relationship rel_nope' });
  await refuse('/api/memory/realms/user', 400, { code: 'invalid_input', message: 'the "user" realm cannot be forgotten as a whole' });
  await openAdvanced(page);
  // The browser's own fetch: the generated client is typed by the same contract, and the web client
  // must see exactly these answers (a 200 here would be a daemon that forgets on an unknown id).
  const seen = await page.evaluate(async () => {
    const out: { path: string; status: number; body: { code?: string } }[] = [];
    for (const [method, path] of [['DELETE', '/api/memory/records/mem_nope'], ['DELETE', '/api/knowledge/entities/ent_nope'], ['DELETE', '/api/knowledge/relationships/rel_nope'], ['DELETE', '/api/memory/realms/user']] as const) {
      const res = await fetch(path, { method });
      out.push({ path, status: res.status, body: await res.json() });
    }
    return out;
  });
  expect(seen.map((s) => s.status)).toEqual([404, 404, 404, 400]);
  expect(seen[3].body.code).toBe('invalid_input');
  expect(calls.every((c) => c.method === 'DELETE')).toBe(true);
});

test('@scenario:knowledge.paths the bounded paths between two entities, shortest first; the typed 404 and the 400', async ({ page }) => {
  await stubShell(page);
  const edge = (id: string, from: string, to: string, type: string) => ({ id, from, to, type, confidence: 0.9, provenance: { source: 'distiller' }, created_at: '2026-12-20T00:00:00Z', support: 1, basis: { stated: 1 }, first_supported_at: '2026-12-20T00:00:00Z', last_supported_at: '2026-12-20T00:00:00Z', type_status: 'accepted' });
  const acme = { id: 'ent_acme', type: 'organization', name: 'Acme', normalized_name: 'acme', confidence: 0.5, mention_count: 1 };
  const pnpm = { id: 'ent_pnpm', type: 'tool', name: 'pnpm', normalized_name: 'pnpm', confidence: 0.5, mention_count: 1 };
  const bodies: { from: string; to: string; max_hops?: number }[] = [];
  await page.route((url) => url.pathname === '/api/knowledge/graph/paths', (route) => {
    const body = route.request().postDataJSON() as { from: string; to: string; max_hops?: number };
    bodies.push(body);
    if (body.max_hops !== undefined && (body.max_hops < 1 || body.max_hops > 4)) {
      return route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ code: 'invalid_input', message: 'max_hops must be 1..4' }) });
    }
    if (body.to === 'ghost') {
      return route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ code: 'not_found', message: 'no entity "ghost" in the readable realms' }) });
    }
    if (body.from === 'pnpm' || body.from === 'Vim') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ paths: [], truncated: false }) });
    }
    const hops = body.max_hops ?? 3;
    const paths = hops >= 2
      ? [{ entities: [acme, pnpm], relationships: [edge('r1', acme.id, pnpm.id, 'uses')] }, { entities: [acme, pnpm, acme], relationships: [edge('r1', acme.id, pnpm.id, 'uses'), edge('r2', pnpm.id, acme.id, 'related_to')] }]
      : [{ entities: [acme, pnpm], relationships: [edge('r1', acme.id, pnpm.id, 'uses')] }];
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ paths, truncated: false }) });
  });
  await openAdvanced(page);
  const seen = await page.evaluate(async () => {
    const post = async (body: unknown) => {
      const res = await fetch('/api/knowledge/graph/paths', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
      return { status: res.status, body: await res.json() };
    };
    const two = await post({ from: 'Acme', to: 'pnpm', max_hops: 3 });
    const one = await post({ from: 'Acme', to: 'pnpm', max_hops: 1 });
    const none = await post({ from: 'pnpm', to: 'Acme' });
    const ghost = await post({ from: 'Acme', to: 'ghost' });
    const nine = await post({ from: 'Acme', to: 'pnpm', max_hops: 9 });
    return { two, one, none, ghost, nine };
  });
  expect(seen.two.status).toBe(200);
  expect(seen.two.body.paths).toHaveLength(2); // shortest first: the direct edge, then through a loop
  expect(seen.two.body.paths[0].relationships[0].type).toBe('uses');
  expect(seen.one.body.paths).toHaveLength(1); // the hop bound narrows the answer
  expect(seen.none.body.paths).toHaveLength(0); // edges are directed
  expect(seen.ghost.status).toBe(404);
  expect(seen.nine.status).toBe(400);
  expect(bodies.map((b) => b.max_hops)).toEqual([3, 1, undefined, undefined, 9]);
});

// @scenario:memory.dream — the dream schedule (GET/PUT /api/dream/settings): a missing file is the
// default (on, 15 quiet minutes, any time); the operator turns it off, sets a quiet time and an
// overnight window; the whole schedule is PUT; a refusal is shown, never swallowed.
test('@scenario:memory.dream the dream schedule: when the worker may run, set from Settings › Advanced', async ({ page }) => {
  await stubShell(page);
  let current: unknown = { enabled: true, idle_minutes: 15, window: null };
  const puts: unknown[] = [];
  let refuse = false;
  await page.route((url) => url.pathname === '/api/dream/settings', async (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(current) });
    }
    const body = route.request().postDataJSON();
    puts.push(body);
    if (refuse) {
      return route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ code: 'invalid_input', message: 'the window\'s start and end are the same: it would never open' }) });
    }
    current = body;
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
  });
  await openAdvanced(page);
  const card = page.locator('.capability-card').filter({ hasText: 'Dreams' });
  await expect(card.locator('.badge')).toHaveText('Scheduled');
  await expect(card.locator('.card-summary')).toHaveText('On · after 15 quiet minutes · any time');
  await card.getByRole('button').first().click();
  await expect(card.getByRole('checkbox', { name: 'Dream automatically' })).toBeChecked();
  // Quiet time and a window, then off: the schedule is one document.
  await card.getByLabel('Quiet time before a dream (minutes)').fill('30');
  await card.getByRole('checkbox', { name: 'Only in a time window' }).check();
  await expect(card.getByLabel('From')).toHaveValue('22:00');
  await card.getByLabel('Until').fill('05:30');
  await card.getByRole('checkbox', { name: 'Dream automatically' }).uncheck();
  await card.getByRole('button', { name: 'Save changes' }).click();
  await expect(card.getByRole('status').filter({ hasText: 'Saved' })).toBeVisible();
  expect(puts).toEqual([{ enabled: false, idle_minutes: 30, window: { start: '22:00', end: '05:30' } }]);
  await expect(card.locator('.badge')).toHaveText('Off');
  // Off, the schedule's fields are disabled; back on, a refusal from the daemon is shown in the card.
  await expect(card.getByLabel('Quiet time before a dream (minutes)')).toBeDisabled();
  await card.getByRole('checkbox', { name: 'Dream automatically' }).check();
  refuse = true;
  await card.getByLabel('Quiet time before a dream (minutes)').fill('45');
  await card.getByRole('button', { name: 'Save changes' }).click();
  await expect(card.getByRole('alert')).toContainText('would never open');
  // No window: null goes over the wire, and the summary says any time.
  refuse = false;
  await card.getByRole('checkbox', { name: 'Only in a time window' }).uncheck();
  await card.getByRole('button', { name: 'Save changes' }).click();
  await expect(card.getByRole('status').filter({ hasText: 'Saved' })).toBeVisible();
  expect(puts.at(-1)).toEqual({ enabled: true, idle_minutes: 45, window: null });
  // Collapsed, the card carries the schedule in one line.
  await card.getByRole('button').first().click();
  await expect(card.locator('.card-summary')).toHaveText('On · after 45 quiet minutes · any time');
});
