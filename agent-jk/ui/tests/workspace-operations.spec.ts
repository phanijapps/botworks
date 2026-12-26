import { test, expect, type Page } from './helpers';

const stamp = '2026-12-18T12:00:00Z';
const agent = { name: 'research', display_name: 'Local Research', type: 'ward', ward: 'community', description: 'Compare sources', model: 'local/qwen3', skills: true, memory_recall: true, memory_recall_limit: 8, system_prompt: '' };
const session = { id: 'venue', type: 'research', title: 'Repair café venue', status: 'completed', agent: agent.name, ward: agent.ward, is_warden: false, created_at: stamp, updated_at: stamp };
const message = { id: 'msg-output', seq: 2, role: 'assistant', content: 'Choose Cedar Library. https://example.test/venue', created_at: stamp, agent: agent.name,
  surface: { message: { version: '1.0', createSurface: { surfaceId: 'msg-output', catalogId: 'https://karta.local/ui/catalog/v1',
    components: [{ id: 'root', component: 'Column', children: ['block-1'] },
      { id: 'block-1', component: 'Table', title: 'Venue comparison', columns: ['Venue', 'Fee'], rows: [['Cedar Library', '$30']] }] } } } };
async function fixture(page: Page) {
  let draft = { text: '', revision: 0 };
  await page.route(url => url.pathname.startsWith('/api/'), route => route.fulfill({ status: 404, json: {} }));
  await page.route('**/api/ui/preferences**', route => route.fulfill({ json: { epoch: 1 } }));
  await page.route('**/api/models', route => route.fulfill({ json: { models: [{ provider: 'local', id: 'qwen3' }] } }));
  await page.route('**/api/chat/default-model', route => route.fulfill({ json: { model: 'local/qwen3' } }));
  await page.route('**/api/agents', route => route.fulfill({ json: { agents: [agent] } }));
  await page.route('**/api/agents/research', route => route.fulfill({ json: agent }));
  await page.route('**/api/sessions', route => route.fulfill({ json: { sessions: [session], truncated: false } }));
  await page.route('**/api/sessions/venue/state', route => route.fulfill({ json: { session } }));
  await page.route('**/api/sessions/venue/draft', route => {
    if (route.request().method() === 'PUT') {
      const input = route.request().postDataJSON();
      if (input.revision !== draft.revision) return route.fulfill({ status: 409, json: {} });
      draft = { text: input.text, revision: draft.revision + 1 };
    }
    return route.fulfill({ json: draft });
  });
  await page.route('**/api/chat/messages?**', route => route.fulfill({ json: { messages: [{ id: 'msg-user', seq: 1, role: 'user', content: 'Compare venues', created_at: stamp }, message], truncated: false, next_cursor: 2 } }));
  await page.route('**/api/schedules', route => route.fulfill({ json: { schedules: [] } }));
  await page.route('**/api/connectors', route => route.fulfill({ json: { apps: [{ id: 'library', label: 'Library connector', enabled: false, runtime_state: 'attention_required' }] } }));
  await page.route('**/api/sessions/venue/outputs/msg-output/save', route => route.fulfill({ json: { path: 'outputs/msg-output.json' } }));
  return () => draft;
}

test('search, pin, outputs and agent overview use the same saved conversation', async ({ page }, testInfo) => {
  await fixture(page);
  await page.goto('/research/venue');
  await expect(page.getByText('Choose Cedar Library.', { exact: false })).toBeVisible();
  await page.getByLabel('Conversation actions').click();
  await page.getByRole('button', { name: 'Pin conversation' }).click();
  await expect(page.getByRole('list', { name: 'Pinned conversations' })).toContainText(session.title);
  await page.keyboard.press('Control+k');
  const palette = page.getByRole('dialog', { name: 'Search workspace' });
  await palette.getByRole('textbox').fill('Local Research');
  await expect(palette.getByRole('button', { name: /Local Research.*Agent/ })).toBeVisible();
  await page.keyboard.press('Escape');
  // A research session docks the right panel when wide (2782af7): open it only if it is closed —
  // a blind toggle would close it, and the Outputs tab with it.
  const toggle = page.getByRole('button', { name: /Toggle right sidebar/ });
  if ((await toggle.getAttribute('aria-expanded')) !== 'true') await toggle.click();
  await page.getByRole('tab', { name: 'Outputs' }).click();
  const outputs = page.getByRole('tabpanel', { name: 'Outputs' });
  await expect(outputs).toContainText('Venue comparison');
  await expect(outputs).toContainText('example.test');
  await page.screenshot({ path: testInfo.outputPath('workspace.png') });
  await outputs.getByRole('button', { name: /^(Open|Float) result$/ }).click(); // "Float result" in a compact panel
  const dialog = page.getByRole('dialog', { name: 'Venue comparison' });
  await expect(dialog.getByRole('cell', { name: 'Cedar Library' })).toBeVisible();
  await dialog.getByRole('button', { name: 'Close result' }).click();
  // In a compact panel the secondary actions sit behind "More result actions".
  const moreActions = outputs.getByRole('button', { name: 'More result actions' });
  if (await moreActions.count()) await moreActions.click();
  await outputs.getByRole('button', { name: 'Save to workspace' }).click();
  await expect(outputs.getByRole('status')).toContainText('Saved to outputs/msg-output.json');
  await outputs.getByRole('button', { name: 'Show in chat' }).click();
  await expect(page.locator('[data-message-id="msg-output"]')).toBeFocused();
  await page.keyboard.press('Control+k');
  await page.getByRole('dialog', { name: 'Search workspace' }).getByRole('textbox').fill('Local Research');
  await page.getByRole('dialog', { name: 'Search workspace' }).getByRole('button', { name: /Local Research.*Agent/ }).click();
  await expect(page.getByRole('heading', { name: 'Local Research' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Capabilities' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Recent outputs' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Configure', exact: true })).toBeVisible();
  await expect(page.getByRole('list', { name: 'Sessions', exact: true })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('agent-overview.png') });
  await page.getByRole('button', { name: 'All agents' }).click();
  await expect(page.getByRole('heading', { name: 'Agents', exact: true, level: 1 })).toBeVisible();
  await page.keyboard.press('Control+k');
  await page.getByRole('dialog', { name: 'Search workspace' }).getByRole('textbox').fill('Local Research');
  await page.getByRole('dialog', { name: 'Search workspace' }).getByRole('button', { name: /Local Research.*Agent/ }).click();
  await expect(page.getByRole('heading', { name: 'Local Research' })).toBeVisible();
  await page.getByRole('button', { name: /Model.*local\/qwen3/ }).click();
  await expect(page.getByRole('tab', { name: 'Advanced settings' })).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByRole('textbox', { name: 'Model pin (optional)' })).toBeFocused();
  await page.getByRole('button', { name: 'Cancel', exact: true }).click();
  await page.getByRole('button', { name: /Skills.*Enabled/ }).click();
  await expect(page.getByRole('heading', { name: 'Skills', exact: true, level: 1 })).toBeVisible();
  await page.getByRole('button', { name: 'Back to agent' }).click();
  await expect(page.getByRole('heading', { name: 'Local Research' })).toBeVisible();
});

test('draft is saved to the daemon and restored after reload', async ({ page }) => {
  const draft = await fixture(page);
  await page.goto('/research/venue');
  const composer = page.locator('#composer-input');
  await composer.fill('Check Saturday availability');
  await expect.poll(() => draft().text).toBe('Check Saturday availability');
  await page.reload();
  await expect(composer).toHaveValue('Check Saturday availability');
});

test('a live plan and queued text are visible with precise withdrawal', async ({ page }) => {
  await fixture(page);
  const running = { ...session, status: 'running', run: 'running' };
  const execution = { id: 'exec-root-venue', role: 'root', agent: agent.name, status: 'running', started_at: stamp, tokens_in: 0, tokens_out: 0 };
  const plan = { execution_id: execution.id, revision: 2, steps: [
    { id: 'check', task: 'Check sources', depends_on: [], acceptance_criteria: [], status: 'completed' },
    { id: 'verify', task: 'Confirm Saturday availability', depends_on: ['check'], acceptance_criteria: [], status: 'running' },
  ] };
  await page.route('**/api/sessions', route => route.fulfill({ json: { sessions: [running], truncated: false } }));
  await page.route('**/api/sessions/venue/state', route => route.fulfill({ json: { session: running, executions: [execution], cancellable_run_id: 'live-1', goal_plan: plan } }));
  await page.route('**/api/sessions/venue/events', route => route.fulfill({ contentType: 'text/event-stream', body: [
    'event: plan_created\ndata: ' + JSON.stringify({ id: 'plan-1', kind: 'plan_created', execution_id: execution.id, goal_plan: { plan } }),
    'event: agent_step\ndata: ' + JSON.stringify({ id: 'steer-1', kind: 'agent_step', execution_id: execution.id, steering: { submission_id: 'steer-1', text: 'Check parking', status: 'queued' } }),
    'event: replay_done\ndata: {}',
  ].join('\n\n') + '\n\n' }));
  let removed = 0;
  await page.route('**/api/sessions/venue/steer/steer-1', route => {
    expect(route.request().method()).toBe('DELETE');
    removed++;
    return route.fulfill({ status: 204 });
  });
  await page.goto('/research/venue');
  await expect(page.getByRole('region', { name: 'Current goal plan' })).toContainText('Confirm Saturday availability');
  const queued = page.getByRole('region', { name: 'Queued instructions' });
  await expect(queued).toContainText('Check parking');
  await queued.getByRole('button', { name: 'Remove', exact: true }).click();
  await expect(queued).toHaveCount(0);
  expect(removed).toBe(1);
});

test('Send now saves the instruction before withdrawal and waits for the exact run to stop', async ({ page }) => {
  const draft = await fixture(page);
  let running = true;
  const order: string[] = [];
  const state = () => ({ ...session, status: running ? 'running' : 'completed', ...(running ? { run: 'running' } : {}) });
  await page.route('**/api/sessions', route => route.fulfill({ json: { sessions: [state()], truncated: false } }));
  await page.route('**/api/sessions/venue/state', route => route.fulfill({ json: {
    session: state(), ...(running ? { cancellable_run_id: 'exact-run' } : {}), executions: [],
  } }));
  await page.route('**/api/sessions/venue/events', route => route.fulfill({ contentType: 'text/event-stream', body: [
    'event: agent_step\ndata: ' + JSON.stringify({ id: 'steer-1', kind: 'agent_step', steering: { submission_id: 'steer-1', text: 'Check parking', status: 'queued' } }),
    'event: replay_done\ndata: {}',
  ].join('\n\n') + '\n\n' }));
  await page.route('**/api/sessions/venue/steer/steer-1', route => {
    expect(draft().text).toBe('Check parking');
    order.push('withdraw');
    return route.fulfill({ status: 204 });
  });
  await page.route('**/api/sessions/venue/cancel?**', route => {
    expect(new URL(route.request().url()).searchParams.get('run_id')).toBe('exact-run');
    order.push('stop');
    running = false;
    return route.fulfill({ json: state() });
  });
  await page.route(url => url.pathname === '/api/chat/messages', route => {
    if (route.request().method() !== 'POST') return route.fallback();
    expect(running).toBe(false);
    expect(route.request().postDataJSON().text).toBe('$research Check parking');
    order.push('send');
    return route.fulfill({ json: { messages: [], end_cursor: 2 } });
  });
  await page.goto('/research/venue');
  await page.getByRole('region', { name: 'Queued instructions' }).getByRole('button', { name: 'Send now' }).click();
  await expect.poll(() => order).toEqual(['withdraw', 'stop', 'send']);
});

test('completed agent work can become a recurring task with a daemon preview', async ({ page }) => {
  await fixture(page);
  let submitted: Record<string, unknown> | undefined;
  let expression = '';
  await page.route('**/api/schedules/preview', route => {
    expression = route.request().postDataJSON().schedule;
    return route.fulfill({ json: { next_fire: '2026-12-21T14:00:00Z', local_time: 'Mon, Dec 21, 2026 at 09:00', timezone: 'EST -05:00' } });
  });
  await page.route('**/api/schedules', route => {
    if (route.request().method() === 'POST') {
      submitted = route.request().postDataJSON();
      return route.fulfill({ json: { ...submitted, next_fire: '2026-12-21T14:00:00Z' } });
    }
    return route.fulfill({ json: { schedules: submitted ? [{ ...submitted, next_fire: '2026-12-21T14:00:00Z' }] : [] } });
  });
  await page.goto('/research/venue');
  await page.getByRole('button', { name: 'Schedule this task' }).click();
  const form = page.getByRole('form', { name: 'Schedule this task' });
  await expect(form).toBeVisible();
  await page.getByRole('button', { name: 'Schedules', exact: true }).click();
  await expect(form).toHaveCount(0);
  await page.getByRole('button', { name: 'Chats', exact: true }).click();
  await page.getByRole('button', { name: 'Schedule this task' }).click();
  await expect(form.getByLabel('Goal')).toHaveValue('Compare venues');
  await expect(form.getByLabel('Agent (optional)')).toHaveValue('research');
  await expect(form).toContainText('Mon, Dec 21, 2026 at 09:00');
  expect(expression).toBe('0 9 * * 1');
  await form.getByRole('button', { name: 'Create schedule' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Schedule created.' })).toBeVisible();
  expect(submitted).toMatchObject({ goal: 'Compare venues', agent: 'research', schedule: '0 9 * * 1' });
  await page.getByRole('button', { name: 'Back to conversation' }).click();
  await expect(page).toHaveURL(/research\/venue$/);
});

test('a completed Quick Chat task prefills agent creation and cancellation returns to the chat', async ({ page }) => {
  await fixture(page);
  await page.route('**/api/chat/messages?**', route => route.fulfill({ json: { messages: [
    { id: 'quick-user', seq: 1, role: 'user', content: 'Compare local resources', created_at: stamp },
    { id: 'quick-answer', seq: 2, role: 'assistant', content: 'Compare by cost and accessibility.', created_at: stamp },
  ], truncated: false, next_cursor: 2 } }));
  await page.goto('/');
  await page.getByRole('button', { name: 'Create an agent', exact: true }).click();
  const form = page.getByRole('form', { name: 'Create agent' });
  await expect(form.getByRole('textbox', { name: 'Purpose' })).toHaveValue('Compare local resources');
  await form.getByRole('button', { name: 'Cancel', exact: true }).click();
  await page.getByRole('button', { name: 'Discard changes' }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByText('Compare by cost and accessibility.', { exact: true })).toBeVisible();
});
