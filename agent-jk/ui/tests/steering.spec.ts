// Steering (research experience): while a research run is LIVE — a roster
// entry with run:'running', the field the store's isRunning reads — sending
// a message STEERS it (POST /api/sessions/{id}/steer, read at the run's next
// model call) instead of starting a second turn, and the placeholder names
// it. An idle session still sends a normal turn. Self-contained mocks.
import { test, expect, type Page } from './helpers' // the hermetic preferences daemon: a spec that skips the helpers reaches the LIVE daemon through the dev proxy;

const NOW = '2026-12-01T15:00:00Z';

async function mountResearch(page: Page, running: boolean, live: { steers: Array<{ id: string; body: unknown }>; sends: string[] }) {
  await page.route((url) => url.pathname.startsWith('/api/'), (r) => r.fulfill({ status: 200, contentType: 'application/json', body: '{}' }));
  await page.route('**/api/wards', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ vault_root: '/v', wards: [{ name: 'stock-analysis', archetype: 'research', lint_status: 'clean', finding_count: 0, canonical_title: 'Stock Analysis' }] }) }));
  await page.route((url) => url.pathname === '/api/sessions', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ sessions: [
    { id: 'default', type: 'chat', status: 'completed', updated_at: NOW },
    { id: 'r-stock', type: 'research', status: running ? 'running' : 'completed', ward: 'stock-analysis', updated_at: NOW, ...(running ? { run: 'running' as const } : {}) },
  ], truncated: false }) }));
  await page.route((url) => url.pathname === '/api/chat/messages', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [
    { id: 'u1', seq: 1, role: 'user', content: 'AMD vs NVIDIA?', created_at: NOW },
    { id: 'a1', seq: 2, role: 'assistant', content: 'Pulling the filings first.', tool_calls: JSON.stringify([{ id: 'c1', function: { name: 'ward_use', arguments: JSON.stringify({ name: 'stock-analysis' }) } }]), created_at: NOW },
  ], next_cursor: 2, truncated: false }) }));
  await page.route((url) => /^\/api\/sessions\/[^/]+\/state$/.test(url.pathname), (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ session: { id: 'r-stock', type: 'research', status: running ? 'running' : 'completed', ward: 'stock-analysis', updated_at: NOW }, executions: [], intent_analysis: { status: 'analyzed', primary_intent: 'comparative-research', complexity: 'M', approach: 'graph', step_budget: 8, ward_name: 'stock-analysis', recommended_skills: [] } }) }));
  await page.route((url) => /\/events$/.test(url.pathname), (r) => r.fulfill({ status: 200, contentType: 'text/event-stream', body: '' }));
  await page.route((url) => /\/steer$/.test(url.pathname), (route) => {
    live.steers.push({ id: route.request().url().split('/api/sessions/')[1].split('/')[0], body: JSON.parse(route.request().postData() || '{}') });
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ queued: 1 }) });
  });
  // A research send posts a goal (the generic /api/ is stubbed to {} by
  // the catch-all, which is enough for the store to finish the turn).
  await page.route((url) => url.pathname === '/api/goals' || url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    live.sends.push(route.request().postData() || '');
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ content: 'ok', usage: { prompt_tokens: 1, completion_tokens: 1 } }) });
  });
  await page.goto('/');
  await page.getByRole('navigation', { name: /Workspace navigation/ }).locator('.ward-row', { hasText: 'stock-analysis' }).click();
  await expect(page.getByRole('textbox', { name: 'Research question' })).toBeVisible();
}

test('an idle research session sends a normal turn — no steer', async ({ page }) => {
  const live = { steers: [], sends: [] as string[] };
  await mountResearch(page, false, live);
  await page.getByLabel('Research question').fill('first question');
  await page.getByLabel('Research question').press('Enter');
  await page.waitForTimeout(800);
  expect(live.steers.length).toBe(0);
  expect(live.sends.length).toBe(1);
});

test('a live research run takes the message as a steer, names it in the placeholder, and sends no second turn', async ({ page }, info) => {
  const live = { steers: [] as Array<{ id: string; body: unknown }>, sends: [] as string[] };
  await mountResearch(page, true, live);
  const box = page.getByLabel('Research question');
  await expect(box).toHaveAttribute('placeholder', /Steer the running research/);
  await box.fill('focus on the debt table only');
  await box.press('Enter');
  await page.waitForTimeout(800);
  expect(live.steers.length).toBe(1);
  expect(live.steers[0]).toEqual({ id: 'r-stock', body: { text: 'focus on the debt table only' } });
  expect(live.sends.length).toBe(0);
  // The composer clears (the message is handed to the run) and is usable again.
  await expect(box).toHaveValue('');
  await info.attach('steer-composer', { body: await page.locator('form.composer').screenshot(), contentType: 'image/png' });
});

test('a stale roster (says running) with no live run falls through to a NORMAL send — the 2026-12-01 misroute', async ({ page }) => {
  const live = { steers: [] as Array<{ id: string; body: unknown }>, sends: [] as string[] };
  await mountResearch(page, true, live); // roster claims run:'running'
  // …but the engine knows better: no run is in flight → 409.
  await page.route((url) => /\/steer$/.test(url.pathname), (route) => {
    live.steers.push({ id: 'r-stock', body: JSON.parse(route.request().postData() || '{}') });
    return route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: { code: 'no_live_run', message: 'no live run to steer' } }) });
  });
  const box = page.getByLabel('Research question');
  await box.fill('continue analysis');
  await box.press('Enter');
  await page.waitForTimeout(800);
  expect(live.steers.length).toBe(1); // the hint said running, so it tried
  expect(live.sends.length).toBe(1); // and the engine's 409 made it a normal turn
  await expect(box).toHaveValue('');
  await expect(page.locator('.steer-banner')).toHaveCount(0); // no false "sent into run"
});

test('a real steer failure (not 409) keeps the draft and does not double-send', async ({ page }) => {
  const live = { steers: [] as Array<{ id: string; body: unknown }>, sends: [] as string[] };
  await mountResearch(page, true, live);
  await page.route((url) => /\/steer$/.test(url.pathname), (route) => route.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ error: { code: 'internal', message: 'queue unavailable' } }) }));
  const box = page.getByLabel('Research question');
  await box.fill('keep me');
  await box.press('Enter');
  await page.waitForTimeout(800);
  await expect(box).toHaveValue('keep me');
  expect(live.sends.length).toBe(0);
});
