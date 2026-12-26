// @scenario:memory.flagged — the web side of the route the Go scenario
// proves against the real binary: the dream flags, the operator decides.
// The Flagged tab carries the count before it is opened; the pane files the
// records under their first flag; Delete is the bulk forget behind a
// confirmation; Keep removes one flag and leaves the record; a proposed
// correction is never "kept". Route-mocked daemon, the last registration
// winning over the abort-all.

import { test, expect, type Locator, type Page } from './helpers';

const NOW = '2026-12-01T12:00:00Z';
const record = (over: Record<string, unknown> = {}) => ({
  id: 'mem_x', kind: 'fact', subject: 'user', content: '', tags: [], confidence: 0.6, status: 'active',
  provenance: { source: 'distiller', session_id: 'sess_1' }, mention_count: 1, created_at: NOW, updated_at: NOW, entities: [], ...over,
});

type Row = { record: ReturnType<typeof record>; flags: string[] };
type Call = { kind: 'forget' | 'unflag'; ids: string[]; flag?: string };

function fixture(): Row[] {
  return [
    { record: record({ id: 'mem_stale', content: 'Keeps a field notebook by the desk' }), flags: ['stale'] },
    { record: record({ id: 'mem_tea', content: 'Prefers tea over coffee' }), flags: ['consolidated'] },
    { record: record({ id: 'mem_dup', content: 'Reviews pull requests each morning' }), flags: ['merge_candidate'] },
    { record: record({ id: 'mem_cand', kind: 'correction', content: 'I work from the Paris office now.' }), flags: ['correction'] },
  ];
}

const counts = (rows: Row[]) => ({
  stale: rows.filter((r) => r.flags.includes('stale')).length,
  consolidated: rows.filter((r) => r.flags.includes('consolidated')).length,
  merge_candidate: rows.filter((r) => r.flags.includes('merge_candidate')).length,
  correction: rows.filter((r) => r.flags.includes('correction')).length,
});

async function stub(page: Page, opts: { rows?: Row[]; refuseForget?: string; flaggedDown?: boolean } = {}) {
  const state = { rows: opts.rows ?? fixture() };
  const calls: Call[] = [];
  await page.route((url) => url.pathname.startsWith('/api/') || url.pathname === '/healthz', (route) => route.abort('failed'));
  // The tab's count rides the health answer (the view's request budget forbids a read of its own).
  await page.route((url) => url.pathname === '/healthz', (route) => route.fulfill({ json: { service: 'zbotd', status: 'ok', version: 'test', memory: { embeddings: { model: 'm', producer: 'on', reason: '', pending: 0 }, flagged: { count: (opts.rows ?? fixture()).length, capped: false } } } }));
  await page.route('**/api/models', (route) => route.fulfill({ json: { models: [{ provider: 'zai', id: 'glm-5.3' }], refreshed_at: { zai: NOW } } }));
  await page.route('**/api/chat/default-model', (route) => route.fulfill({ json: { model: 'zai/glm-5.3' } }));
  await page.route('**/api/sessions?limit=100', (route) => route.fulfill({ json: { sessions: [{ id: 'default', type: 'chat', status: 'completed', updated_at: NOW }], truncated: false } }));
  await page.route('**/api/wards', (route) => route.fulfill({ json: { wards: [] } }));
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => route.fulfill({ json: { messages: [], next_cursor: 0, truncated: false } }));
  await page.route((url) => url.pathname === '/api/memory/flagged', (route) => {
    if (opts.flaggedDown) return route.abort('failed');
    return route.fulfill({ json: { counts: counts(state.rows), items: state.rows } });
  });
  await page.route((url) => url.pathname === '/api/memory/forget', (route) => {
    const { ids } = route.request().postDataJSON() as { ids: string[] };
    calls.push({ kind: 'forget', ids });
    if (opts.refuseForget) return route.fulfill({ status: 403, contentType: 'application/json', body: JSON.stringify({ code: 'token_required', message: opts.refuseForget }) });
    state.rows = state.rows.filter((r) => !ids.includes(r.record.id));
    return route.fulfill({ json: { forgotten: ids.length, unknown: 0, records: ids.length, relationships: 0, entities: 0, contributions: ids.length, mentions: 0 } });
  });
  await page.route((url) => url.pathname === '/api/memory/unflag', (route) => {
    const { ids, flag } = route.request().postDataJSON() as { ids: string[]; flag: string };
    calls.push({ kind: 'unflag', ids, flag });
    for (const r of state.rows) {
      if (ids.includes(r.record.id)) r.flags = r.flags.filter((f) => (flag === 'merge_candidate' ? f !== 'merge_candidate' : f !== flag));
    }
    state.rows = state.rows.filter((r) => r.flags.length > 0);
    return route.fulfill({ json: { unflagged: ids.length, unknown: 0 } });
  });
  return { state, calls };
}

test('@scenario:memory.flagged the Flagged tab counts before it is opened; records are filed by flag; Delete is confirmed and sent as the bulk forget; Keep removes the flag; a correction is never kept', async ({ page }) => {
  const { calls } = await stub(page);
  await page.goto('/');
  await page.getByRole('button', { name: 'Memory', exact: true }).click();
  const view = page.getByRole('region', { name: 'Memory' });
  const tabs = view.getByRole('tablist', { name: 'Memory panes' });
  // The count rides the tab before the pane is ever opened.
  const tab = tabs.getByRole('tab', { name: /Flagged/ });
  await expect(tab).toContainText('· 4');
  await tab.click();
  const panel = view.getByRole('tabpanel', { name: /Flagged/ });
  await expect(panel).toContainText('1 stale · 1 consolidated · 1 near-duplicate · 1 proposed correction');
  // Filed under the first flag, in the dream's order, each with its reason.
  await expect(panel.getByRole('heading', { name: /^Stale/ })).toBeVisible();
  await expect(panel.getByRole('heading', { name: /^Consolidated/ })).toBeVisible();
  await expect(panel.getByRole('heading', { name: /^Near-duplicate/ })).toBeVisible();
  await expect(panel.getByRole('heading', { name: /^Proposed correction/ })).toBeVisible();
  await expect(panel.getByText('No recall has returned it in 90 days', { exact: false })).toBeVisible();
  // A flagged record is shown for a flag, not a match: no "Why this matched" on these cards (the Records pane keeps it).
  await expect(panel.getByText('Why this matched')).toHaveCount(0);
  await expect(panel.getByRole('article').first()).toContainText('Keeps a field notebook by the desk');
  // Nothing is selected: both decisions wait — dressed in the app's ONE button system
  // (.studio-btn; the .primary/.secondary aliases are Settings-only and style nothing here).
  const deleteBtn = panel.getByRole('button', { name: /Delete/ });
  const keepBtn = panel.getByRole('button', { name: /Keep/ });
  await expect(deleteBtn).toBeDisabled();
  await expect(keepBtn).toBeDisabled();
  await expect(deleteBtn).toHaveClass(/studio-btn/);
  await expect(keepBtn).toHaveClass(/studio-btn/);
  // A bare base button has no border and no background. The system's danger variant is outlined (a strong border,
  // no fill); its quiet secondary has a surface and a border; both carry the control radius.
  const dress = (button: Locator) => button.evaluate((el: HTMLElement) => { const c = getComputedStyle(el); return { border: c.borderTopWidth, background: c.backgroundColor, radius: c.borderTopLeftRadius }; });
  const danger = await dress(deleteBtn);
  expect(danger.border).not.toBe('0px');
  expect(danger.radius).not.toBe('0px');
  const quiet = await dress(keepBtn);
  expect(quiet.border).not.toBe('0px');
  expect(quiet.background).not.toBe('rgba(0, 0, 0, 0)');
  // Select the stale record and delete it — the app's shared confirm card asks first.
  await panel.getByRole('checkbox', { name: /Select Keeps a field notebook/ }).check();
  await panel.getByRole('button', { name: /Delete 1 selected/ }).click();
  const card = page.getByRole('alertdialog', { name: 'Delete 1 record?' });
  await expect(card).toContainText('will be permanently deleted. This cannot be undone');
  // Cancel takes focus when the card opens, and closes it back onto the button that opened it.
  await expect(card.getByRole('button', { name: 'Cancel' })).toBeFocused();
  await card.getByRole('button', { name: 'Cancel' }).click();
  await expect(card).toHaveCount(0);
  await expect(deleteBtn).toBeFocused();
  expect(calls).toHaveLength(0); // cancelled: nothing sent
  await panel.getByRole('button', { name: /Delete 1 selected/ }).click();
  await card.getByRole('button', { name: 'Delete 1 record' }).click();
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  await expect(panel.getByRole('status')).toHaveText(/Deleted 1 record — permanently/);
  expect(calls[0]).toEqual({ kind: 'forget', ids: ['mem_stale'] });
  await expect(tab).toContainText('· 3');
  // Keep does not ask — a flag comes back if the reason stands: the near-duplicate loses its flag, the record stays.
  await panel.getByRole('checkbox', { name: /Select Reviews pull requests/ }).check();
  await panel.getByRole('button', { name: /Keep 1 selected/ }).click();
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  await expect(panel.getByRole('status')).toHaveText(/Kept 1 record — the flag is gone, the record stays/);
  expect(calls[1]).toEqual({ kind: 'unflag', ids: ['mem_dup'], flag: 'merge_candidate' });
  await expect(panel.getByRole('heading', { name: /^Near-duplicate/ })).toHaveCount(0);
  await expect(tab).toContainText('· 2');
  // A proposed correction is decided in the proposals card: Delete is offered, Keep is not.
  await panel.getByRole('checkbox', { name: /Select I work from the Paris office/ }).check();
  await expect(panel.getByRole('button', { name: /Delete 1 selected/ })).toBeEnabled();
  await expect(panel.getByRole('button', { name: /Keep 1 selected/ })).toBeDisabled();
  await expect(panel.getByRole('button', { name: /Keep 1 selected/ })).toHaveAttribute('title', /applied or dismissed in Settings/);
});

test('the Flagged pane\'s honest states: nothing flagged, the daemon unreachable with a retry, a refused delete said and the selection kept', async ({ page }) => {
  // Nothing flagged.
  await stub(page, { rows: [] });
  await page.goto('/');
  await page.getByRole('button', { name: 'Memory', exact: true }).click();
  const view = page.getByRole('region', { name: 'Memory' });
  await view.getByRole('tab', { name: /Flagged/ }).click();
  const panel = view.getByRole('tabpanel', { name: /Flagged/ });
  await expect(panel.getByRole('status')).toHaveText(/Nothing is flagged/);
  await page.close();

  // Unreachable: said, with a retry that reads again.
  const page2 = await page.context().newPage();
  await stub(page2, { flaggedDown: true });
  await page2.goto('/');
  await page2.getByRole('button', { name: 'Memory', exact: true }).click();
  const view2 = page2.getByRole('region', { name: 'Memory' });
  await view2.getByRole('tab', { name: /Flagged/ }).click();
  const panel2 = view2.getByRole('tabpanel', { name: /Flagged/ });
  await expect(panel2.getByRole('alert')).toContainText('Could not read the flagged records');
  await expect(panel2.getByRole('button', { name: 'Retry' })).toBeVisible();
  await page2.close();

  // A refused delete: the daemon's words INSIDE the card, the card stays open, nothing "deleted";
  // after Cancel the selection is kept for another try.
  const page3 = await page.context().newPage();
  const { calls } = await stub(page3, { refuseForget: 'an exposed daemon needs server.api_token before records can be forgotten remotely' });
  await page3.goto('/');
  await page3.getByRole('button', { name: 'Memory', exact: true }).click();
  const view3 = page3.getByRole('region', { name: 'Memory' });
  await view3.getByRole('tab', { name: /Flagged/ }).click();
  const panel3 = view3.getByRole('tabpanel', { name: /Flagged/ });
  await panel3.getByRole('checkbox', { name: /Select Keeps a field notebook/ }).check();
  await panel3.getByRole('button', { name: /Delete 1 selected/ }).click();
  const card3 = page3.getByRole('alertdialog', { name: 'Delete 1 record?' });
  await card3.getByRole('button', { name: 'Delete 1 record' }).click();
  await expect(card3.getByRole('alert')).toContainText('an exposed daemon needs server.api_token');
  await expect(panel3.getByRole('status')).toHaveCount(0);
  expect(calls).toHaveLength(1);
  await card3.getByRole('button', { name: 'Cancel' }).click();
  await expect(card3).toHaveCount(0);
  await expect(panel3.getByRole('checkbox', { name: /Select Keeps a field notebook/ })).toBeChecked();
});
