import { test, expect, type Page } from './helpers';

// The transcript trusts the daemon's cursor and enforces it: a sync that
// re-serves rows at or below the cursor (a replay, a proxy, a mock) must
// not duplicate a turn. Before 17 a re-served user row doubled the turn
// and the transcript's keyed each collided (`each_key_duplicate` — Vite 8
// forwards that error to the dev server's terminal, Vite 6 did not; the
// page-error guard now fails it either way). In the suite the duplicate
// was a race; here each incremental sync site gets a deterministic test
// against a server that answers every cursor with everything it has:
//   — the quick chat: a send always ends in `reconcile`;
//   — a research session: a timeline frame always arms `refreshTranscript`.

const NOW = '2026-12-07T10:00:00Z';
const before = [
  { id: 'u1', seq: 1, role: 'user', content: 'AMD vs NVIDIA?', created_at: NOW },
  { id: 'a1', seq: 2, role: 'assistant', content: 'Pulling the filings first.', created_at: NOW },
];
const after = [
  ...before,
  { id: 'u2', seq: 3, role: 'user', content: 'and the margins?', created_at: NOW },
  { id: 'a2', seq: 4, role: 'assistant', content: 'Thin, and thinning.', created_at: NOW },
];

// Two frames: the response has arrived (waitForResponse), its body has
// been read and the store's microtasks drained well before the second
// frame callback — no fixed sleep.
const settleFrames = (page: Page) => page.evaluate(() => new Promise<void>((done) => requestAnimationFrame(() => requestAnimationFrame(() => done()))));

async function mockDaemon(page: Page) {
  // Registered first: Playwright runs the last matching route, so the
  // specific routes below must come after this catch-all.
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => route.fulfill({ status: 200, contentType: 'application/json', body: '{}' }));
  await page.route('**/api/models', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ provider: 'ollama', id: 'glm-5.3:cloud' }], refreshed_at: NOW }) }));
  const syncs: { session: string; after: string; served: number }[] = [];
  let sent = false;
  // The misbehaving server: before the send the first two rows; after it,
  // ALL four rows for every sync — whatever after_seq asked for.
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    const q = new URL(route.request().url()).searchParams;
    const rows = sent ? after : before;
    syncs.push({ session: q.get('session_id') ?? '', after: q.get('after_seq') ?? '', served: rows.length });
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: rows, next_cursor: rows[rows.length - 1].seq, truncated: false }) });
  });
  await page.route('**/api/chat/send', (route) => {
    sent = true;
    const events = [
      'event: chat_delta\ndata: {"kind":"content","text":"Thin, and thinning."}',
      'event: chat_exchange\ndata: ' + JSON.stringify({ messages: after, end_cursor: 4, error: null }),
    ];
    return route.fulfill({ status: 200, contentType: 'text/event-stream', body: events.join('\n\n') + '\n\n' });
  });
  return { syncs };
}

test('quick chat: the reconcile after a send does not duplicate a turn when the server re-serves the transcript', async ({ page }) => {
  const { syncs } = await mockDaemon(page);
  await page.route('**/api/chat/default-model', (route) => route.fulfill({ json: { model: 'ollama/glm-5.3:cloud' } }));
  // reconcile sets the transcript and THEN asks for the roster: a roster
  // hit after the sync is the barrier that the append has happened — not
  // a timer (a 400 ms wait let the unfixed code pass under load).
  const rosterHits: number[] = [];
  await page.route((url) => url.pathname === '/api/sessions', (route) => {
    rosterHits.push(syncs.length);
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ sessions: [], truncated: false }) });
  });
  await page.goto('/');
  const yours = page.getByRole('article', { name: 'Your message' });
  await expect(yours).toHaveCount(1); // the first load: one turn, the cursor at 2
  await expect(page.getByText('AMD vs NVIDIA?')).toHaveCount(1);

  // A send: the exchange lands, then the reconcile syncs from the cursor —
  // and the server answers with everything it has.
  const box = page.getByRole('textbox', { name: 'Message Botworks' });
  await box.fill('and the margins?');
  await box.press('Enter');
  await expect(page.getByText('Thin, and thinning.')).toHaveCount(1, { timeout: 10000 }); // the reply landed
  const reconciled = () => {
    const i = syncs.findIndex((s) => s.session === 'default' && s.after === '2' && s.served === 4);
    return i >= 0 && rosterHits.some((n) => n >= i + 1); // a roster request asked at or after that sync (the sync itself is entry i + 1)
  };
  await expect.poll(reconciled).toBe(true);
  await settleFrames(page);

  await expect(yours).toHaveCount(2); // the old turn and the new one — not the old one twice
  await expect(page.getByText('AMD vs NVIDIA?')).toHaveCount(1);
  await expect(page.getByText('Pulling the filings first.')).toHaveCount(1);
  await expect(page.getByRole('article', { name: /Assistant/ })).toHaveCount(2);
});

test('research session: a frame-driven refresh does not duplicate a turn when the server re-serves the transcript', async ({ page }) => {
  await page.route('**/api/wards', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ vault_root: '/v', wards: [{ name: 'stock-analysis', archetype: 'research', lint_status: 'clean', finding_count: 0 }] }) }));
  await page.route((url) => url.pathname === '/api/sessions', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ sessions: [
    { id: 'default', type: 'chat', status: 'completed', updated_at: NOW },
    { id: 'r-stock', type: 'research', title: 'Stock analysis', status: 'completed', ward: 'stock-analysis', updated_at: NOW },
  ], truncated: false }) }));
  const syncs: { after: string }[] = [];
  // The misbehaving server for the research session: the same rows forever.
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    syncs.push({ after: new URL(route.request().url()).searchParams.get('after_seq') ?? '' });
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: before, next_cursor: 2, truncated: false }) });
  });
  await page.route((url) => /^\/api\/sessions\/[^/]+\/state$/.test(url.pathname), (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ session: { id: 'r-stock', type: 'research', title: 'Stock analysis', status: 'completed', ward: 'stock-analysis', updated_at: NOW }, executions: [] }) }));
  // The quick chat's stream (if any) says nothing; the research stream
  // opens at once but says nothing until released — after the load.
  await page.route((url) => url.pathname === '/api/sessions/default/events', (route) => route.fulfill({ status: 200, contentType: 'text/event-stream', body: '' }));
  let release!: () => void;
  const gate = new Promise<void>((resolve) => { release = resolve; });
  await page.route((url) => url.pathname === '/api/sessions/r-stock/events', async (route) => {
    await gate;
    const frame = { id: 'e1', kind: 'tool_call', execution_id: 'exec-root-1', agent: 'root', tool: 'ward_use', text: 'ward_use' };
    return route.fulfill({ status: 200, contentType: 'text/event-stream', body: `event: tool_call\ndata: ${JSON.stringify(frame)}\n\n` });
  });

  await page.goto('/');
  await page.getByRole('navigation', { name: /Workspace navigation/ }).getByRole('button', { name: /Stock analysis/ }).click();
  // The transcript's own rows (the Context tab also shows the turn's gist).
  const yours = page.getByRole('article', { name: 'Your message' });
  const theirs = page.locator('article', { hasText: 'Pulling the filings first.' });
  await expect(yours).toHaveCount(1); // the research transcript loaded; its cursor is 2
  await expect(theirs).toHaveCount(1);

  // One timeline frame: the coalescer (120 ms) arms refreshTranscript from
  // the cursor; the server answers with everything it has.
  const refreshed = page.waitForResponse((res) => res.url().includes('session_id=r-stock') && res.url().includes('after_seq=2'));
  release();
  await refreshed;
  await settleFrames(page);

  await expect(yours).toHaveCount(1);
  await expect(theirs).toHaveCount(1);
  expect(syncs.filter((s) => s.after === '2').length).toBeGreaterThanOrEqual(1);
});
