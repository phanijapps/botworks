import { test, expect, type Page } from './helpers';

const stamp = '2026-12-14T12:00:00Z';
const agent = {
  revision: 'a'.repeat(64),
  name: 'project-notes', type: 'ward', ward: 'configured-ward', display_name: 'Project Notes',
  description: 'Find my notes.', model: 'local/pinned-model', system_prompt: 'Help with notes.',
  skills: true, memory_recall: true, memory_recall_limit: 8,
};
const chat = {
  id: 'notes-one', type: 'research', status: 'created', agent: agent.name, ward: 'chat-ward',
  title: 'Notes today', is_warden: false, created_at: stamp, updated_at: stamp,
};
const second = { ...chat, id: 'notes-two', title: 'Notes tomorrow' };

async function fixture(page: Page) {
  const runtime = {
    missingChat: false, unavailableChat: false, missingAgent: false, failSave: false, running: false, newName: '',
    stateDelay: undefined as Promise<void> | undefined,
  };
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => route.fulfill({ status: 404, json: {} }));
  await page.route('**/api/models', (route) => route.fulfill({
    json: { models: [{ provider: 'local', id: 'pinned-model' }, { provider: 'local', id: 'override' }] },
  }));
  await page.route('**/api/wards', (route) => route.fulfill({
    json: { vault_root: '/work/wards', wards: [{ name: agent.ward, archetype: 'generic', lint_status: 'clean' }] },
  }));
  await page.route('**/api/chat/default-model', (route) => route.fulfill({ json: { model: 'local/pinned-model' } }));
  await page.route('**/api/agents', (route) => route.fulfill({
    json: { agents: runtime.missingAgent ? [] : [{ ...agent, display_name: runtime.newName || agent.display_name }] },
  }));
  await page.route('**/api/agents/project-notes', (route) => {
    if (runtime.missingAgent) return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'Agent removed.' } } });
    if (route.request().method() === 'PATCH') {
      if (runtime.failSave) return route.fulfill({ status: 400, json: { error: { code: 'invalid_request', message: 'Save failed.' } } });
      runtime.newName = route.request().postDataJSON().display_name;
    }
    return route.fulfill({ json: { ...agent, display_name: runtime.newName || agent.display_name } });
  });
  await page.route((url) => url.pathname === '/api/sessions', (route) => route.fulfill({
    json: { sessions: runtime.missingChat ? [second] : [chat, second], truncated: false },
  }));
  await page.route('**/api/sessions/*/state', async (route) => {
    const isFirst = route.request().url().endsWith('/notes-one/state');
    if (isFirst && runtime.missingChat) return route.fulfill({ status: 404, json: {} });
    if (isFirst && runtime.unavailableChat) return route.fulfill({ status: 503, json: {} });
    if (isFirst && runtime.stateDelay) await runtime.stateDelay;
    return route.fulfill({ json: { session: isFirst ? chat : second,
      ...(isFirst && runtime.running ? { cancellable_run_id: 'one-live-run' } : {}),
    } });
  });
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => route.fulfill({
    json: { messages: [], next_cursor: 0, truncated: false },
  }));
  return runtime;
}

test('agent welcome is centered and technical context stays in the conversation heading', async ({ page }) => {
  await fixture(page);
  await page.goto('/research/notes-one');
  for (const viewport of [{ width: 1440, height: 900 }, { width: 960, height: 640 }, { width: 390, height: 560 }]) {
    await page.setViewportSize(viewport);
    const welcome = page.getByRole('heading', { name: 'Start a chat with Project Notes' });
    await expect(welcome).toBeVisible();
    await expect.poll(() => welcome.evaluate((heading) => {
      const box = heading.getBoundingClientRect();
      const transcript = heading.closest('.transcript')!.getBoundingClientRect();
      return Math.max(
        Math.abs(box.y + box.height / 2 - (transcript.y + transcript.height / 2)),
        Math.abs(box.x + box.width / 2 - (transcript.x + transcript.width / 2)),
      );
    })).toBeLessThan(6);
    const status = page.getByLabel('Agent chat status');
    await expect(status).toContainText('chat-ward');
    await expect(status).not.toContainText('configured-ward');
    await expect(status.getByRole('button', { name: 'Configure' })).toBeInViewport();
    const footer = (await status.boundingBox())!;
    const composer = (await page.locator('form.composer').boundingBox())!;
    expect(footer.y + footer.height).toBeLessThan(composer.y);
    await expect(page.getByRole('button', { name: 'Run details' })).toHaveCount(0);
  }
});

test('Configure returns to the originating chat, including dirty cancel and save failure', async ({ page }) => {
  const runtime = await fixture(page);
  await page.goto('/research/notes-one');
  await page.getByRole('combobox', { name: 'Chat model' }).click();
  await page.getByRole('option', { name: /override/ }).click();
  const composer = page.locator('#composer-input');
  await composer.fill('Unsent first-chat draft');
  await page.getByRole('button', { name: 'Configure', exact: true }).click();
  await expect(page).toHaveURL(/notes-one\/agent-settings$/);
  await expect(page.getByRole('form', { name: 'Configure project-notes' }).getByRole('heading', { name: 'Project Notes', exact: true })).toBeVisible();
  const purpose = page.getByRole('textbox', { name: 'Purpose', exact: true });
  await purpose.fill('Update how this agent works');
  await page.getByRole('button', { name: 'Back to chat' }).click();
  const dialog = page.getByRole('dialog', { name: 'Discard unsaved changes?' });
  await expect(dialog).toBeVisible();
  await dialog.getByRole('button', { name: 'Keep editing' }).click();
  runtime.failSave = true;
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(purpose).toHaveValue('Update how this agent works');
  await expect(page.getByRole('alert')).toContainText('Save failed.');
  await expect(page).toHaveURL(/notes-one\/agent-settings$/);
  runtime.failSave = false;
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page).toHaveURL(/notes-one$/);
  await expect(composer).toHaveValue('Unsent first-chat draft');
  await expect(page.getByLabel('Agent chat status')).toContainText('Model override');
  await expect(page.getByRole('button', { name: 'Configure', exact: true })).toBeFocused();
});

test('editor deep link survives reload and a removed origin opens a safe fallback', async ({ page }) => {
  const runtime = await fixture(page);
  await page.goto('/research/notes-two/agent-settings');
  await expect(page.getByRole('form', { name: 'Configure project-notes' }).getByRole('heading', { name: 'Project Notes', exact: true })).toBeVisible();
  await page.reload();
  await page.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(page).toHaveURL(/notes-two$/);
  await page.getByRole('button', { name: 'Configure', exact: true }).click();
  await page.goBack();
  await expect(page.getByRole('button', { name: 'Configure', exact: true })).toBeVisible();
  await page.goForward();
  await expect(page.getByRole('form', { name: 'Configure project-notes' }).getByRole('heading', { name: 'Project Notes', exact: true })).toBeVisible();
  await page.goto('/research/notes-one/agent-settings');
  await expect(page.getByRole('form', { name: 'Configure project-notes' }).getByRole('heading', { name: 'Project Notes', exact: true })).toBeVisible();
  runtime.missingChat = true;
  await page.getByRole('button', { name: 'Back to chat' }).click();
  await expect(page.getByRole('alert')).toContainText('Research session not found');
  await expect(page.getByRole('button', { name: 'Open Quick Chat' })).toBeVisible();
});

test('a live agent chat stays open through configuration and loses its intro', async ({ page }) => {
  const runtime = await fixture(page);
  await page.goto('/research/notes-one');
  await expect(page.getByRole('heading', { name: 'Start a chat with Project Notes' })).toBeVisible();
  runtime.running = true;
  let releaseState!: () => void;
  runtime.stateDelay = new Promise((resolve) => { releaseState = resolve; });
  await page.reload();
  await expect(page.locator('#composer-input')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Start a chat with Project Notes' })).toHaveCount(0);
  runtime.stateDelay = undefined;
  releaseState();
  await expect(page.getByRole('button', { name: 'Stop run', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Start a chat with Project Notes' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Configure', exact: true }).click();
  await page.getByRole('button', { name: 'Back to chat' }).click();
  await expect(page.getByRole('button', { name: 'Stop run', exact: true })).toBeVisible();
});

test('a transient refresh failure on return keeps the draft and offers retry', async ({ page }) => {
  const runtime = await fixture(page);
  await page.goto('/research/notes-one');
  const composer = page.locator('#composer-input');
  await composer.fill('Keep this draft even when the daemon cannot refresh');
  await page.getByRole('button', { name: 'Configure', exact: true }).click();
  await expect(page.getByRole('form', { name: 'Configure project-notes' }).getByRole('heading', { name: 'Project Notes', exact: true })).toBeVisible();
  runtime.unavailableChat = true;
  await page.getByRole('button', { name: 'Back to chat' }).click();
  await expect(page).toHaveURL(/notes-one$/);
  await expect(composer).toHaveValue('Keep this draft even when the daemon cannot refresh');
  const notice = page.getByText('Could not refresh this chat.');
  await expect(notice).toBeVisible();
  runtime.unavailableChat = false;
  await page.getByRole('button', { name: 'Retry', exact: true }).click();
  await expect(notice).toHaveCount(0);
  await expect(composer).toHaveValue('Keep this draft even when the daemon cannot refresh');
});

test('Configure preserves the transcript viewport on return', async ({ page }) => {
  await fixture(page);
  const messages = Array.from({ length: 40 }, (_, index) => ({
    id: `message-${index}`, seq: index + 1, role: index % 2 ? 'assistant' : 'user',
    content: `Note ${index + 1}`, execution_id: 'exec-root-notes-one', created_at: stamp,
  }));
  await page.route('**/api/chat/messages?**', (route) => route.fulfill({
    json: { messages, next_cursor: messages.length, truncated: false },
  }));
  await page.goto('/research/notes-one');
  await expect(page.getByText('Note 40', { exact: true })).toBeVisible();
  const transcript = page.getByRole('region', { name: 'Conversation transcript' });
  await transcript.evaluate((node) => { node.scrollTop = 240; });
  await expect.poll(() => transcript.evaluate((node) => node.scrollTop)).toBe(240);
  await page.getByRole('button', { name: 'Configure', exact: true }).click();
  await page.getByRole('button', { name: 'Back to chat' }).click();
  await expect(page.getByRole('button', { name: 'Configure', exact: true })).toBeFocused();
  await expect.poll(() => transcript.evaluate((node) => node.scrollTop)).toBe(240);
});
