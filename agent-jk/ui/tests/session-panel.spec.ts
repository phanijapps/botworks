// Session panel redesign: Work answers "what happened / what's happening /
// what can I do" with NOW on top and the past collapsed; Session shows the
// ward, the deliverables it wrote, and deduped agents. Tabs follow the
// Modern Web Guidance "tabs" guide (aria-selected + underline shape).
import { test, expect, type Page } from './helpers' // the hermetic preferences daemon: a spec that skips the helpers reaches the LIVE daemon through the dev proxy;

// Keep this panel test independent of the user's live ward and session data.
async function mockPanelSession(page: Page) {
  const sid = 'panel-fixture';
  const older = '2026-11-24T10:00:00Z';
  const newer = '2026-11-24T11:00:00Z';
  const agents = ['writing-agent', 'writing-agent', 'research-agent', 'builder-agent', 'reviewer-agent'];
  const calls = [
    { id: 'ward-call', function: { name: 'ward_use', arguments: JSON.stringify({ name: 'india-econ-factcheck' }) } },
    ...agents.map((agent, i) => ({ id: `delegate-${i}`, function: { name: 'delegate_agent', arguments: JSON.stringify({ agent, task: `Task for ${agent}` }) } })),
    ...Array.from({ length: 82 }, (_, i) => ({ id: `read-${i}`, function: { name: 'read', arguments: JSON.stringify({ path: `sources/${i}.md` }) } })),
  ];
  const rows: Record<string, unknown>[] = [
    { id: 'old-user', seq: 1, role: 'user', agent: 'root', content: 'Earlier research', created_at: older },
    { id: 'old-ward', seq: 2, role: 'assistant', agent: 'root', content: '', tool_calls: JSON.stringify(calls.slice(0, 1)), created_at: older },
    { id: 'ward-result', seq: 3, role: 'tool', agent: 'root', tool_name: 'ward_use', tool_call_id: 'ward-call', content: 'done', created_at: older },
    { id: 'old-assistant', seq: 4, role: 'assistant', agent: 'root', content: '', tool_calls: JSON.stringify(calls.slice(1)), created_at: older },
    ...calls.slice(1).map((call, i) => ({ id: `result-${i}`, seq: i + 5, role: 'tool', agent: 'root', tool_name: call.function.name, tool_call_id: call.id, content: 'done', created_at: older })),
    { id: 'new-user', seq: 92, role: 'user', agent: 'root', content: 'Follow-up research', created_at: newer },
    { id: 'new-answer', seq: 93, role: 'assistant', agent: 'root', content: 'Completed answer', created_at: newer },
  ];
  const session = { id: sid, type: 'research', title: 'India economy fact check', status: 'completed', ward: 'india-econ-factcheck', updated_at: newer };
  await page.route((url) => url.pathname === '/api/models', (route) => route.fulfill({ json: { models: [], refreshed_at: {} } }));
  await page.route((url) => url.pathname === '/api/chat/default-model', (route) => route.fulfill({ json: { model: '' } }));
  await page.route((url) => url.pathname === '/api/wards', (route) => route.fulfill({ json: { wards: [{ name: 'india-econ-factcheck', archetype: 'research', lint_status: 'clean', finding_count: 0 }] } }));
  await page.route((url) => url.pathname === '/api/wards/india-econ-factcheck', (route) => route.fulfill({ json: { name: 'india-econ-factcheck', archetype: 'research' } }));
  await page.route((url) => url.pathname === '/api/sessions', (route) => route.fulfill({ json: { sessions: [{ id: 'default', type: 'chat', status: 'completed', updated_at: older }, session], truncated: false } }));
  await page.route((url) => url.pathname === `/api/sessions/${sid}/state`, (route) => route.fulfill({ json: { session, executions: [{ id: 'exec-root-panel', agent: 'root', role: 'root', status: 'completed', tokens_in: 0, tokens_out: 0, started_at: older, finished_at: newer }] } }));
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    const url = new URL(route.request().url());
    const after = Number(url.searchParams.get('after_seq') ?? 0);
    const found = url.searchParams.get('session_id') === sid ? rows.filter((row) => Number(row.seq) > after) : [];
    return route.fulfill({ json: { messages: found, next_cursor: found.length ? found[found.length - 1].seq : after, truncated: false } });
  });
  await page.route((url) => url.pathname === `/api/sessions/${sid}/events`, (route) => {
    const handoff = { status: 'COMPLETED', outcome: 'SUCCEEDED', model: null, response: { summary: 'done' }, next_steps: [], artifacts: [
      { path: 'outputs/report-upa-nda-factcheck.md', state: 'WRITE_OBSERVED' }, { path: 'outputs/chart-one.png', state: 'WRITE_OBSERVED' },
    ] };
    const event = { id: 'handoff', kind: 'delegation_completed', timestamp: older, execution_id: 'exec-child', delegation: { child_agent: 'writing-agent', execution_id: 'exec-child', status: 'completed', handoff } };
    const recall = [
      { id: 'old-recall', kind: 'memory_recall_context', timestamp: newer, execution_id: 'exec-root-panel',
        memory_recall_context: { goal_message_id: 'old-user', status: 'added', memory_count: 2, knowledge_count: 0 } },
      { id: 'new-recall', kind: 'memory_recall_context', timestamp: newer, execution_id: 'exec-root-panel',
        memory_recall_context: { goal_message_id: 'new-user', status: 'empty', memory_count: 0, knowledge_count: 0 } },
      { id: 'model-narration', kind: 'agent_step', timestamp: newer, execution_id: 'exec-root-panel',
        text: 'Automatic Alaya recall added 100 made-up records.' },
    ];
    return route.fulfill({ status: 200, contentType: 'text/event-stream',
      body: [event, ...recall].map((item) => `event: ${item.kind}\ndata: ${JSON.stringify(item)}\n\n`).join('') });
  });
}

async function openPanel(page: Page, tab: 'work' | 'context') {
  await mockPanelSession(page);
  await page.goto('/');
  // Wait for the conversation list before selecting its session.
  const row = page.getByRole('navigation', { name: /Workspace navigation/ }).getByRole('button', { name: /India economy fact check/ });
  await row.waitFor({ state: 'visible', timeout: 30000 });
  await row.click();
  // Wait for the fixture transcript before measuring the panel.
  await page.getByRole('complementary', { name: /Session context/ }).waitFor({ timeout: 30000 });
  await expect(page.getByText('Follow-up research').first()).toBeVisible();
  // Open the right panel if it is not showing. Decide from the PANEL's
  // presence, not the toggle's aria-expanded: the layout preference
  // persists across tests in a context, and reading the attribute right
  // after navigation races the store (a stale 'false' closed an open
  // panel in the full suite).
  const panel = page.getByRole('complementary', { name: /Session context/ }).filter({ has: page.getByRole('tablist', { name: 'Session panel' }) });
  if (!(await panel.isVisible().catch(() => false))) {
    await page.getByRole('button', { name: 'Toggle right sidebar' }).click();
  }
  await panel.waitFor();
  // Under the full suite the panel mounts and its header re-renders while
  // the roster/transcript loads; a tab queried in that window can be
  // detached mid-click. Retry the click until it sticks (aria-selected).
  const tabBtn = panel.getByRole('tab', { name: tab === 'work' ? /^Log$/ : /^Outputs$/ });
  await expect(async () => {
    await tabBtn.click({ timeout: 5000 });
    await expect(tabBtn).toHaveAttribute('aria-selected', 'true', { timeout: 3000 });
  }).toPass({ timeout: 30000 });
  await expect(tabBtn).toHaveAttribute('aria-selected', 'true');
  return panel;
}

test.describe('Work tab', () => {
  test('leads with the last result when idle, opens the latest turn, and collapses earlier turns to one line', async ({ page }, info) => {
    const panel = await openPanel(page, 'work');
    await expect(panel.locator('.now-card')).toContainText('completed');
    await expect(panel.locator('.now-card')).not.toContainText('0 prompt');
    const turns = panel.locator('details.work-turn');
    await expect(turns).toHaveCount(2);
    // The latest turn is open; the earlier 88-step one is a single summary line.
    await expect(turns.first()).toHaveAttribute('open', '');
    await expect(turns.nth(1)).not.toHaveAttribute('open', '');
    await expect(turns.nth(1).locator(':scope > summary')).toContainText('88 steps');
    const h = await turns.nth(1).evaluate((el) => Math.round(el.getBoundingClientRect().height));
    expect(h).toBeLessThan(48);
    // With the past collapsed, the scroll is bounded by the OPEN latest turn
    // alone (plus the now-card) — not by every earlier turn's steps. The
    // session's earlier turns total hundreds of steps; they contribute only
    // their one-line summaries.
    const body = panel.locator('.context-body.work');
    const scrollH = await body.evaluate((el) => el.scrollHeight);
	const viewportH = await body.evaluate((el) => el.clientHeight);
    const collapsed = await turns.nth(1).evaluate((el) => el.getBoundingClientRect().height);
    const latest = await turns.first().evaluate((el) => el.getBoundingClientRect().height);
    expect(collapsed).toBeLessThan(48);
    expect(scrollH).toBeLessThanOrEqual(Math.max(viewportH, latest + collapsed + 300));
    await info.attach('work-redesign', { body: await panel.first().screenshot(), contentType: 'image/png' });
    // Opening the earlier one closes the latest (exclusive group).
    await turns.nth(1).locator(':scope > summary').click();
    await expect(turns.nth(1)).toHaveAttribute('open', '');
    await expect(turns.first()).not.toHaveAttribute('open', '');
  });

  test('analysis and delegations live INSIDE their turn, not piled at the bottom', async ({ page }) => {
    const panel = await openPanel(page, 'work');
    // Every delegation card is inside a turn's body.
    const outside = await panel.evaluate(() => [...document.querySelectorAll('.delegation-card')].filter((c) => !c.closest('details.work-turn')).length);
    expect(outside).toBe(0);
    // Every analysis line is inside a turn's body.
    const analysisOutside = await panel.evaluate(() => [...document.querySelectorAll('.analysis-line')].filter((c) => !c.closest('details.work-turn')).length);
    expect(analysisOutside).toBe(0);
  });

  test('automatic memory recall is shown on the turn that received it', async ({ page }) => {
    const panel = await openPanel(page, 'work');
    const turns = panel.locator('details.work-turn');
    await expect(turns.first().getByText('Automatic Alaya recall added no records to this prompt.')).toBeVisible();
    await expect(turns.first().getByText('Automatic Alaya recall added 100 made-up records.')).toHaveCount(0);
    await turns.nth(1).locator(':scope > summary').click();
    await expect(turns.nth(1).getByText('Automatic Alaya recall added 2 memory and 0 knowledge records to this prompt.')).toBeVisible();
  });

  test('the hidden turn stays reachable by find-in-page and keyboard', async ({ page }) => {
    const panel = await openPanel(page, 'work');
    const earlier = panel.locator('details.work-turn').nth(1);
    await expect(earlier).not.toHaveAttribute('open', '');
    // Native <details>: hidden text is still in the DOM and findable.
    const inDom = await earlier.evaluate((el) => el.textContent?.includes('Entered ward'));
    expect(inDom).toBe(true);
    // Keyboard: summary is focusable and toggles with Enter/Space.
    await earlier.locator(':scope > summary').focus();
    await page.keyboard.press('Enter');
    await expect(earlier).toHaveAttribute('open', '');
  });
});

test.describe('Session (Context) tab', () => {
  test('shows deliverables and deduplicated agents', async ({ page }, info) => {
    const panel = await openPanel(page, 'context');
    await expect(panel.getByRole('heading', { name: /Files/ })).toBeVisible();
    await expect(panel.getByRole('region', { name: 'Ward' })).toHaveCount(0);
    const dels = panel.locator('.output-row');
    await expect(dels.filter({ hasText: 'outputs/report-upa-nda-factcheck' })).toHaveCount(1);
    await expect(dels.filter({ hasText: 'outputs/chart-' })).toHaveCount(1);
    await expect(dels.filter({ hasText: /^matplotlib\.use$/ })).toHaveCount(0); // prose false-positive filtered
    await panel.getByRole('tab', { name: 'Log' }).click();
    await expect(panel.locator('.agent-row')).toHaveCount(4);
    await expect(panel.locator('.agent-row > summary').first()).toContainText('writing-agent');
    await expect(panel.locator('.agent-row > summary').first()).toContainText('×2');
    await info.attach('session-redesign', { body: await panel.first().screenshot(), contentType: 'image/png' });
  });
});

test.describe('tab strip', () => {
  test('selected tab carries aria-selected and an underline shape (not colour alone)', async ({ page }) => {
    const panel = await openPanel(page, 'work');
    const work = panel.getByRole('tab', { name: /^Log$/ });
    const ctx = panel.getByRole('tab', { name: /^Outputs$/ });
    await expect(work).toHaveAttribute('aria-selected', 'true');
    await expect(ctx).toHaveAttribute('aria-selected', 'false');
    // The guide's shape indicator: a pseudo-element border on the selected tab.
    const after = await work.evaluate((el) => { const s = getComputedStyle(el, '::after'); return { content: s.content, border: s.borderBottomWidth, style: s.borderBottomStyle }; });
    expect(after.content).toBe('""');
    expect(parseFloat(after.border)).toBeGreaterThanOrEqual(2);
    await page.emulateMedia({ forcedColors: 'active' });
    expect(await work.evaluate((el) => getComputedStyle(el, '::after').borderBottomWidth)).toBe('2px');
    expect(await ctx.evaluate((el) => getComputedStyle(el, '::after').content)).toBe('none');
    // No aria-controls (the guide: no screen reader uses it).
    await expect(work).not.toHaveAttribute('aria-controls');
    // Arrow keys move selection (selection follows focus).
    await work.focus();
    await page.keyboard.press('ArrowRight');
    await expect(ctx).toHaveAttribute('aria-selected', 'true');
    await expect(work).toHaveAttribute('aria-selected', 'false');
  });
});
