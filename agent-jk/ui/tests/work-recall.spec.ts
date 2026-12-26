import { test, expect, type Page } from './helpers';

// "Memories returned by recall" in the Work tab (memory-browse): a
// memory_recall call's outcome renders as the records it returned —
// content, score, lanes — per call; an empty page says so; a malformed or
// failed outcome keeps the raw text. The tab proves what the call
// returned, never what the model used. Route-mocked daemon.

const NOW = '2026-11-30T12:00:00Z';
const SID = 'r-recall';
const ROOT = 'exec-root-recall';
const CHILD = 'exec-child-research-agent-1';
const CHILD2 = 'exec-child-research-agent-2';
const call = (id: string, name: string, args: unknown) => ({ id, function: { name, arguments: JSON.stringify(args) } });
const hit = (id: string, content: string, score: number, lanes: string[]) => ({ record: { id, kind: 'fact', subject: 'user', content, confidence: 0.9, status: 'active', provenance: { source: 'distiller', session_id: 's9' }, mention_count: 1, created_at: NOW, updated_at: NOW }, score, lanes });

const PAGE = JSON.stringify({ items: [hit('mem_a', 'Uses pnpm as the package manager', 0.42, ['keyword', 'vector']), hit('mem_b', 'Prefers concise answers', 0.3, ['keyword'])] });
const TRANSCRIPT = [
  { id: 'u1', seq: 1, role: 'user', agent: 'root', execution_id: ROOT, content: 'What do I use for packages?', created_at: NOW },
  // three calls in one intent row: a page, an empty page, a malformed body
  { id: 'a1', seq: 2, role: 'assistant', agent: 'root', execution_id: ROOT, content: 'Checking memory.', tool_calls: JSON.stringify([call('c1', 'memory_recall', { query: 'package manager' }), call('c2', 'memory_recall', { query: 'nothing' }), call('c3', 'memory_recall', { query: 'broken' })]), created_at: NOW },
  { id: 't1', seq: 3, role: 'tool', agent: 'root', execution_id: ROOT, tool_name: 'memory_recall', tool_call_id: 'c1', content: PAGE, created_at: NOW },
  { id: 't2', seq: 4, role: 'tool', agent: 'root', execution_id: ROOT, tool_name: 'memory_recall', tool_call_id: 'c2', content: JSON.stringify({ items: [] }), created_at: NOW },
  { id: 't3', seq: 5, role: 'tool', agent: 'root', execution_id: ROOT, tool_name: 'memory_recall', tool_call_id: 'c3', content: 'error: alaya unavailable', created_at: NOW },
  // a page-like body that is NOT the tool's page (a string score) — kept raw, no invented evidence
  { id: 'a2', seq: 6, role: 'assistant', agent: 'root', execution_id: ROOT, content: 'One more check.', tool_calls: JSON.stringify([call('c4', 'memory_recall', { query: 'editor' })]), created_at: NOW },
  { id: 't4', seq: 7, role: 'tool', agent: 'root', execution_id: ROOT, tool_name: 'memory_recall', tool_call_id: 'c4', content: JSON.stringify({ items: [{ record: { id: 'mem_c', content: 'Uses Neovim' }, score: '0.9', lanes: ['keyword'] }] }), created_at: NOW },
  // a DELEGATED recall: the child agent's call renders under the delegation too
  { id: 'a3', seq: 8, role: 'assistant', agent: 'root', execution_id: ROOT, content: 'Delegating a check.', tool_calls: JSON.stringify([call('c5', 'delegate_research-agent', { task: 'check editors' })]), created_at: NOW },
  { id: 'u2', seq: 9, role: 'user', agent: 'research-agent', execution_id: CHILD, content: 'check editors', created_at: NOW },
  { id: 'a4', seq: 10, role: 'assistant', agent: 'research-agent', execution_id: CHILD, content: '', tool_calls: JSON.stringify([call('c6', 'memory_recall', { query: 'editors' })]), created_at: NOW },
  { id: 't5', seq: 11, role: 'tool', agent: 'research-agent', execution_id: CHILD, tool_name: 'memory_recall', tool_call_id: 'c6', content: JSON.stringify({ items: [hit('mem_d', 'Uses Neovim daily', 0.5, ['keyword', 'graph'])] }), created_at: NOW },
  { id: 't6', seq: 12, role: 'tool', agent: 'root', execution_id: ROOT, tool_name: 'delegate_research-agent', tool_call_id: 'c5', content: 'Editors checked.', created_at: NOW },
  // a MIXED child (a read and a recall in one intent row — named by its first tool) and a
  // repeated outcome id for the recall: rendered per actual call, keyed by position
  { id: 'a6', seq: 14, role: 'assistant', agent: 'root', execution_id: ROOT, content: 'One more delegation.', tool_calls: JSON.stringify([call('c7', 'delegate_research-agent', { task: 'mixed' })]), created_at: NOW },
  { id: 'u3', seq: 15, role: 'user', agent: 'research-agent', execution_id: CHILD2, content: 'mixed', created_at: NOW },
  { id: 'a7', seq: 16, role: 'assistant', agent: 'research-agent', execution_id: CHILD2, content: '', tool_calls: JSON.stringify([call('c8', 'read', { path: 'x.md' }), call('c9', 'memory_recall', { query: 'mixed' })]), created_at: NOW },
  { id: 't7', seq: 17, role: 'tool', agent: 'research-agent', execution_id: CHILD2, tool_name: 'read', tool_call_id: 'c8', content: 'x', created_at: NOW },
  { id: 't8', seq: 18, role: 'tool', agent: 'research-agent', execution_id: CHILD2, tool_name: 'memory_recall', tool_call_id: 'c9', content: JSON.stringify({ items: [hit('mem_e', 'Mixed recall rendered', 0.6, ['keyword'])] }), created_at: NOW },
  { id: 't9', seq: 19, role: 'tool', agent: 'research-agent', execution_id: CHILD2, tool_name: 'memory_recall', tool_call_id: 'c9', content: JSON.stringify({ items: [hit('mem_f', 'Repeated id', 0.5, ['keyword'])] }), created_at: NOW },
  { id: 't10', seq: 20, role: 'tool', agent: 'root', execution_id: ROOT, tool_name: 'delegate_research-agent', tool_call_id: 'c7', content: 'Mixed done.', created_at: NOW },
  { id: 'a5', seq: 13, role: 'assistant', agent: 'root', execution_id: ROOT, content: 'You use pnpm.', created_at: NOW },
  // a knowledge_connect: an endpoint created (reported), then a refused verb with the accepted list
  { id: 'a7', seq: 21, role: 'assistant', agent: 'root', execution_id: ROOT, content: 'Linking.', tool_calls: JSON.stringify([call('c10', 'knowledge_connect', { from: 'pnpm', to: 'Globex', type: 'uses' }), call('c11', 'knowledge_connect', { from: 'pnpm', to: 'Acme', type: 'hangs_out_with' })]), created_at: NOW },
  { id: 't11', seq: 22, role: 'tool', agent: 'root', execution_id: ROOT, tool_name: 'knowledge_connect', tool_call_id: 'c10', content: JSON.stringify({ id: 'rel_9', from: 'ent_1', to: 'ent_2', type: 'uses', confidence: 0.6, created_endpoints: [{ id: 'ent_2', name: 'Globex', type: 'other' }] }), created_at: NOW },
  { id: 't12', seq: 23, role: 'tool', agent: 'root', execution_id: ROOT, tool_name: 'knowledge_connect', tool_call_id: 'c11', content: 'error: alaya invalid_input: relation type "hangs_out_with" is not accepted; accepted: author_of, created, located_in, member_of, owns, part_of, prefers, related_to, uses, works_on', created_at: NOW },
];

export async function mockDaemon(page: Page) {
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => route.abort('failed'));
  await page.route('**/api/models', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ provider: 'zai', id: 'glm-5.3' }], refreshed_at: { zai: NOW } }) }));
  await page.route('**/api/chat/default-model', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ model: 'zai/glm-5.3' }) }));
  await page.route('**/api/sessions?limit=100', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ sessions: [
    { id: 'default', type: 'chat', status: 'completed', updated_at: NOW },
    { id: SID, type: 'research', status: 'completed', title: 'Recall run', updated_at: NOW },
  ], truncated: false }) }));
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
    const body: Record<string, unknown> = { session: { id: sid, type: sid === 'default' ? 'chat' : 'research', status: 'completed', updated_at: NOW } };
    if (sid === SID) body.executions = [{ id: ROOT, agent: 'root', role: 'root', status: 'completed', started_at: NOW, finished_at: NOW }, { id: CHILD, parent_id: ROOT, agent: 'research-agent', role: 'delegated', status: 'completed', started_at: NOW, finished_at: NOW }, { id: CHILD2, parent_id: ROOT, agent: 'research-agent', role: 'delegated', status: 'completed', started_at: NOW, finished_at: NOW }];
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
  });
}

test('a recall step shows the memories each call returned — a page, an empty page, and a failure kept raw', async ({ page }) => {
  await mockDaemon(page);
  await page.goto('/');
  await page.getByRole('button', { name: /Recall run/ }).click();
  await page.getByRole('tab', { name: 'Log' }).click();
  const work = page.getByRole('tabpanel', { name: 'Log' });
  const step = work.locator('.step').first();
  await step.locator('button.step-row').first().click(); // expand: the calls list and the outcomes
  // consecutive same-tool calls MERGE into one step (c1–c4): two valid pages render, the error and the page-like body stay raw
  const outcomes = step.locator('.recall-outcome'); // a labelled div (generic role) — located by class; its aria-label names it for AT
  await expect(outcomes).toHaveCount(2);
  await expect(outcomes.nth(0)).toContainText('2 memories returned by recall');
  await expect(outcomes.nth(0)).toContainText('Uses pnpm as the package manager');
  await expect(outcomes.nth(0)).toContainText('score 0.42');
  await expect(outcomes.nth(0)).toContainText('keyword, vector');
  await expect(outcomes.nth(1)).toContainText('no memories matched');
  // the failed outcome is not a returned page: the raw error text stays
  await expect(step).toContainText('error: alaya unavailable');
  await expect(step).not.toContainText('"score":0.42'); // the valid page is rendered, not dumped as JSON
  // a page-LIKE body with a string score is not the tool's page: raw text, no invented chips
  await expect(step).toContainText('"score":"0.9"');
  // a delegated recall renders under the delegation's child step
  const delegation = work.locator('.step.delegation').first();
  await delegation.locator('button.step-row').first().click();
  await expect(delegation.locator('.children .recall-outcome')).toHaveCount(1);
  await expect(delegation.locator('.children .recall-outcome')).toContainText('Uses Neovim daily');
  // the MIXED child (read + recall) renders its recall per actual call; a repeated outcome id is keyed, not dropped
  const mixed = work.locator('.step.delegation').nth(1);
  await mixed.locator('button.step-row').first().click();
  await expect(mixed.locator('.children .recall-outcome')).toHaveCount(2);
  await expect(mixed.locator('.children .recall-outcome').nth(0)).toContainText('Mixed recall rendered');
  await expect(mixed.locator('.children .recall-outcome').nth(1)).toContainText('Repeated id');
});

test('a knowledge_connect step shows the verb, the created endpoint and a refusal’s accepted list', async ({ page }) => {
  await mockDaemon(page);
  await page.goto('/');
  await page.getByRole('button', { name: /Recall run/ }).click();
  await page.getByRole('tab', { name: 'Log' }).click();
  const work = page.getByRole('tabpanel', { name: 'Log' });
  const step = work.locator('.step').nth(3); // the fourth turn: the connect calls
  await step.locator('button.step-row').first().click();
  await expect(step).toContainText('Connected');
  await expect(step).toContainText('"created_endpoints":[{"id":"ent_2","name":"Globex"'); // the created endpoint rides the tool result (the step lists both calls)
  await expect(step).toContainText('pnpm → Globex uses (created Globex), pnpm → Acme hangs_out_with'); // the created endpoint on the step label
  await expect(step).toContainText('accepted: author_of, created, located_in, member_of, owns, part_of, prefers, related_to, uses, works_on');
});
