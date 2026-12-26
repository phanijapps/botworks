import AxeBuilder from '@axe-core/playwright';
import { test, expect, type Page } from './helpers';
import { sameColor } from '../src/shared/styles/palette';
import { resolved } from '../src/shared/styles/themes';

async function mockChat(page: Page, messages: unknown[] = []) {
  await page.route('**/api/agents/prompt/preview', (route) => {
    const { draft } = route.request().postDataJSON();
    const fields = Object.entries(draft.operating_instructions ?? {});
    const text = fields.map(([key, value]) => `### ${key[0].toUpperCase() + key.slice(1)}\n\n${value}`).join('\n\n');
    return route.fulfill({ json: { scope: 'authored', soul_source: 'inline', compiled_prompt: text } });
  });
  await page.route('**/api/wards', (route) =>
    route.fulfill({ json: { vault_root: '/work/wards', wards: [{ name: 'markets', archetype: 'generic', lint_status: 'clean' }] } }));
  await page.route('**/api/agents/setup/inspect', (route) => {
    const { name, path } = route.request().postDataJSON();
    return route.fulfill({ json: { path: path ?? `/work/wards/${name}`, actions: ['create'], fingerprint: 'a'.repeat(64),
      has_instructions: false, local_only: false, locality_unknown: false } });
  });
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages, next_cursor: 0, truncated: false }) });
    }
    return route.fallback();
  });
}

async function configureDefaultWard(creator: ReturnType<Page['getByRole']>) {
  await creator.getByRole('button', { name: 'Detailed authoring' }).click();
  await expect(creator.getByRole('radio', { name: 'Default location' })).toBeChecked();
  await expect(creator.getByRole('combobox', { name: 'Ward', exact: true })).toHaveCount(0);
  await creator.getByRole('textbox', { name: 'Ward name' }).fill('coding');
  await expect(creator).toContainText('/work/wards/coding');
  await creator.getByRole('button', { name: 'Continue', exact: true }).click();
}

async function completeInstructions(creator: ReturnType<Page['getByRole']>, goal: string, workflow = 'Read the source first.') {
  const next = creator.getByRole('button', { name: 'Continue', exact: true });
  await creator.getByRole('textbox', { name: 'Identity', exact: true }).fill('A coding specialist.');
  await next.click();
  await creator.getByRole('textbox', { name: 'Goal', exact: true }).fill(goal);
  await next.click();
  await creator.getByRole('textbox', { name: 'Soul', exact: true }).fill('# Soul\n\nBe clear.\n');
  await next.click();
  await creator.getByRole('textbox', { name: 'Procedure', exact: true }).fill('Keep original references.');
  await next.click();
  await creator.getByRole('textbox', { name: 'Workflow', exact: true }).fill(workflow);
  await next.click();
  await creator.getByRole('textbox', { name: 'Guardrails', exact: true }).fill('Ask before changing files.');
  await next.click();
  await creator.getByRole('button', { name: 'Skip verification' }).click();
}

test('the sidebar is the only Agents destination', async ({ page }) => {
  await mockChat(page);
  await page.route('**/api/agents', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        agents: [
          { type: 'ward', name: 'researcher', display_name: 'Research Agent', description: 'Gathers evidence.', model: 'zai/glm-5.3', tools: ['clock_now'], ward: 'markets', max_depth: 0 },
          { name: 'coder', description: 'Writes Go.', folder: '/work/app', max_depth: 0 },
        ],
      }),
    }),
  );
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const settings = page.getByRole('dialog', { name: 'Settings' });
  await expect(settings.getByRole('button', { name: 'Agents', exact: true })).toHaveCount(0);
  // Settings gained a Skills section (32eec00: shared skills), distinct from the sidebar's
  // hub — so only Agents is asserted to live in the sidebar alone.
  await settings.getByRole('button', { name: 'Close Settings' }).click();
  await page.getByRole('button', { name: 'Agents', exact: true }).click();
  await expect(page).toHaveURL(/\/agents$/);
  await expect(page.getByRole('heading', { name: 'Agents', exact: true, level: 1 })).toBeVisible();
  const roster = page.getByRole('list', { name: 'Configured agents' });
  await expect(roster.getByRole('listitem')).toHaveCount(1);
  await roster.getByRole('button', { name: 'Research Agent Gathers evidence.', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Research Agent' })).toBeFocused();
  await expect(page.getByRole('region', { name: 'Agents', exact: true }).getByRole('button', { name: 'New chat', exact: true })).toBeVisible();
  const original = { revision: 'e'.repeat(64), type: 'ward', name: 'researcher', display_name: 'Research Agent', ward: 'markets', skills: true, memory_recall: true };
  let submitted: Record<string, unknown> | undefined;
  await page.route('**/api/agents/researcher', (route) => {
    if (route.request().method() === 'PATCH') submitted = route.request().postDataJSON();
    return route.fulfill({ json: { ...original, ...submitted } });
  });
  await page.getByRole('button', { name: 'Configure', exact: true }).click();
  const form = page.getByRole('form', { name: 'Configure researcher' });
  await expect(form).toBeVisible();
  await expect(form.getByRole('group', { name: 'Workspace', exact: true })).toHaveCount(0);
  await form.getByRole('textbox', { name: 'Purpose' }).fill('Find primary sources');
  await form.getByRole('switch', { name: 'Alaya memory' }).uncheck();
  await form.getByRole('switch', { name: 'Generative UI' }).check();
  await form.getByRole('tab', { name: 'Settings', exact: true }).press('ArrowRight');
  await expect(form.getByRole('tab', { name: 'Advanced settings' })).toHaveAttribute('aria-selected', 'true');
  await form.getByRole('textbox', { name: 'Model pin (optional)' }).fill('zai/glm-5.3');
  await form.getByRole('tab', { name: 'Instructions', exact: true }).click();
  await form.getByRole('button', { name: 'Identity', exact: true }).click();
  await form.getByRole('button', { name: 'Use purpose as goal' }).click();
  await form.getByRole('textbox', { name: 'Identity', exact: true }).fill('A research librarian.');
  await form.getByRole('button', { name: 'Procedure', exact: true }).click();
  await form.getByRole('textbox', { name: 'Procedure', exact: true }).fill('Preserve citations.');
  await form.getByRole('button', { name: 'Tools & memory' }).click();
  await form.getByRole('textbox', { name: 'Tools & memory' }).fill('Use the archive skill.');
  await form.getByRole('button', { name: 'Change memory settings' }).click();
  await expect(form.getByRole('switch', { name: 'Alaya memory' })).toBeFocused();
  await expect(form.getByRole('switch', { name: 'Alaya memory' })).not.toBeChecked();
  await form.getByRole('tab', { name: 'Instructions', exact: true }).click();
  await form.getByRole('button', { name: 'Compiled prompt', exact: true }).click();
  const preview = form.getByRole('region', { name: 'Read-only compiled prompt' });
  await expect(preview).toContainText('### Procedure');
  await expect(preview).toContainText('Use the archive skill.');
  await expect(form.getByRole('textbox')).toHaveCount(0);
  await form.getByRole('button', { name: 'Save changes' }).click();
  await expect.poll(() => submitted).toMatchObject({
    ward: 'markets', description: 'Find primary sources', alaya_enabled: false, generative_ui: true,
    model: 'zai/glm-5.3', prompt_patch: { operating_instructions: {
      goal: 'Find primary sources', identity: 'A research librarian.',
      procedure: 'Preserve citations.', tools_and_memory: 'Use the archive skill.',
    } },
  });
  expect(submitted?.folder).toBeUndefined();
});

test('the Agents directory shows its empty state and create action', async ({ page }) => {
  await mockChat(page);
  await page.route('**/api/agents', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ agents: [] }) }),
  );
  await page.goto('/agents');
  await expect(page.getByRole('heading', { name: 'No agents yet' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Create agent' })).toBeVisible();
});

test('the Agents hub creates an agent and it appears in the sidebar roster immediately', async ({ page }) => {
  await mockChat(page);
  let created: { name?: string; ward?: string; type?: string; tools?: string[] } | null = null;
  await page.route('**/api/agents/setup', (route) => {
    created = route.request().postDataJSON().agent;
    return route.fulfill({ status: 201, json: { ...created, system_prompt: 'Write Go.', skills: true, memory_recall: true, memory_recall_limit: 8 } });
  });
  await page.route('**/api/agents', (route) => {
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ agents: [
        { name: 'reviewer', display_name: 'Reviewer' },
        ...(created ? [{ name: created.name, ward: created.ward, type: created.type }] : []),
      ], load_errors: [] }),
    });
  });
  await page.goto('/agents');
  await page.getByRole('button', { name: 'Create agent' }).click();
  const creator = page.getByRole('form', { name: 'Create agent' });
  await configureDefaultWard(creator);
  const display = creator.getByRole('textbox', { name: 'Display name' });
  await expect(display).toBeFocused();
  await display.fill('Coder');
  await creator.getByRole('textbox', { name: 'High-level goal' }).fill('Create a Go coding agent.');
  await completeInstructions(creator, 'Write Go.', 'Run tests.');
  await expect(creator.getByRole('checkbox', { name: 'Generative UI' })).toBeChecked();
  await creator.getByRole('button', { name: 'Advanced' }).click();
  await page.getByRole('group', { name: 'Tools' }).getByLabel('None').check();
  await page.getByRole('spinbutton', { name: /Max steps/ }).fill('24');
  await creator.getByRole('button', { name: 'Continue' }).click();
  await expect(creator.getByLabel('System prompt preview')).toContainText('Run tests.');
  await creator.getByRole('button', { name: 'Create agent' }).click();
  await expect(creator).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'coder', exact: true })).toBeFocused();
  await expect(page.getByRole('button', { name: 'New chat', exact: true }).last()).toBeVisible();
  expect(created).toMatchObject({ name: 'coder', type: 'ward', ward: 'coding', generative_ui: true, tools: [], max_steps: 24,
    operating_instructions: { soul: '# Soul\n\nBe clear.\n', goal: 'Write Go.', workflow: 'Run tests.' } });
  // The hub — cards, badges, action buttons and their target sizes — passes axe.
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()).violations).toEqual([]);
  const undersized = await page.locator('button:visible:not(:disabled)').evaluateAll((els) => els.filter((el) => { const r = el.getBoundingClientRect(); return r.width < 24 || r.height < 24; }).map((el) => el.getAttribute('aria-label') ?? el.textContent));
  expect(undersized).toEqual([]);
  // The sidebar roster (expanded) shows the new agent too.
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  await expect(nav.getByRole('list', { name: 'Sessions' })).toBeVisible();
  await expect(nav.getByRole('button', { name: 'Schedules', exact: true })).toBeVisible();
  await expect(nav.getByRole('button', { name: 'Memory', exact: true })).toBeVisible();
  await nav.getByRole('button', { name: 'Chats', exact: true }).click();
  await expect(nav.getByRole('button', { name: 'Chats with coder' })).toBeVisible();
});

test('creation errors preserve the draft and Escape restores the opener', async ({ page }) => {
  await mockChat(page);
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [{ name: 'coder' }] } }));
  await page.route('**/api/agents/setup', (route) =>
    route.fulfill({ status: 409, json: { code: 'duplicate_name', message: 'An agent named coder already exists.' } }));
  await page.goto('/agents');
  const opener = page.getByRole('region', { name: 'Agents' }).getByRole('button', { name: 'Create agent' });
  await opener.click();
  const creator = page.getByRole('form', { name: 'Create agent' });
  await configureDefaultWard(creator);
  await creator.getByRole('textbox', { name: 'Display name' }).fill('Coder');
  await creator.getByRole('textbox', { name: 'High-level goal' }).fill('Write Go.');
  await creator.getByText('Edit file name', { exact: true }).click();
  const name = creator.getByRole('textbox', { name: 'Name', exact: true });
  await name.fill('coder');
  await completeInstructions(creator, 'Write Go.');
  await creator.getByRole('button', { name: 'Continue' }).click();
  await creator.getByRole('button', { name: 'Create agent' }).click();
  await expect(creator.getByRole('alert')).toContainText('already exists');
  await expect(name).toHaveValue('coder');
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: 'Discard changes' }).click();
  await expect(creator).toHaveCount(0);
  await expect(opener).toBeFocused();
});

test('the compiled prompt preview follows the selected palette in System mode', async ({ page }) => {
  await mockChat(page);
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [] } }));
  await page.emulateMedia({ colorScheme: 'light' });
  await page.goto('/agents');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const settings = page.getByRole('dialog', { name: 'Settings' });
  await settings.getByRole('radio', { name: /Warm Paper/ }).click();
  await settings.getByRole('radio', { name: 'System', exact: true }).click();
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: 'Create agent', exact: true }).click();
  const creator = page.getByRole('form', { name: 'Create agent' });
  await configureDefaultWard(creator);
  await creator.getByRole('textbox', { name: 'Display name', exact: true }).fill('Reviewer');
  await creator.getByRole('textbox', { name: 'High-level goal' }).fill('Review releases.');
  await completeInstructions(creator, 'Review releases.');
  await creator.getByRole('button', { name: 'Continue', exact: true }).click();
  const preview = creator.getByRole('region', { name: 'System prompt preview' });
  await expect(preview).toContainText('Review releases.');

  for (const scheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme: scheme });
    await expect(page.locator('html')).toHaveAttribute('data-scheme', scheme);
    const palette = resolved('warm-paper', scheme);
    const field = await preview.evaluate((el) => getComputedStyle(el).backgroundColor);
    expect(sameColor(field, palette['--ds-color-field'])).toBe(true);
  }
});

test('the Agents hub deletes an agent after confirmation', async ({ page }) => {
  await mockChat(page);
  let deleted = false;
  await page.route('**/api/agents', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ agents: deleted ? [] : [{ name: 'gone', type: 'ward', ward: 'markets', description: 'Soon gone.' }], load_errors: [] }) });
    }
    return route.fallback();
  });
  await page.route('**/api/agents/gone', (route) => {
    if (route.request().method() === 'DELETE') {
      deleted = true;
      return route.fulfill({ status: 204, body: '' });
    }
    return route.fallback();
  });
  await page.goto('/agents');
  await page.getByRole('list', { name: 'Configured agents' }).locator('button[data-agent=gone]').click();
  await page.getByRole('button', { name: 'Delete agent', exact: true }).click();
  const dialog = page.getByRole('alertdialog');
  await expect(dialog).toContainText('Delete $gone?');
  // The destructive action stays readable on hover (the generic button:hover
  // rule once repainted its fill under the on-danger label): axe measures it.
  await page.getByRole('alertdialog').getByRole('button', { name: 'Delete agent' }).hover();
  await page.waitForTimeout(200);
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([]);
  await dialog.getByRole('button', { name: 'Delete agent' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText('No agents yet')).toBeVisible();
  // Focus lands on a surviving control after the row unmounts, never on <body>.
  await expect(page.getByRole('button', { name: 'Create agent' })).toBeFocused();
});


test('creating at a chosen location keeps editable instructions across a save retry', async ({ page }) => {
  await page.setViewportSize({ width: 960, height: 640 });
  const location = '/work/project-notes';
  let attempts = 0;
  let operationId = '';
  await mockChat(page);
  await page.route('**/api/chat/default-model', (route) => route.fulfill({ json: { model: 'local/model' } }));
  await page.route('**/api/agents/draft', (route) => {
    expect(attempts).toBe(0);
    expect(route.request().postDataJSON()).toEqual({ goal: 'Review the notes', section: 'workflow', notes: 'Goal: Review the notes',
      setup_location: { name: 'project-notes', path: location }, setup_fingerprint: 'a'.repeat(64) });
    return route.fulfill({ json: { section_text: 'Sort by subject.' } });
  });
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [] } }));
  await page.route('**/api/agents/setup', (route) => {
    const data = route.request().postDataJSON();
    expect(data.location).toEqual({ name: 'project-notes', path: location });
    expect(data.action).toBe('create');
    expect(data.agent).toMatchObject({ ward: 'project-notes', ward_prompt: false, generative_ui: true, alaya_enabled: false });
    expect(data.agent.operating_instructions.workflow).toBe('Group notes by subject.');
    if (attempts) expect(data.operation_id).toBe(operationId);
    operationId = data.operation_id;
    attempts++;
    return attempts === 1
      ? route.fulfill({ status: 500, json: { code: 'write', message: 'Temporary write failure.' } })
      : route.fulfill({ status: 201, json: data.agent });
  });
  await page.goto('/agents');
  await page.getByRole('button', { name: 'Create agent' }).click();
  const dialog = page.getByRole('form', { name: 'Create agent' });
  await dialog.getByRole('button', { name: 'Detailed authoring' }).click();
  await dialog.getByRole('radio', { name: 'Choose a location' }).check();
  await dialog.getByRole('textbox', { name: 'Ward name' }).fill('project-notes');
  const pathField = dialog.getByRole('textbox', { name: 'New folder path' });
  await pathField.fill(location);
  const next = dialog.getByRole('button', { name: 'Continue' });
  await expect(next).toBeInViewport({ ratio: 1 });
  await next.click();
  const displayName = dialog.getByRole('textbox', { name: 'Display name' });
  await displayName.fill('Archivist');
  await dialog.getByRole('button', { name: 'Back' }).click();
  await expect(pathField).toHaveValue(location);
  await next.click();
  await expect(displayName).toHaveValue('Archivist');
  await dialog.getByRole('textbox', { name: 'High-level goal' }).fill('Organize notes');
  await next.click();
  await dialog.getByRole('textbox', { name: 'Goal', exact: true }).fill('Review the notes');
  await next.click();
  await dialog.locator('input[type=file]').setInputFiles({ name: 'SOUL.md', mimeType: 'text/markdown', buffer: Buffer.from('Be precise.\n') });
  await expect(dialog.getByRole('textbox', { name: 'Soul' })).toHaveValue('Be precise.\n');
  await next.click();
  await next.click();
  const workflow = dialog.getByRole('textbox', { name: 'Workflow' });
  await dialog.getByRole('button', { name: 'Generate draft' }).click();
  await expect(workflow).toHaveValue('');
  await dialog.getByRole('button', { name: 'Use draft' }).click();
  await expect(workflow).toHaveValue('Sort by subject.');
  await workflow.fill('Group notes by subject.');
  await next.click();
  await dialog.getByRole('textbox', { name: 'Guardrails' }).fill('Ask before deleting.');
  await next.click();
  await dialog.getByRole('button', { name: 'Skip verification' }).click();
  await dialog.getByRole('checkbox', { name: 'Enable Alaya memory' }).uncheck();
  await next.click();
  await dialog.getByRole('button', { name: 'Create agent' }).click();
  await expect(dialog.getByRole('alert')).toContainText('Temporary write failure');
  await expect(dialog.getByLabel('System prompt preview')).toContainText('Group notes by subject.');
  await dialog.getByRole('button', { name: 'Create agent' }).click();
  await expect(dialog).toHaveCount(0);
  expect(attempts).toBe(2);
});

test('ward locations offers relinking for a missing folder and updates its path', async ({ page }) => {
  let path = '/work/old-notes';
  let orphaned = true;
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [] } }));
  await page.route('**/api/wards', (route) => route.fulfill({
    json: { vault_root: '/ward-vault', wards: [{ name: 'notes', location: { id: 'ward-id', path, orphaned } }] },
  }));
  await page.route('**/api/wards/notes/location', (route) => {
    expect(route.request().postDataJSON()).toEqual({ mode: 'relink', path: '/work/new-notes' });
    path = '/work/new-notes';
    orphaned = false;
    return route.fulfill({ json: { name: 'notes', location: { id: 'ward-id', path, orphaned } } });
  });
  await page.goto('/agents');
  await page.getByRole('button', { name: 'Ward locations' }).click();
  const dialog = page.getByRole('dialog', { name: 'Ward locations' });
  await expect(dialog).toContainText('Folder missing');
  await dialog.getByRole('button', { name: 'Relink notes' }).click();
  await dialog.getByRole('textbox', { name: 'Current folder path' }).fill('/work/new-notes');
  await dialog.getByRole('button', { name: 'Relink folder' }).click();
  await expect(dialog.getByRole('status')).toContainText('Relinked notes');
  await expect(dialog).toContainText('/work/new-notes');
  await expect(dialog.getByRole('button', { name: 'Move notes' })).toBeVisible();
});

test('recreating an agent offers the registered missing ward and keeps its draft', async ({ page }) => {
  await mockChat(page);
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [] } }));
  await page.route('**/api/agents/setup/inspect', (route) => route.fulfill({ json: {
    path: '/work/wards/image-analyzer', registered_path: '/work/wards/image-analyzer',
    actions: ['recreate'], fingerprint: 'a'.repeat(64), has_instructions: false, local_only: true, locality_unknown: true,
  } }));
  let committed = false;
  await page.route('**/api/agents/setup', (route) => {
    const req = route.request().postDataJSON();
    expect(req).toMatchObject({ action: 'recreate', location: { name: 'image-analyzer' }, agent: { name: 'image-analyzer', ward_prompt: false } });
    expect(req.confirm_replace).toBeUndefined();
    expect(req.allow_remote).toBeUndefined();
    committed = true;
    return route.fulfill({ status: 201, json: req.agent });
  });
  await page.goto('/agents');
  await page.getByRole('button', { name: 'Create agent' }).click();
  const wizard = page.getByRole('form', { name: 'Create agent' });
  await wizard.getByRole('button', { name: 'Detailed authoring' }).click();
  await wizard.getByRole('textbox', { name: 'Ward name' }).fill('image-analyzer');
  await wizard.getByRole('button', { name: 'Continue' }).click();
  await expect(wizard.getByRole('radio', { name: 'Recreate ward folder' })).toBeChecked();
  await expect(wizard.getByText(/keeps the same ward identity/)).toBeVisible();
  await wizard.getByRole('button', { name: 'Continue' }).click();
  await wizard.getByRole('textbox', { name: 'Display name' }).fill('Image Analyzer');
  const goal = wizard.getByRole('textbox', { name: 'High-level goal', exact: true });
  await goal.fill('Describe the images in this folder.');
  await wizard.getByRole('button', { name: 'Back' }).click();
  await wizard.getByRole('button', { name: 'Continue' }).click();
  await expect(goal).toHaveValue('Describe the images in this folder.');
  await completeInstructions(wizard, 'Describe the images in this folder.');
  await wizard.getByRole('button', { name: 'Continue' }).click();
  await wizard.getByRole('button', { name: 'Create agent' }).click();
  await expect(wizard).toHaveCount(0);
  expect(committed).toBe(true);
});

test('replacing a ward runtime requires separate confirmation for the exact folder', async ({ page }) => {
  await mockChat(page);
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [] } }));
  await page.route('**/api/agents/setup/inspect', (route) => route.fulfill({ json: {
    path: '/work/wards/image-analyzer', actions: ['keep', 'replace'], fingerprint: 'b'.repeat(64),
    has_instructions: true, local_only: true, locality_unknown: false,
  } }));
  let committed = false;
  await page.route('**/api/agents/setup', (route) => {
    const req = route.request().postDataJSON();
    expect(req).toMatchObject({ action: 'replace', confirm_replace: true, fingerprint: 'b'.repeat(64) });
    committed = true;
    return route.fulfill({ status: 201, json: req.agent });
  });
  await page.goto('/agents');
  await page.getByRole('button', { name: 'Create agent' }).click();
  const wizard = page.getByRole('form', { name: 'Create agent' });
  await wizard.getByRole('button', { name: 'Detailed authoring' }).click();
  await wizard.getByRole('textbox', { name: 'Ward name' }).fill('image-analyzer');
  const next = wizard.getByRole('button', { name: 'Continue' });
  await next.click();
  await expect(wizard.getByRole('radio', { name: 'Keep ward files' })).toBeChecked();
  await wizard.getByRole('radio', { name: 'Replace ward runtime files' }).check();
  await expect(wizard.getByText('/work/wards/image-analyzer/.zbot/', { exact: true })).toBeVisible();
  await expect(next).toBeDisabled();
  expect(committed).toBe(false);
  await wizard.getByRole('checkbox', { name: 'Replace all ward runtime files' }).check();
  await next.click();
  await wizard.getByRole('textbox', { name: 'Display name' }).fill('Image Analyzer');
  await wizard.getByRole('textbox', { name: 'High-level goal', exact: true }).fill('Analyze these images.');
  await completeInstructions(wizard, 'Analyze these images.');
  await wizard.getByRole('button', { name: 'Continue' }).click();
  await wizard.getByRole('button', { name: 'Create agent' }).click();
  await expect(wizard).toHaveCount(0);
  expect(committed).toBe(true);
});

test('Configure retains a draft when compilation fails and retries the current fields', async ({ page }) => {
  await mockChat(page);
  const agent = { name: 'notes', type: 'ward', ward: 'markets', revision: 'b'.repeat(64),
    skills: true, memory_recall: true, operating_instructions: { goal: 'Organize notes' } };
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [agent] } }));
  await page.route('**/api/agents/notes', (route) => route.fulfill({ json: agent }));
  let failed = false;
  await page.route('**/api/agents/prompt/preview', (route) => {
    const identity = route.request().postDataJSON().draft.operating_instructions?.identity;
    if (identity && !failed) {
      failed = true;
      return route.fulfill({ status: 409, json: { code: 'prompt_source_unavailable', message: 'Repair the prompt kind.' } });
    }
    return route.fulfill({ json: { scope: 'authored', soul_source: 'absent', compiled_prompt: identity ?? 'Server compiled the saved definition.' } });
  });
  await page.goto('/agents');
  await page.getByRole('button', { name: 'Configure notes' }).click();
  const form = page.getByRole('form', { name: 'Configure notes' });
  await form.getByRole('tab', { name: 'Instructions' }).click();
  const preview = form.getByRole('region', { name: 'Read-only compiled prompt' });
  await expect(preview).toContainText('Server compiled');
  await form.getByRole('button', { name: 'Identity', exact: true }).click();
  const identity = form.getByRole('textbox', { name: 'Identity', exact: true });
  await identity.fill('An operations librarian');
  await expect(form.getByRole('button', { name: 'Copy', exact: true })).toBeDisabled();
  await expect(form.getByText('Repair the prompt kind.')).toBeVisible();
  await expect(identity).toHaveValue('An operations librarian');
  await form.getByRole('button', { name: 'Retry preview' }).click();
  await expect(preview).toHaveText('An operations librarian');
  await expect(form.getByRole('button', { name: 'Copy', exact: true })).toBeEnabled();
});

test('guided creation starts with purpose, inspects workspace, and creates from reviewed instructions', async ({ page }) => {
  await mockChat(page);
  let created: Record<string, unknown> | undefined;
  await page.route('**/api/agents', route => route.fulfill({ json: { agents: created ? [created] : [] } }));
  await page.route('**/api/agents/setup', route => {
    created = route.request().postDataJSON().agent;
    return route.fulfill({ status: 201, json: created });
  });
  await page.goto('/agents');
  await page.getByRole('button', { name: 'Create agent', exact: true }).click();
  const form = page.getByRole('form', { name: 'Create agent' });
  await expect(form.getByText('Step 1 of 3')).toBeVisible();
  await form.getByRole('textbox', { name: 'Agent name' }).fill('Local Research');
  await form.getByRole('textbox', { name: 'Purpose' }).fill('Compare local resources.');
  await form.getByRole('button', { name: 'Continue', exact: true }).click();
  await expect(form.getByRole('textbox', { name: 'Ward name' })).toHaveValue('local-research');
  await expect(form).toContainText('/work/wards/local-research');
  await form.getByRole('button', { name: 'Continue', exact: true }).click();
  await expect(form.getByText('Step 3 of 3')).toBeVisible();
  await form.getByRole('button', { name: 'Purpose', exact: true }).click();
  await form.getByRole('textbox', { name: 'Purpose' }).fill('Compare local venues.');
  await form.getByRole('button', { name: 'Review', exact: true }).click();
  await expect(form.getByRole('textbox', { name: 'Goal', exact: true })).toHaveValue('Compare local venues.');
  await form.getByRole('textbox', { name: 'Workflow', exact: true }).fill('Compare the sources and present the evidence.');
  await form.getByRole('button', { name: 'Create agent', exact: true }).click();
  await expect(form).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Local Research', exact: true })).toBeVisible();
  expect(created).toMatchObject({ name: 'local-research', ward: 'local-research', operating_instructions: { goal: 'Compare local venues.', workflow: 'Compare the sources and present the evidence.' } });
  await page.getByRole('button', { name: 'Agents', exact: true }).click();
  await expect(page.getByRole('list', { name: 'Configured agents' })).toContainText('Local Research');
});
