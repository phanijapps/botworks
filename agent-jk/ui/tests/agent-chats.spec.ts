import AxeBuilder from '@axe-core/playwright';
import { test, expect, type Page } from './helpers';

// Quick Chat's `$<agent>` composer autocomplete (43): an ARIA combobox over
// the roster; the dedicated Agent Chat launches from the sidebar roster and
// dispatches under the agent's name.

const AGENTS = [
  { name: 'coder', type: 'ward', display_name: 'Go Coder', description: 'Writes Go.', ward: 'markets', max_depth: 0 },
  { name: 'reviewer', type: 'companion', description: 'Reviews work.' },
  { name: 'researcher', type: 'ward', description: 'Researches markets.', ward: 'markets', max_depth: 0 },
];

async function mockChat(page: Page) {
  await page.route('**/api/models', (route) => route.fulfill({ json: { models: [{ provider: 'local', id: 'fixture' }] } }));
  await page.route('**/api/chat/default-model', (route) => route.fulfill({ json: { model: 'local/fixture' } }));
  await page.route('**/api/agents', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ agents: AGENTS, load_errors: [] }) }),
  );
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [], next_cursor: 0, truncated: false }) });
    }
    return route.fallback();
  });
}

test('Quick Chat lists companion commands and the new-chat chooser only shows ward agents', async ({ page }) => {
  await mockChat(page);
  await page.goto('/');
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  await expect(nav.getByRole('button', { name: 'Chats with Go Coder' })).toBeVisible();
  await page.locator('#composer-input').fill('$');
  const commands = page.getByRole('listbox', { name: 'Agent commands' });
  await expect(commands.getByRole('option', { name: /\$reviewer.*Subagent/ })).toBeVisible();
  await commands.getByRole('option', { name: /\$reviewer/ }).click();
  const owners = page.getByRole('listbox', { name: 'Choose a ward agent' });
  await expect(owners.getByRole('option', { name: /\$coder/ })).toBeVisible();
  await expect(owners.getByRole('option', { name: /\$reviewer/ })).toHaveCount(0);
  await page.locator('#composer-input').press('Escape');
  await page.locator('#composer-input').fill('');
  await nav.getByRole('group', {name:'Chat shortcuts'}).getByRole('button', { name: 'New chat', exact: true }).click();
  const choices = nav.getByRole('group', { name: 'Choose an agent' });
  await expect(choices.getByRole('button', { name: /Go Coder.*markets/ })).toBeVisible();
  await expect(choices.getByRole('button', { name: /Reviewer/ })).toHaveCount(0);
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa']).analyze()).violations).toEqual([]);
});

test('choosing a subagent opens the owning ward chat with a delegation draft', async ({ page }) => {
  await mockChat(page);
  const chat = { id: 'delegation-chat', type: 'research', status: 'created', agent: 'coder', ward: 'markets', title: 'New chat', created_at: new Date().toISOString(), updated_at: new Date().toISOString() };
  let created = false;
  await page.route('**/api/agents/coder', route => route.fulfill({ json: { ...AGENTS[0], allowed_subagents: ['reviewer'] } }));
  await page.route(url => url.pathname === '/api/sessions', route => {
    if (route.request().method() === 'POST') {
      expect(route.request().postDataJSON()).toEqual({ agent: 'coder' });
      created = true;
      return route.fulfill({ status: 201, json: chat });
    }
    return route.fulfill({ json: { sessions: created ? [chat] : [], truncated: false } });
  });
  await page.route('**/api/sessions/delegation-chat/state', route => route.fulfill({ json: { session: chat, executions: [] } }));
  await page.goto('/');
  const composer = page.locator('#composer-input');
  await composer.fill('$rev');
  await page.getByRole('option', { name: /\$reviewer/ }).click();
  await page.getByRole('option', { name: /\$coder/ }).click();
  await expect(page).toHaveURL(/\/research\/delegation-chat$/);
  await expect(composer).toHaveValue('Delegate to $reviewer: ');
});

test('dismissing a pending delegation check leaves the original draft in place', async ({ page }) => {
  await mockChat(page);
  let release!: () => void;
  const response = new Promise<void>(resolve => { release = resolve; });
  let checking = false;
  let created = false;
  await page.route('**/api/agents/coder', async route => {
    checking = true;
    await response;
    await route.fulfill({ json: { ...AGENTS[0], allowed_subagents: ['reviewer'] } });
  });
  await page.route(url => url.pathname === '/api/sessions', route => {
    if (route.request().method() === 'POST') created = true;
    return route.fulfill({ json: { sessions: [], truncated: false } });
  });
  await page.goto('/');
  const composer = page.locator('#composer-input');
  await composer.fill('$rev');
  await page.getByRole('option', { name: /\$reviewer/ }).click();
  await page.getByRole('option', { name: /\$coder/ }).click();
  await expect.poll(() => checking).toBe(true);
  await composer.press('Escape');
  const checked = page.waitForResponse('**/api/agents/coder');
  release();
  await checked;
  await expect(composer).toHaveValue('$rev');
  await expect(page.getByRole('listbox', { name: 'Choose a ward agent' })).toHaveCount(0);
  expect(created).toBe(false);
});

test('slash lists installed skills and filters by skill name', async ({ page }) => {
  await mockChat(page);
  await page.route('**/api/skills', route => route.fulfill({ json: { skills: [
    { name: 'pdf', description: 'Read PDF documents', content_hash: 'a'.repeat(64) },
    { name: 'writing', description: 'Draft prose' },
  ], load_errors: [] } }));
  await page.goto('/');
  const composer = page.locator('#composer-input');
  await composer.fill('/');
  const skills = page.getByRole('listbox', { name: 'Skills' });
  await expect(skills.getByRole('option')).toHaveCount(2);
  await composer.fill('/pdf');
  await expect(skills.getByRole('option')).toHaveCount(1);
  await composer.press('Enter');
  // S2b: a pick in Quick Chat is the chip, not a typed sentence
  await expect(page.getByTestId('picked-skill')).toHaveText(/Skill: pdf/);
  await expect(composer).toHaveValue('');
  await expect(skills).toHaveCount(0);
  await expect(page.locator('.sr-only[aria-live="polite"]')).toHaveText('pdf picked for this message.');
  await page.getByRole('button', { name: 'Remove the picked skill pdf' }).click();
  await expect(page.getByTestId('picked-skill')).toHaveCount(0);
  await expect(page.locator('.sr-only[aria-live="polite"]')).toHaveText('pdf removed.');
  await expect(composer).toBeFocused();
  // a skill whose file the picker could not read is refused with a reason
  await composer.fill('/writing');
  await composer.press('Enter');
  await expect(page.getByTestId('picked-skill')).toHaveCount(0);
  await expect(page.getByRole('status').filter({ hasText: "writing can't be picked here" })).toBeVisible();
  await expect(composer).toHaveValue('/writing');
});

test('the sidebar Agents roster opens a dedicated Agent Chat with a context header and dispatches under the agent', async ({ page }) => {
  await mockChat(page);
  let created = 0;
  let reads = 0;
  let releaseOldRoster!: () => void;
  const oldRoster = new Promise<void>((resolve) => { releaseOldRoster = resolve; });
  const chat = { id: 'agent-chat-1', type: 'research', status: 'created', is_warden: false, agent: 'coder', ward: 'markets', title: 'Check the release', created_at: new Date().toISOString(), updated_at: new Date().toISOString() };
  const quickChat = { ...chat, id: 'quick-chat', type: 'chat', agent: undefined, title: 'Quick Chat' };
  await page.route((url) => url.pathname === '/api/sessions', async (route) => {
    if (route.request().method() === 'GET') {
      if (++reads === 1) {
        await oldRoster;
        return route.fulfill({ json: { sessions: [], truncated: false } });
      }
      return route.fulfill({ json: { sessions: created ? [chat, quickChat] : [], truncated: false } });
    }
    if (route.request().method() !== 'POST') return route.fallback();
    expect(route.request().postDataJSON()).toEqual({ agent: 'coder' });
    created++;
    return route.fulfill({ status: 201, json: chat });
  });
  const rootExecution = { id: 'exec-root-agent-chat-1', agent: 'coder', role: 'root', status: 'completed', started_at: chat.created_at, tokens_in: 0, tokens_out: 0 };
  const childExecution = { ...rootExecution, id: 'exec-child', parent_id: rootExecution.id, role: 'delegated' };
  await page.route((url) => url.pathname === '/api/sessions/agent-chat-1/state', (route) =>
    route.fulfill({ json: { session: chat, executions: [rootExecution, childExecution] } }),
  );
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') {
      const messages = new URL(route.request().url()).searchParams.get('session_id') === chat.id ? [
        { id: 'prompt', role: 'user', agent: 'coder', execution_id: 'exec-root-agent-chat-1', content: 'Check the release', seq: 1 },
        { id: 'reply', role: 'assistant', agent: 'coder', execution_id: 'exec-root-agent-chat-1', content: 'Two edits:\n\n1. Update the changelog.\n2. Add a migration example.', reasoning: 'Weigh the changelog first: it explains the migration.', reasoning_tokens: 1234, seq: 2 },
        { id: 'child-report', role: 'assistant', agent: 'coder', execution_id: childExecution.id, content: 'Internal report', seq: 3 },
        { id: 'follow-up', role: 'user', agent: 'coder', execution_id: 'exec-root-agent-chat-1', content: 'Which first?', seq: 4 },
        { id: 'follow-up-reply', role: 'assistant', agent: 'coder', execution_id: 'exec-root-agent-chat-1', content: 'Start with the changelog.', seq: 5 },
      ] : [];
      return route.fulfill({ json: { messages, next_cursor: messages.length, truncated: false } });
    }
    return route.fallback();
  });
  let sent: { text?: string } | null = null;
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    sent = route.request().postDataJSON();
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [], end_cursor: 0 }) });
  });
  await page.route('**/api/agents/coder', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ...AGENTS[0], system_prompt: 'Write Go.', skills: true, memory_recall: true, memory_recall_limit: 8 }) }),
  );
  await page.goto('/');
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  await expect.poll(() => reads).toBeGreaterThan(0);
  const agentGroup = nav.getByRole('button', { name: 'Chats with Go Coder', exact: true });
  await agentGroup.click();
  await expect(agentGroup).toHaveAttribute('aria-expanded', 'true');
  await expect(nav.getByText('No chats yet', { exact: true })).toBeVisible();
  await expect(page).toHaveURL(/\/$/);
  await agentGroup.press('Enter');
  await expect(agentGroup).toHaveAttribute('aria-expanded', 'false');
  await expect.poll(() => created).toBe(0);
  const newChat = nav.getByRole('group', {name:'Chat shortcuts'}).getByRole('button', { name: 'New chat', exact: true });
  const choices = nav.getByRole('group', { name: 'Choose an agent' });
  await expect(nav.getByRole('heading', { name: 'Agents', exact: true })).toBeVisible();
  await expect(nav.getByRole('list', { name: 'Agents', exact: true }).getByRole('button', { name: 'Chats with researcher' })).toBeVisible();
  await newChat.click();
  await expect(choices.getByRole('button', { name: 'General chat' })).toBeFocused();
  await expect.poll(() => created).toBe(0);
  await page.keyboard.press('Escape');
  await expect(newChat).toBeFocused();
  await expect(choices).toHaveCount(0);
  await newChat.press('Enter');
  await page.keyboard.press('ArrowDown');
  await expect(choices.getByRole('button', { name: /Go Coder/ })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect.poll(() => created).toBe(1);
  await expect(page).toHaveURL(/\/research\/agent-chat-1$/);
  await expect(choices).toHaveCount(0);
  await expect(nav.getByRole('list', { name: 'Chats with Go Coder' })).toBeVisible();
  await agentGroup.click();
  await expect(nav.getByRole('list', { name: 'Chats with Go Coder' })).toHaveCount(0);
  await expect(page).toHaveURL(/\/research\/agent-chat-1$/);
  await agentGroup.click();
  await expect(nav.getByRole('list', { name: 'Chats with Go Coder' })).toBeVisible();
  await expect.poll(() => created).toBe(1);
  const initialized = page.waitForResponse((response) => response.url().endsWith('/api/sessions/agent-chat-1/state'));
  releaseOldRoster();
  await initialized;
  const existingChat = nav.getByRole('list', { name: 'Chats with Go Coder' }).getByRole('button', { name: /Check the release/ });
  await newChat.click();
  await choices.getByRole('button', { name: 'Quick Chat', exact: true }).click();
  await expect(page).toHaveURL(/\/$/);
  await existingChat.click();
  await expect(page).toHaveURL(/\/research\/agent-chat-1$/);
  await expect.poll(() => created).toBe(1);
  const reply = page.getByRole('article', { name: 'Assistant message' });
  await expect(reply).toHaveCount(2);
  await expect(reply.first().getByRole('list')).toHaveCSS('list-style-type', 'decimal');
  await expect(reply.last()).toContainText('Start with the changelog.');
  // The agent's thinking is kept on its row and readable: a collapsed Thinking
  // block on the reply that has one, none on the reply that does not.
  const thinking = reply.first().locator('details.thinking');
  await expect(thinking).toHaveCount(1);
  // The summary says how much of the step was thinking — the number the provider reported.
  await expect(thinking.locator('summary')).toHaveText(/Thinking\s*· 1.2k tokens/);
  await expect(thinking.getByText('Weigh the changelog first: it explains the migration.')).not.toBeVisible();
  await thinking.locator('summary').click();
  await expect(thinking.getByText('Weigh the changelog first: it explains the migration.')).toBeVisible();
  await expect(reply.last().locator('details.thinking')).toHaveCount(0);
  await expect(page.getByRole('article', { name: 'Final answer' })).toHaveCount(0);
  await page.reload();
  await expect(nav.getByRole('list', { name: 'Recent conversations' }).getByRole('button', { name: /Check the release/ })).toBeVisible();
  // Agent context lives outside the transcript.
  const bar = page.getByLabel('Agent chat status');
  await expect(bar).toContainText('$coder');
  await expect(bar).toContainText('markets');
  await expect(bar.getByRole('button', { name: 'Configure' })).toBeVisible();
  // The composer is the agent's, and a plain message goes out under its name.
  const composer = page.locator('#composer-input');
  await expect(composer).toHaveAttribute('aria-label', 'Message $coder');
  await composer.fill('list files');
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect.poll(() => sent?.text).toBe('$coder list files');
  // Configure stays bound to the conversation that launched it.
  await bar.getByRole('button', { name: 'Configure' }).click();
  await expect(page).toHaveURL(/\/research\/agent-chat-1\/agent-settings$/);
  await expect(page.getByRole('form', { name: 'Configure coder' }).getByRole('heading', { name: 'Go Coder', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Back to chat' }).click();
  await expect(page).toHaveURL(/\/research\/agent-chat-1$/);
  await expect(bar.getByRole('button', { name: 'Configure' })).toBeFocused();
});

test('the trailing plus launches the named agent and shares the chooser request guard', async ({ page, preferencesDaemon }) => {
  preferencesDaemon.stored = { epoch: 1, appearance: { theme: 'high-contrast', scheme: 'dark' } };
  await mockChat(page);
  const now = new Date().toISOString();
  const old = { id: 'existing-coder-chat', title: 'Earlier chat', type: 'research', is_warden: false, status: 'created', agent: 'coder', ward: 'markets', created_at: now, updated_at: now };
  const fresh = { ...old, id: 'fresh-coder-chat', title: 'Fresh chat' };
  let saved = false;
  let requests = 0;
  let sent = 0;
  let releaseFailure!: () => void;
  const rejected = new Promise<void>((resolve) => { releaseFailure = resolve; });
  let releaseSettings!: () => void;
  const settingsOpened = new Promise<void>((resolve) => { releaseSettings = resolve; });
  let releaseLate!: () => void;
  const late = new Promise<void>((resolve) => { releaseLate = resolve; });
  await page.route((url) => url.pathname === '/api/sessions', async (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ json: { sessions: saved ? [fresh, old] : [old], truncated: false } });
    }
    if (route.request().method() !== 'POST') return route.fallback();
    expect(route.request().postDataJSON()).toEqual({ agent: 'coder' });
    requests++;
    if (requests === 1) {
      await rejected;
      return route.fulfill({ status: 409, json: { message: 'Could not create this chat' } });
    }
    if (requests === 3) await late;
    if (requests === 4) {
      await settingsOpened;
      return route.fulfill({ status: 409, json: { message: 'Late launch failure' } });
    }
    saved = true;
    return route.fulfill({ status: 201, json: requests === 3 ? { ...fresh, id: 'late-coder-chat' } : fresh });
  });
  await page.route('**/api/sessions/*/state', (route) => {
    const session = route.request().url().endsWith('/fresh-coder-chat/state') ? fresh : old;
    return route.fulfill({ json: { session, executions: [] } });
  });
  await page.route('**/api/agents/coder', (route) => route.fulfill({ json: AGENTS[0] }));
  let releaseTranscript!: () => void;
  const transcriptHeld = new Promise<void>((resolve) => { releaseTranscript = resolve; });
  let requestedTranscript = false;
  await page.route((url) => url.pathname === '/api/chat/messages' && url.searchParams.get('session_id') === fresh.id, async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    requestedTranscript = true;
    await transcriptHeld;
    return route.fallback();
  });
  await page.route('**/api/chat/messages', (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    sent++;
    return route.fulfill({ json: { messages: [], end_cursor: 0 } });
  });

  await page.goto('/');
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  const history = nav.getByRole('button', { name: 'Chats with Go Coder', exact: true });
  const plus = nav.getByRole('button', { name: 'New chat with Go Coder', exact: true });
  const chooser = nav.getByRole('group', {name:'Chat shortcuts'}).getByRole('button', { name: 'New chat', exact: true });
  const row = nav.locator('.agent-row').filter({ has: page.getByRole('button', { name: 'Chats with Go Coder', exact: true }) });
  await expect(row.getByRole('button')).toHaveCount(2);
  await expect(history.locator('svg')).toHaveCount(0);
  await expect(plus).toHaveCSS('opacity', '0');
  const bounds = await history.boundingBox();
  const rowBounds = (await row.boundingBox())!;
  const plusBounds = (await plus.boundingBox())!;
  expect(plusBounds.x + plusBounds.width).toBeLessThan(rowBounds.x + rowBounds.width);
  await history.hover();
  await expect(row).not.toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await expect(history).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await expect(plus).toHaveCSS('opacity', '1');
  await plus.hover();
  await expect(plus).toHaveCSS('opacity', '1');
  expect(await history.boundingBox()).toEqual(bounds);
  await page.mouse.move(800, 450);
  await history.focus();
  await page.keyboard.press('Tab');
  await expect(plus).toBeFocused();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'high-contrast');
  await expect(plus).toHaveCSS('outline-style', 'solid');
  await expect(plus).toHaveCSS('opacity', '1');
  await expect(nav.getByRole('button', { name: 'New chat with reviewer' })).toHaveCount(0);
  await page.locator('#composer-input').fill('Keep this draft');
  await plus.focus();
  await page.keyboard.press('Enter');
  await expect.poll(() => requests).toBe(1);
  await expect(plus).toHaveAttribute('aria-disabled', 'true');
  await expect(chooser).toHaveAttribute('aria-disabled', 'true');
  await page.keyboard.press('Enter');
  await expect(history).toHaveAttribute('aria-expanded', 'false');
  releaseFailure();
  await expect(page.getByRole('alert').filter({ hasText: 'Could not create this chat' })).toBeVisible();
  await expect(plus).toBeFocused();
  await expect(page.locator('#composer-input')).toHaveValue('Keep this draft');
  await expect(page).toHaveURL(/\/$/);
  await expect.poll(() => requests).toBe(1);

  await plus.click();
  await expect(page).toHaveURL(/\/research\/fresh-coder-chat$/);
  await expect.poll(() => requestedTranscript).toBe(true);
  await nav.getByRole('button', { name: 'Settings', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Settings' })).toBeVisible();
  releaseTranscript();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: 'Settings' })).toHaveCount(0);
  await expect(page).toHaveURL(/\/research\/fresh-coder-chat$/);
  const chats = nav.getByRole('list', { name: 'Chats with Go Coder' });
  await expect(chats.getByRole('button', { name: /Fresh chat/ })).toHaveAttribute('aria-current', 'true');
  await expect(chats.getByRole('button', { name: /Earlier chat/ })).toBeVisible();
  await expect.poll(() => sent).toBe(0);
  await expect(row).toHaveClass(/\bactive\b/);
  await history.hover();
  await plus.hover();
  await expect(plus).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');

  await history.hover();
  await plus.click();
  await expect.poll(() => requests).toBe(3);
  await chats.getByRole('button', { name: /Earlier chat/ }).click();
  releaseLate();
  await expect(plus).toHaveAttribute('aria-disabled', 'false');
  await expect(page).toHaveURL(/\/research\/existing-coder-chat$/);

  await history.hover();
  await plus.click();
  await expect.poll(() => requests).toBe(4);
  await nav.getByRole('button', { name: 'Settings', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Settings' })).toBeVisible();
  releaseSettings();
  await expect(page.locator('.agent-launch[aria-label="New chat with Go Coder"]')).toHaveAttribute('aria-disabled', 'false');
  await page.keyboard.press('Escape');
  await expect(page.getByText('Late launch failure')).toHaveCount(0);
  await expect(page).toHaveURL(/\/research\/existing-coder-chat$/);
});

test.describe('touch navigation', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 800 } });

  test('a long agent name leaves room for the plus in the drawer', async ({ page }) => {
    await mockChat(page);
    const label = 'Go Coder for projects with a very long name that will overflow the row';
    await page.route('**/api/agents', (route) =>
      route.fulfill({ json: { agents: [{ ...AGENTS[0], display_name: label }], load_errors: [] } }),
    );
    await page.route((url) => url.pathname === '/api/sessions', (route) =>
      route.request().method() === 'POST'
        ? route.fulfill({ status: 409, json: { message: 'Could not create this chat' } })
        : route.fulfill({ json: { sessions: [], truncated: false } }),
    );
    await page.goto('/');
    await page.getByRole('button', { name: 'Toggle left sidebar' }).tap();
    const drawer = page.getByRole('dialog', { name: 'Workspace navigation' });
    const history = drawer.getByRole('button', { name: `Chats with ${label}` });
    const plus = drawer.getByRole('button', { name: `New chat with ${label}` });
    await expect(plus).toHaveCSS('opacity', '1');
    const name = history.locator('.name');
    expect(await name.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true);
    const bounds = (await plus.boundingBox())!;
    expect(bounds.x + bounds.width).toBeLessThanOrEqual(390);
    await plus.tap();
    await expect(drawer.getByRole('alert')).toHaveText('Could not create this chat');
    await expect(history).toHaveAttribute('aria-expanded', 'false');
  });
});

test('Stop is offered only where a stop does something: never during a plain Quick Chat send', async ({ page }) => {
  await mockChat(page);
  // A plain Quick Chat send that never completes (the stream stays open).
  await page.route((url) => url.pathname === '/api/chat/send', () => new Promise(() => {}));
  await page.goto('/');
  await expect(page.getByRole('button', { name: 'Chats with Go Coder' })).toBeVisible();
  await page.locator('#composer-input').fill('just a plain message');
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect(page.getByLabel('Assistant is working')).toBeVisible();
  // Plain chat runs outside the engine: /cancel would be a silent no-op that
  // reported a stop that never happened — so no Stop button is offered.
  await expect(page.getByRole('button', { name: 'Stop run' })).toHaveCount(0);
});


test('a historical companion chat stays readable under Other chats', async ({ page }) => {
  await mockChat(page);
  const archived = { id: 'old-review', type: 'research', status: 'completed', is_warden: false, title: 'Old review', agent: 'reviewer', created_at: new Date().toISOString(), updated_at: new Date().toISOString() };
  await page.route('**/api/sessions?*', (route) => route.fulfill({ json: { sessions: [archived], truncated: false } }));
  await page.route('**/api/sessions/old-review/state', (route) => route.fulfill({ json: { session: archived, executions: [] } }));
  await page.route((url) => url.pathname === '/api/chat/messages' && url.searchParams.get('session_id') === archived.id,
    (route) => route.fulfill({ json: { messages: [
      { id: 'old-prompt', seq: 1, role: 'user', content: 'Review the release.' },
      { id: 'old-reply', seq: 2, role: 'assistant', agent: 'reviewer', content: 'Historical review result' },
    ], next_cursor: 2, truncated: false } }));
  await page.goto('/');
  const history = page.getByRole('list', { name: 'Recent conversations' });
  await history.getByRole('button', { name: /Old review/ }).click();
  await expect(page.getByText('Historical review result')).toBeVisible();
  await expect(page.getByText('This conversation is read-only.', { exact: false })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Send message' })).toBeDisabled();
});

test('the header and send use each agent chat model when switching between pins and overrides', async ({ page, preferencesDaemon }) => {
  preferencesDaemon.stored = {epoch:1,layout:{chat_model_preferences:[{session_id:'default',model:'openrouter/model'}]}};
  await mockChat(page);
  const modelList = [{ provider: 'local', id: 'coder-pin' }, { provider: 'local', id: 'research-pin' }, { provider: 'local', id: 'override' }];
  const coder = { id: 'chat-coder', type: 'research', status: 'created', agent: 'coder', ward: 'markets', title: 'Coder session' };
  const researcher = { ...coder, id: 'chat-research', agent: 'researcher', title: 'Research session' };
  await page.route('**/api/models', (route) => route.fulfill({ json: { models: modelList } }));
  await page.route('**/api/agents', (route) => route.fulfill({ json: {
    agents: [{ ...AGENTS[0], model: 'local/coder-pin' }, { ...AGENTS[2], model: 'local/research-pin' }],
  } }));
  await page.route((url) => url.pathname === '/api/sessions', (route) =>
    route.fulfill({ json: { sessions: [coder, researcher], truncated: false } }));
  await page.route('**/api/sessions/chat-*/state', (route) => route.fulfill({ json: {
    session: route.request().url().includes('chat-coder') ? coder : researcher, executions: [],
  } }));
  const sent: { session_id: string; model: string }[] = [];
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    sent.push(route.request().postDataJSON());
    return route.fulfill({ json: { messages: [], end_cursor: 0 } });
  });

  await page.goto('/research/chat-coder');
  const picker = page.getByRole('combobox', { name: 'Chat model' });
  await expect(picker).toHaveAttribute('title', 'local/coder-pin');
  await picker.click();
  await page.getByRole('option', { name: 'override' }).click();
  await expect(picker).toHaveAttribute('title', 'local/override');
  await page.locator('#composer-input').fill('Check the build.');
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect.poll(() => sent[0]).toMatchObject({ session_id: coder.id, model: 'local/override' });

  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  await nav.getByRole('button', { name: 'Chats with researcher' }).click();
  await nav.getByRole('list', {name:'Chats with researcher'}).getByRole('button', { name: /Research session/ }).click();
  await expect(picker).toHaveAttribute('title', 'local/research-pin');
  await page.locator('#composer-input').fill('Check the sources.');
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect.poll(() => sent[1]).toMatchObject({ session_id: researcher.id, model: 'local/research-pin' });
  const saved = () => page.evaluate(() => {
    const bodies = Reflect.get(window,'__prefBodies') as Array<{body:{layout?: {chat_model_preferences?: unknown}}}>;
    return bodies.filter(item=>item.body.layout?.chat_model_preferences).at(-1)?.body.layout;
  });
  await expect.poll(async () => (await saved())?.chat_model_preferences).toEqual([
    {session_id:coder.id,model:'local/override'},
    {session_id:'default',model:'openrouter/model'},
  ]);
  preferencesDaemon.stored = {epoch:2,layout:await saved()};
  await page.goto('/research/chat-coder');
  await expect(picker).toHaveAttribute('title','local/override');
  await page.goto('/research/chat-research');
  await expect(picker).toHaveAttribute('title','local/research-pin');

});
