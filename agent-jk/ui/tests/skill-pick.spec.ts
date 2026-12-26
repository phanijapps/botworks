import { test, expect, type Page } from './helpers';

// S2b — the composer's half of the pick (`@scenario:chat.skill-pick`): a
// picked skill is a chip, the send carries it with the hash the menu
// showed, a refusal gives the draft back, and a pick rides a plain Quick
// Chat message only.

const SKILLS = [
  { name: 'pdf', description: 'Read PDF documents', content_hash: 'a'.repeat(64) },
  { name: 'writing', description: 'Draft prose', content_hash: 'b'.repeat(64) },
];

async function mockChat(page: Page) {
  await page.route('**/api/models', (route) => route.fulfill({ json: { models: [{ provider: 'local', id: 'fixture' }] } }));
  await page.route('**/api/chat/default-model', (route) => route.fulfill({ json: { model: 'local/fixture' } }));
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [], load_errors: [] } }));
  await page.route('**/api/skills', (route) => route.fulfill({ json: { skills: SKILLS, load_errors: [] } }));
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { messages: [], next_cursor: 0, truncated: false } });
    return route.fallback();
  });
}

const live = (page: Page) => page.locator('.sr-only[aria-live="polite"]');

async function pick(page: Page, query: string) {
  const composer = page.locator('#composer-input');
  await composer.fill(query);
  await page.getByRole('listbox', { name: 'Skills' }).getByRole('option').first().click();
}

test('@scenario:chat.skill-pick a slash pick is a chip that consumes only the query, announced, with focus kept', async ({ page }) => {
  await mockChat(page);
  await page.goto('/');
  const composer = page.locator('#composer-input');
  await pick(page, '/pd');
  await expect(page.getByTestId('picked-skill')).toHaveText(/Skill: pdf/);
  await expect(composer).toHaveValue('');
  await expect(live(page)).toHaveText('pdf picked for this message.');
  await expect(composer).toBeFocused();
  // a replacement is announced too
  await pick(page, '/wri');
  await expect(page.getByTestId('picked-skill')).toHaveText(/Skill: writing/);
  await expect(live(page)).toHaveText('writing picked for this message.');
});

test('@scenario:chat.skill-pick the Skill button keeps the prose and sends the pick with its hash', async ({ page }) => {
  await mockChat(page);
  const bodies: any[] = [];
  let posted = 0;
  await page.route('**/api/chat/send', (route) => {
    bodies.push(route.request().postDataJSON());
    const rows = [{ id: 'u1', seq: 1, role: 'user', content: 'Please review this', created_at: '2026-01-01T00:00:00Z' }, { id: 'a1', seq: 2, role: 'assistant', content: 'done', created_at: '2026-01-01T00:00:01Z' }];
    return route.fulfill({ status: 200, contentType: 'text/event-stream', body: ['event: chat_delta\ndata: {"kind":"content","text":"done"}', 'event: chat_exchange\ndata: ' + JSON.stringify({ messages: rows, end_cursor: 2 })].join('\n\n') + '\n\n' });
  });
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() !== 'GET') { posted++; return route.fallback(); }
    return route.fulfill({ json: { messages: [], next_cursor: 0, truncated: false } });
  });
  await page.goto('/');
  const composer = page.locator('#composer-input');
  await composer.fill('Please review this');
  await page.getByRole('button', { name: 'Skill', exact: true }).click();
  await page.getByRole('listbox', { name: 'Skills' }).getByRole('option', { name: /pdf/ }).click();
  await expect(composer).toHaveValue('Please review this');
  await expect(page.getByTestId('picked-skill')).toHaveText(/Skill: pdf/);
  await composer.press('Enter');
  await expect(page.getByTestId('picked-skill')).toHaveCount(0);
  await expect.poll(() => bodies.length).toBe(1);
  expect(bodies[0]).toMatchObject({ text: 'Please review this', skill: 'pdf', skill_hash: 'a'.repeat(64) });
  expect(posted).toBe(0);
});

test('@scenario:chat.skill-pick a refused pick gives the message and the chip back, and a newer edit wins', async ({ page }) => {
  await mockChat(page);
  let gate!: () => void;
  const held = new Promise<void>((resolve) => { gate = resolve; });
  let refusals = 0;
  await page.route('**/api/chat/send', async (route) => {
    refusals++;
    await held;
    return route.fulfill({ status: 400, json: { code: 'skill_refused', message: 'skill_pick: "pdf" is a person-only skill; the model may not load it' } });
  });
  await page.goto('/');
  const composer = page.locator('#composer-input');
  await pick(page, '/pdf');
  await composer.fill('summarise the report');
  await composer.press('Enter');
  await expect.poll(() => refusals).toBe(1);
  // the person types on while the refusal is in flight: their newer text is kept
  await composer.fill('a newer message');
  gate();
  await expect(page.getByText(/person-only skill/).first()).toBeVisible();
  await expect(composer).toHaveValue('a newer message');
  await expect(page.getByTestId('picked-skill')).toHaveCount(0);
  // a refusal with nothing typed since: both come back
  await pick(page, '/pdf');
  await composer.fill('summarise the report');
  gate = () => {};
  await page.unroute('**/api/chat/send');
  await page.route('**/api/chat/send', (route) => route.fulfill({ status: 400, json: { code: 'skill_refused', message: 'skill_pick: "pdf" changed on disk — pick it again' } }));
  await composer.press('Enter');
  await expect(composer).toHaveValue('summarise the report');
  await expect(page.getByTestId('picked-skill')).toHaveText(/Skill: pdf/);
});

test('@scenario:chat.skill-pick a pick with a staged file is not sent, and says why', async ({ page }) => {
  await mockChat(page);
  let sends = 0;
  await page.route('**/api/chat/send', (route) => { sends++; return route.fulfill({ status: 500, json: { code: 'internal', message: 'must not be reached' } }); });
  let uploads = 0;
  await page.route('**/api/chat/attachment-limits', (route) => route.fulfill({ json: { max_file_bytes: 2 << 20, max_message_bytes: 3 << 20, max_files: 8 } }));
  await page.route((url) => url.pathname === '/api/sessions/default/attachments', (route) => {
    uploads++;
    return route.fulfill({ status: 201, json: { id: 'att-1', name: 'notes.txt', size: 5 } });
  });
  await page.goto('/');
  const composer = page.locator('#composer-input');
  await pick(page, '/pdf');
  await composer.fill('with a file');
  await page.locator('input[type="file"]').setInputFiles({ name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('hello') });
  await expect(page.getByRole('button', { name: /notes\.txt/ })).toBeVisible(); // staged, not yet uploaded
  await composer.press('Enter');
  await expect(page.getByRole('status').filter({ hasText: "can't be sent with files" })).toBeVisible();
  await expect(page.getByTestId('picked-skill')).toHaveText(/Skill: pdf/);
  await expect(composer).toHaveValue('with a file');
  expect(sends).toBe(0); // nothing sent
  expect(uploads).toBe(0); // and nothing uploaded: the guard runs first
});

test('@scenario:chat.skill-pick switching to an agent chat clears the chip, where the menu still types its sentence', async ({ page }) => {
  await mockChat(page);
  const chat = { id: 'agent-chat-1', type: 'research', status: 'created', is_warden: false, agent: 'coder', ward: 'markets', title: 'Check the release', created_at: new Date().toISOString(), updated_at: new Date().toISOString() };
  const quickChat = { ...chat, id: 'quick-chat', type: 'chat', agent: undefined, title: 'Quick Chat' };
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [{ name: 'coder', type: 'ward', display_name: 'Go Coder', description: 'Writes Go.', ward: 'markets', max_depth: 0 }], load_errors: [] } }));
  await page.route((url) => url.pathname === '/api/sessions', (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { sessions: [chat, quickChat], truncated: false } });
    return route.fulfill({ status: 201, json: chat });
  });
  await page.route((url) => url.pathname === '/api/sessions/agent-chat-1/state', (route) => route.fulfill({ json: { session: chat, executions: [] } }));
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const messages = new URL(route.request().url()).searchParams.get('session_id') === chat.id ? [] : [];
    return route.fulfill({ json: { messages, next_cursor: 0, truncated: false } });
  });
  await page.goto('/');
  const composer = page.locator('#composer-input');
  await pick(page, '/pdf');
  await expect(page.getByTestId('picked-skill')).toHaveText(/Skill: pdf/);
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  const agentGroup = nav.getByRole('button', { name: 'Chats with Go Coder', exact: true });
  await agentGroup.click();
  await expect(agentGroup).toHaveAttribute('aria-expanded', 'true');
  await nav.getByRole('button', { name: /Check the release/ }).first().click();
  await expect(page).toHaveURL(/agent-chat-1/);
  await expect(page.getByTestId('picked-skill')).toHaveCount(0);
  await composer.fill('/pdf');
  await page.getByRole('listbox', { name: 'Skills' }).getByRole('option').first().click();
  await expect(composer).toHaveValue('Use the pdf skill. ');
  await expect(page.getByTestId('picked-skill')).toHaveCount(0);
});

test('@scenario:chat.skill-pick a stream that drops with a pick on it reconciles once and is never re-posted', async ({ page }) => {
  await mockChat(page);
  let posts = 0, drops = 0, transcriptReads = 0;
  await page.route('**/api/chat/send', (route) => { drops++; return route.abort('connectionfailed'); });
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() !== 'GET') { posts++; return route.fallback(); }
    transcriptReads++;
    return route.fulfill({ json: { messages: [], next_cursor: 0, truncated: false } });
  });
  await page.goto('/');
  const composer = page.locator('#composer-input');
  await pick(page, '/pdf');
  await composer.fill('might be stored twice');
  await composer.press('Enter');
  await expect.poll(() => drops).toBe(1);
  await expect(page.getByText(/Check whether your message was stored/).first()).toBeVisible();
  await expect.poll(() => transcriptReads).toBeGreaterThan(0);
  expect(posts).toBe(0); // never a blind retry as a synchronous send, which could store it twice
  // delivery is uncertain: the draft is not handed back as if nothing had been stored
  await expect(composer).toHaveValue('');
});

// U1 — skills in the Log: the chat area does not change; the Log lists what a
// turn's rows remember — a pick "by you", an offer "not used" — ahead of the
// model's own skill calls, each named by its act. A pick leaves no call, so
// without the row's memory that turn would have no View log at all.
const LOG_NOW = new Date().toISOString();
const bashCall = (id: string, command: string) => JSON.stringify([{ id, function: { name: 'bash', arguments: JSON.stringify({ command, description: 'the skill\'s recipe' }) } }]);
const LOGGED = [
  { id: 'u1', seq: 1, role: 'user', agent: 'root', execution_id: 'exec-1', content: 'Turn our release notes into a diagram.', created_at: LOG_NOW, skills: { picked: 'archify', offered: ['company-research'], tier: 1 } },
  { id: 'a1', seq: 2, role: 'assistant', agent: 'root', execution_id: 'exec-1', content: '', tool_calls: bashCall('c1', 'karta skill read archify references/recipes.md'), created_at: LOG_NOW },
  { id: 't1', seq: 3, role: 'tool', agent: 'root', execution_id: 'exec-1', tool_name: 'bash', tool_call_id: 'c1', content: 'the recipe', created_at: LOG_NOW },
  { id: 'a2', seq: 4, role: 'assistant', agent: 'root', execution_id: 'exec-1', content: 'Here is the release process as a diagram.', created_at: LOG_NOW },
  { id: 'u2', seq: 5, role: 'user', agent: 'root', execution_id: 'exec-2', content: 'And the notes as a summary?', created_at: LOG_NOW, skills: { picked: 'release-notes' } },
  { id: 'a3', seq: 6, role: 'assistant', agent: 'root', execution_id: 'exec-2', content: 'Four stages, two approvals.', created_at: LOG_NOW },
  { id: 'u3', seq: 7, role: 'user', agent: 'root', execution_id: 'exec-3', content: 'Thanks.', created_at: LOG_NOW },
  { id: 'a4', seq: 8, role: 'assistant', agent: 'root', execution_id: 'exec-3', content: 'Anytime.', created_at: LOG_NOW },
];

test('@scenario:chat.skill-pick the Log lists the skills a turn used — a pick by you, an offer not used, then the calls by their acts', async ({ page }) => {
  await mockChat(page);
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    return route.fulfill({ json: { messages: LOGGED, next_cursor: 8, truncated: false } });
  });
  await page.goto('/');
  // the chat area is as it was: no chips, only View log — and a pick with no call earns one
  const logs = page.getByRole('button', { name: 'View log' });
  await expect(logs).toHaveCount(2);
  await expect(logs.nth(0)).toContainText('3 steps completed'); // one call, the pick, the offer
  await expect(logs.nth(1)).toContainText('1 steps completed'); // the pick alone
  await expect(page.locator('.chip, .skill-chips')).toHaveCount(0);
  await logs.nth(0).click();
  if ((await page.getByRole('complementary', { name: 'Session context' }).count()) === 0) {
    await page.getByRole('button', { name: 'Toggle right sidebar' }).click();
  }
  const panel = page.getByRole('complementary', { name: 'Session context' });
  await panel.getByRole('tab', { name: /Log/ }).click();
  const rows = panel.getByRole('tabpanel', { name: 'Log' }).locator('.step');
  await expect(rows).toHaveCount(4);
  // the panel lists the latest turn first; within a turn, the remembered rows lead
  await expect(rows.nth(0)).toContainText('Picked skill release-notes');
  await expect(rows.nth(0).locator('.hint')).toHaveText('by you');
  await expect(rows.nth(1)).toContainText('Picked skill archify');
  await expect(rows.nth(1).locator('.hint')).toHaveText('by you');
  await expect(rows.nth(1).locator('button.step-row')).toBeDisabled(); // nothing behind a remembered row to expand
  await expect(rows.nth(2)).toContainText('Suggested skills company-research');
  await expect(rows.nth(2).locator('.hint')).toHaveText('not used');
  await expect(rows.nth(3)).toContainText('Read archify/references/recipes.md');
  await expect(rows.nth(3)).not.toContainText('karta skill');
});

// U1, the live path: the row arrives from the send's own exchange frame
// remembering what the turn started with — decided before it was written —
// so the Log shows a just-sent turn's skills with no reopen and no second read.
test('@scenario:chat.skill-suggest a turn that has just landed shows its skills in the Log', async ({ page }) => {
  await mockChat(page);
  const now = new Date().toISOString();
  const rows = [
    { id: 'u1', seq: 1, role: 'user', content: 'What did Acme\'s latest filing say about gross margin?', created_at: now, skills: { offered: ['company-research'], tier: 2 } },
    { id: 'a1', seq: 2, role: 'assistant', content: 'About 41%, up from a year earlier.', created_at: now },
  ];
  let sent = false;
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    // after the send the UI reads everything past its cursor: the turn, as the daemon stored it
    return route.fulfill({ json: sent ? { messages: rows, next_cursor: 2, truncated: false } : { messages: [], next_cursor: 0, truncated: false } });
  });
  await page.goto('/');
  const composer = page.locator('#composer-input');
  await composer.fill('What did Acme\'s latest filing say about gross margin?');
  await page.route('**/api/chat/send', async (route) => {
    sent = true;
    await route.fulfill({ status: 200, contentType: 'text/event-stream', body: ['event: chat_delta\ndata: {"kind":"content","text":"About 41%, up from a year earlier."}', 'event: chat_exchange\ndata: ' + JSON.stringify({ messages: rows, end_cursor: 2 })].join('\n\n') + '\n\n' });
  });
  await composer.press('Enter');
  const logs = page.getByRole('button', { name: 'View log' });
  await expect(logs).toHaveCount(1);
  await expect(logs).toContainText('1 steps completed'); // no model call — the offer alone earns the button
  await logs.click();
  if ((await page.getByRole('complementary', { name: 'Session context' }).count()) === 0) {
    await page.getByRole('button', { name: 'Toggle right sidebar' }).click();
  }
  const panel = page.getByRole('complementary', { name: 'Session context' });
  await panel.getByRole('tab', { name: /Log/ }).click();
  const row = panel.getByRole('tabpanel', { name: 'Log' }).locator('.step').first();
  await expect(row).toContainText('Suggested skills company-research');
  await expect(row.locator('.hint')).toHaveText('decision model · not used');
});
