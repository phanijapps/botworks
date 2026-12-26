import { test, expect, type Page } from './helpers';

// Delegation on the ADK spine (engine-adk-spine, decision D1): the engine
// offers one task tool per agent — `delegate_<agent>` with a single
// `task` argument — instead of the legacy dispatch tool. The thread's
// pills, the slideout, the Work tab's nesting and turn boundaries, and the
// Context roster must recognize the per-agent shape exactly as they
// recognize `delegate_agent` (legacy rows keep working — run-legibility
// spec). Route-mocked daemon; two calls in ONE root row (the hard case).

const NOW = '2026-11-27T20:00:00Z';
const SID = 'r-spine';
const ROOT = 'exec-root-spine';
const CHILD_RESEARCH = 'exec-child-research-agent-1';
const CHILD_BUILDER = 'exec-child-builder-agent-2';

const call = (id: string, name: string, args: unknown) => ({ id, function: { name, arguments: JSON.stringify(args) } });

const TRANSCRIPT = [
  { id: 'u1', seq: 1, role: 'user', agent: 'root', execution_id: ROOT, content: 'Research the rupee and build the charts.', created_at: NOW },
  // ONE root intent row, TWO per-agent delegation calls (task only — no agent argument).
  { id: 'a1', seq: 2, role: 'assistant', agent: 'root', execution_id: ROOT, content: 'Delegating research and the charts.', tool_calls: JSON.stringify([call('c1', 'delegate_research-agent', { task: 'research INR pressures' }), call('c2', 'delegate_builder-agent', { task: 'build charts' })]), created_at: NOW },
  { id: 'u2', seq: 3, role: 'user', agent: 'research-agent', execution_id: CHILD_RESEARCH, content: 'research INR pressures', created_at: NOW },
  { id: 'r1', seq: 4, role: 'assistant', agent: 'research-agent', execution_id: CHILD_RESEARCH, content: '**Pressures on the Indian Rupee** — oil imports, FPI outflows, trade deficit, RBI intervention, Fed policy.', created_at: NOW },
  { id: 't1', seq: 5, role: 'tool', agent: 'root', execution_id: ROOT, tool_name: 'delegate_research-agent', tool_call_id: 'c1', content: '**Pressures on the Indian Rupee** — oil imports, FPI outflows, trade deficit, RBI intervention, Fed policy.', created_at: NOW },
  { id: 'u3', seq: 6, role: 'user', agent: 'builder-agent', execution_id: CHILD_BUILDER, content: 'build charts', created_at: NOW },
  { id: 'a3', seq: 7, role: 'assistant', agent: 'builder-agent', execution_id: CHILD_BUILDER, content: '', tool_calls: JSON.stringify([call('c3', 'read', { path: 'reports/data.csv' }), call('c4', 'write', { path: 'reports/chart.png' })]), created_at: NOW },
  { id: 't2', seq: 8, role: 'tool', agent: 'builder-agent', execution_id: CHILD_BUILDER, tool_name: 'read', tool_call_id: 'c3', content: 'date,rate\n…', created_at: NOW },
  { id: 't3', seq: 9, role: 'tool', agent: 'builder-agent', execution_id: CHILD_BUILDER, tool_name: 'write', tool_call_id: 'c4', content: 'wrote 12 bytes', created_at: NOW },
  { id: 'r2', seq: 10, role: 'assistant', agent: 'builder-agent', execution_id: CHILD_BUILDER, content: 'Built two charts: USDINR_12m.png and Peer_comparison.png.', created_at: NOW },
  { id: 't4', seq: 11, role: 'tool', agent: 'root', execution_id: ROOT, tool_name: 'delegate_builder-agent', tool_call_id: 'c2', content: 'Built two charts…', created_at: NOW },
  { id: 'a4', seq: 12, role: 'assistant', agent: 'root', execution_id: ROOT, content: '**Pressures on the Indian Rupee.** The rupee depreciated 6.4% in two legs.', created_at: NOW },
  // A later user turn: the Work panel must start a NEW turn, not absorb it
  // into the delegation's turn (the per-agent result has to close the open
  // delegation exactly like a `delegate_agent` result does).
  { id: 'u5', seq: 13, role: 'user', agent: 'root', execution_id: ROOT, content: 'Which driver is largest?', created_at: NOW },
  { id: 'a5', seq: 14, role: 'assistant', agent: 'root', execution_id: ROOT, content: 'Oil import costs — the largest driver.', created_at: NOW },
];

const EXECUTIONS = [
  { id: ROOT, agent: 'root', role: 'root', status: 'completed', tokens_in: 721214, tokens_out: 36832, started_at: NOW, finished_at: NOW },
  { id: CHILD_RESEARCH, parent_id: ROOT, agent: 'research-agent', role: 'delegated', status: 'completed', tokens_in: 1102, tokens_out: 7961, started_at: NOW, finished_at: NOW },
  { id: CHILD_BUILDER, parent_id: ROOT, agent: 'builder-agent', role: 'delegated', status: 'completed', tokens_in: 284089, tokens_out: 16814, started_at: NOW, finished_at: NOW },
];

async function mockDaemon(page: Page, laterWork = 0) {
  await page.route((url) => url.pathname === '/api/models', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ provider: 'zai', id: 'glm-5.3' }], refreshed_at: { zai: NOW } }) }));
  await page.route((url) => url.pathname === '/api/chat/default-model', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ model: 'zai/glm-5.3' }) }));
  await page.route('**/api/sessions?limit=100', (route) => route.fulfill({
    status: 200, contentType: 'application/json',
    body: JSON.stringify({ sessions: [
      { id: 'default', type: 'chat', status: 'completed', updated_at: NOW },
      { id: SID, type: 'research', status: 'completed', ward: 'stock-analysis', title: 'Spine delegations', updated_at: NOW },
    ], truncated: false }),
  }));
  await page.route('**/api/wards', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ wards: [] }) }));
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const u = new URL(route.request().url());
    const sid = u.searchParams.get('session_id') ?? 'default';
    const after = Number(u.searchParams.get('after_seq') ?? '0');
    const rows = sid === SID ? TRANSCRIPT.filter((m) => m.seq > after) : [];
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: rows, next_cursor: rows.length ? rows[rows.length - 1].seq : after, truncated: false }) });
  });
  await page.route((url) => /^\/api\/sessions\/[^/]+\/state$/.test(url.pathname), (route) => {
    const sid = new URL(route.request().url()).pathname.split('/')[3];
    const body: Record<string, unknown> = { session: { id: sid, type: sid === 'default' ? 'chat' : 'research', status: 'completed', ward: sid === 'default' ? undefined : 'stock-analysis', updated_at: NOW } };
    if (sid === SID) {
      body.intent_analysis = { status: 'analyzed', primary_intent: 'analyze-inr-usd-pressures', complexity: 'M', step_budget: 8, approach: 'graph', ward_name: 'stock-analysis' };
      body.executions = EXECUTIONS;
    }
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
  });
  await page.route((url) => url.pathname === `/api/sessions/${SID}/events`, (route) => {
    const frames = [
      'event: delegation_started\ndata: ' + JSON.stringify({ id: 'e1', kind: 'delegation_started', agent: 'research-agent', execution_id: CHILD_RESEARCH, text: 'Delegated to research-agent: research INR pressures', delegation: { child_agent: 'research-agent', task: 'research INR pressures', execution_id: CHILD_RESEARCH } }),
      'event: delegation_completed\ndata: ' + JSON.stringify({ id: 'e2', kind: 'delegation_completed', agent: 'research-agent', execution_id: CHILD_RESEARCH, text: 'research-agent finished (completed)', delegation: { child_agent: 'research-agent', task: 'research INR pressures', execution_id: CHILD_RESEARCH, tokens_in: 1102, tokens_out: 7961, duration_ms: 84000, status: 'completed', handoff: {
        status: 'COMPLETED', outcome: 'UNVERIFIED', model: 'zai/glm-5.3-flash',
        response: { summary: 'Drafted the analysis but could not verify the sources.', ref: 'msg-tool-saved' },
        next_steps: [{ task: 'Verify against Reserve Bank data.', required: true }],
        artifacts: [{ path: 'reports/draft.md', description: 'Research draft', state: 'PRESENT' }],
      } } }),
      'event: delegation_started\ndata: ' + JSON.stringify({ id: 'e3', kind: 'delegation_started', agent: 'builder-agent', execution_id: CHILD_BUILDER, text: 'Delegated to builder-agent: build charts', delegation: { child_agent: 'builder-agent', task: 'build charts', execution_id: CHILD_BUILDER } }),
      'event: delegation_completed\ndata: ' + JSON.stringify({ id: 'e4', kind: 'delegation_completed', agent: 'builder-agent', execution_id: CHILD_BUILDER, text: 'builder-agent finished (completed)', delegation: { child_agent: 'builder-agent', task: 'build charts', execution_id: CHILD_BUILDER, tokens_in: 284089, tokens_out: 16814, duration_ms: 372000, status: 'completed' } }),
    ];
    for (let i = 0; i < laterWork; i++) {
      frames.push('event: agent_step\ndata: ' + JSON.stringify({ id: `later-${i}`, kind: 'agent_step', text: 'Later work' }));
    }
    return route.fulfill({ status: 200, contentType: 'text/event-stream', body: frames.join('\n\n') + '\n\n' });
  });
}

async function openSession(page: Page) {
  await page.goto('/');
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  await nav.locator('.ward-row', { hasText: 'stock-analysis' }).click({ force: true });
  await expect(page.locator('.analysis-chip')).toContainText('analyze-inr-usd-pressures');
}

test('replayed handoff keeps provenance and details after later work fills the Timeline', async ({ page }) => {
  await mockDaemon(page, 210);
  await openSession(page);
  // The delegation happened in an EARLIER turn, which the Work tab now
  // collapses to one line (past work folds as a unit). Open that turn.
  // The right panel is open by default for research; make that explicit so
  // the collapsed-turn lookup below never races the dock.
  const toggle = page.getByRole('button', { name: 'Toggle right sidebar' });
  if ((await toggle.getAttribute('aria-expanded')) !== 'true') await toggle.click();
  // The handoff arrives by SSE replay AFTER the panel's first render (the
  // replay-built card carries no provenance). Wait for the event-built card
  // — the one with the task text — before locating its turn.
  await expect(page.locator('.delegation-card', { hasText: 'research INR pressures' })).toHaveCount(1);
  // The delegation lives in an EARLIER turn, collapsed to one line (past
  // work folds as a unit). Open it first — a role query cannot see inside a
  // collapsed <details> — then resolve the card against the visible tree.
  const turn = page.locator('details.work-turn', { has: page.locator('.delegation-card', { hasText: 'research INR pressures' }) });
  await expect(turn).toHaveCount(1);
  if (!(await turn.evaluate((el) => (el as HTMLDetailsElement).open))) await turn.locator(':scope > summary').click();
  const card = page.getByRole('group', { name: 'Delegation research-agent' });
  await expect(card).toContainText('Unverified');
  await expect(card).toContainText('Model: zai/glm-5.3-flash');
  // The exclusive turn group can re-close this turn; make sure it is open,
  // then resolve the handoff's own <details> fresh.
  if (!(await turn.evaluate((el) => (el as HTMLDetailsElement).open))) await turn.locator(':scope > summary').click();
  const details = page.getByRole('group', { name: 'Delegation research-agent' }).locator('summary', { hasText: 'Handoff details' });
  await details.focus();
  await page.keyboard.press('Enter');
  await expect(card.getByText('Drafted the analysis but could not verify the sources.')).toBeVisible();
  await expect(card.getByText('Verify against Reserve Bank data.', { exact: false })).toBeVisible();
  await expect(card.getByText('Present at handoff', { exact: false })).toBeVisible();
  await expect(card.getByText('Full response saved in the session.', { exact: false })).toBeVisible();
  await expect(page.getByRole('group', { name: 'Delegation builder-agent' })).not.toContainText('Model:');
});

test('per-agent delegation tools render as pills and slideouts with the agent from the tool name', async ({ page }) => {
  await mockDaemon(page);
  await openSession(page);
  const pills = page.locator('.delegation-pill');
  await expect(pills).toHaveCount(2);
  await expect(pills.nth(0)).toContainText('research-agent');
  await expect(pills.nth(1)).toContainText('builder-agent');
  // One answer per turn (the root's last assistant row is THE answer).
  await expect(page.getByRole('article', { name: 'Final answer' })).toHaveCount(2);
  await pills.nth(1).click();
  const dialog = page.getByRole('dialog', { name: 'Delegation to builder-agent' });
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText('build charts');
  await expect(dialog).toContainText('completed · 284.1k → 16.8k tokens');
  const readStep = dialog.getByRole('button', { name: /Read/ });
  await readStep.click();
  await expect(dialog).toContainText('reports/data.csv');
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(pills.nth(1)).toBeFocused();
});

test('the Work tab nests each agent\'s steps under the shared delegation step and starts a new turn for the next user row; Context lists both agents', async ({ page }) => {
  await mockDaemon(page);
  await openSession(page);
  const work = page.getByRole('tabpanel', { name: 'Work' });
  await expect(work).toBeVisible();
  // Turns fold: the delegation's turn is an EARLIER one, collapsed (the
  // latest is the open one). The turns are a native EXCLUSIVE accordion
  // (`<details name="session-turns">`) whose `open` is re-applied on every
  // replay update — so a turn opened too early is closed again. Locate the
  // turn by its replay-built summary (the step counts), open it, and re-open
  // it right before the one click that needs it visible (the pattern of the
  // handoff test above). A loop over all closed turns timed out 1-in-4,
  // reproduced on main.
  const turn = work.locator('details.work-turn', { hasText: 'Research the rupee and build the charts.' });
  await expect(turn).toContainText('4 steps · 2 delegations');
  const ensureOpen = async () => {
    if (!(await turn.evaluate((el) => (el as HTMLDetailsElement).open))) await turn.locator(':scope > summary').click();
  };
  // Two delegation calls in ONE root intent row are one Work step (a mixed
  // row is named by its majority/first tool; the other call lists in the
  // expansion) — named from the tool NAME, with the task gist, not raw JSON.
  const delegation = work.locator('.step.delegation');
  await expect(delegation).toHaveCount(1);
  await expect(delegation).toContainText('Delegated');
  await expect(delegation).toContainText('research-agent');
  // expand: the calls list, the outcomes and the nested children — the
  // click needs the turn visible, so open it and click in one retried step.
  await expect(async () => {
    await ensureOpen();
    await delegation.locator('button.step-row').first().click({ timeout: 2000 });
  }).toPass();
  await expect(delegation).toContainText('delegate_builder-agent');
  await expect(delegation).toContainText('build charts');
  // The builder's attributed tool rows nest under the step (per-call
  // matching): its read+write merge into one child row. The research
  // child's report is a content-only row — it shows through its pill and
  // slideout (see the first test), never as a Work step.
  await expect(delegation).toContainText('Read reports/data.csv');
  const childRows = delegation.locator('.children .step.child');
  await expect(childRows).toHaveCount(1);
  await expect(childRows.first()).toContainText('builder-agent');
  // The per-agent results close their delegations: the follow-up user row
  // opens a SECOND Work turn instead of being absorbed.
  await expect(work.locator('details.work-turn')).toHaveCount(2);
  await expect(work).toContainText('Which driver is largest?');
  // The Context tab's Agents roster derives both agents from the tool names.
  await page.getByRole('tab', { name: 'Context' }).click();
  const agents = page.getByRole('region', { name: 'Agents' });
  await expect(agents).toContainText('research-agent');
  await expect(agents).toContainText('builder-agent');
});
