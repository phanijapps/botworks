import { test, expect, type Page } from './helpers';

// The chat surface loads /api/chat/messages on mount; every test stubs it.
async function mockChat(page: import('@playwright/test').Page, messages: unknown[] = []) {
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages, next_cursor: 0, truncated: false }) });
    }
    return route.fallback();
  });
}


// The Providers section is a live daemon view with CRUD: every test stubs
// the provider endpoints (route mocks) — no live daemon or keyring in the
// test run.

const configProvider = { name: 'ollama', type: 'openai-compatible', base_url: 'http://localhost:11434/v1', credential: 'none', credential_status: 'unset', origin: 'config', credential_configured: false };
const managedProvider = { name: 'zai', type: 'openai-compatible', base_url: 'https://api.z.ai/v1', api_key_env: 'ZAI_API_KEY', credential: 'env', credential_status: 'ready', origin: 'file', credential_configured: true };

async function mockProviderList(page: Page, providers: unknown[]) {
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers }) });
    }
    return route.fallback();
  });
}

async function openSettings(page: Page) {
  await mockChat(page);
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  // Appearance is the default section (workspace-themes); these specs are about Providers.
  await dialog.getByRole('button', { name: 'Providers', exact: true }).click();
  return dialog;
}

test('lists providers with origins, credential status, and no secret values', async ({ page }) => {
  await mockProviderList(page, [configProvider, managedProvider]);
  const dialog = await openSettings(page);
  const ollama = dialog.getByRole('article', { name: 'ollama' });
  const zai = dialog.getByRole('article', { name: 'zai' });
  await expect(ollama).toContainText('config.yaml');
  await expect(zai).toContainText('Managed');
  await expect(zai).toContainText('Credential set');
  await expect(zai.getByRole('button', { name: 'Edit zai' })).toBeVisible();
  await expect(ollama.getByRole('button', { name: 'Edit ollama' })).toHaveCount(0);
  await zai.getByRole('button', { name: 'View zai' }).click();
  await expect(dialog.getByRole('textbox', { name: 'Base URL' })).toHaveValue('https://api.z.ai/v1');
  await page.keyboard.press('Escape');
  await ollama.getByRole('button', { name: 'View ollama' }).click();
  const details = page.getByRole('dialog', { name: 'View ollama' });
  await expect(details.getByRole('button', { name: 'Delete', exact: true })).toHaveCount(0);
  for (const name of ['Provider name', 'Base URL']) {
    await expect(details.getByRole('textbox', { name })).not.toBeEditable();
  }
});

test('test connection lists discovered models', async ({ page }) => {
  await mockProviderList(page, [configProvider]);
  await page.route('**/api/providers/ollama/models', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ id: 'glm-5.3' }, { id: 'qwen:7b' }] }) }),
  );
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'View ollama' }).click();
  await dialog.getByRole('button', { name: 'Test connection' }).click();
  await expect(dialog.getByRole('heading', { name: /Connection OK — models \(2\)/ })).toBeVisible();
  await expect(dialog.getByText('glm-5.3')).toBeVisible();
});

test('test connection renders each typed failure with guidance', async ({ page }) => {
  const cases: Array<{ status: number; body: unknown; guidance: RegExp }> = [
    { status: 502, body: { code: 'provider_failure', message: 'dial refused', reason: 'unreachable' }, guidance: /Could not reach the provider/ },
    { status: 502, body: { code: 'provider_failure', message: 'answered 401', reason: 'unauthorized' }, guidance: /rejected the credential/ },
    { status: 502, body: { code: 'provider_failure', message: 'bad body', reason: 'malformed' }, guidance: /model list could not be read/ },
    { status: 502, body: { code: 'provider_failure', message: 'locked', reason: 'credential_unavailable' }, guidance: /OS keyring/ },
    { status: 404, body: { code: 'not_found', message: 'unknown provider' }, guidance: /no longer in the daemon/ },
  ];
  for (const testCase of cases) {
    await mockProviderList(page, [configProvider]);
    await page.route('**/api/providers/ollama/models', (route) =>
      route.fulfill({ status: testCase.status, contentType: 'application/json', body: JSON.stringify(testCase.body) }),
    );
    const dialog = await openSettings(page);
    await dialog.getByRole('button', { name: 'View ollama' }).click();
    await dialog.getByRole('button', { name: 'Test connection' }).click();
    await expect(dialog.getByRole('heading', { name: 'Connection failed' })).toBeVisible();
    await expect(dialog.getByText(testCase.guidance)).toBeVisible();
    await page.keyboard.press('Escape');
    await page.keyboard.press('Escape');
  }
});

test('add provider succeeds and refreshes the list', async ({ page }) => {
  let providers = [configProvider];
  // One live route: GET reflects the POST's reassignment.
  await page.route('**/api/providers', async (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers }) });
    }
    if (route.request().method() === 'POST') {
      const body = route.request().postDataJSON();
      providers = [...providers, { ...body, type: 'openai-compatible', credential: body.credential?.kind ?? 'none', credential_status: body.credential?.kind === 'keyring' ? 'ready' : 'unset', origin: 'file', credential_configured: body.credential?.kind === 'keyring' }];
      return route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify(providers[providers.length - 1]) });
    }
    return route.fallback();
  });
  await page.setViewportSize({ width: 960, height: 640 });
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Add provider' }).first().click();
  const form = dialog.getByRole('form', { name: 'Add provider' });
  await form.getByRole('textbox', { name: 'Provider name' }).fill('zai-prod');
  await form.getByRole('textbox', { name: 'Base URL' }).fill('https://api.z.ai/v1');
  await form.getByLabel('Store an API key in the OS keyring').check();
  await form.getByRole('textbox', { name: 'API key' }).fill('one-shot-key');
  const submit = form.getByRole('button', { name: 'Create provider' });
  await expect(submit).toBeInViewport({ ratio: 1 });
  await submit.click();
  await expect(dialog.getByRole('article', { name: 'zai-prod' })).toBeVisible();
  await expect(dialog.getByRole('article', { name: 'zai-prod' })).toContainText('Credential set');
  // The key value is never echoed back into the UI.
  await expect(dialog.getByText('one-shot-key')).toHaveCount(0);
});

test('duplicate create keeps the draft editable with guidance', async ({ page }) => {
  await mockProviderList(page, [configProvider]);
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'POST') {
      return route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ code: 'duplicate_name', message: 'name already exists' }) });
    }
    return route.fallback();
  });
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Add provider' }).first().click();
  const form = dialog.getByRole('form', { name: 'Add provider' });
  await form.getByRole('textbox', { name: 'Provider name' }).fill('ollama');
  await form.getByRole('textbox', { name: 'Base URL' }).fill('http://localhost:11434/v1');
  await dialog.getByRole('button', { name: 'Create provider' }).click();
  await expect(dialog.getByText(/already exists/)).toBeVisible();
  await expect(form.getByRole('textbox', { name: 'Provider name' })).toHaveValue('ollama');
});

test('keyring-unavailable create keeps the draft with guidance', async ({ page }) => {
  await mockProviderList(page, []);
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'POST') {
      return route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ code: 'keyring_unavailable', message: 'keyring down' }) });
    }
    return route.fallback();
  });
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Add provider' }).click();
  const form = dialog.getByRole('form', { name: 'Add provider' });
  await form.getByRole('textbox', { name: 'Provider name' }).fill('zai');
  await form.getByRole('textbox', { name: 'Base URL' }).fill('https://api.z.ai/v1');
  await dialog.getByRole('button', { name: 'Create provider' }).click();
  await expect(dialog.getByText(/keyring is unavailable/i)).toBeVisible();
  await expect(form.getByRole('textbox', { name: 'Provider name' })).toHaveValue('zai');
});

test('edit sends PATCH with explicit credential semantics and refreshes', async ({ page }) => {
  let providers = [managedProvider];
  let patchBody: unknown;
  // Live closure for the list so the edit's reassignment is visible.
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers }) });
    }
    return route.fallback();
  });
  await page.route('**/api/providers/zai', async (route) => {
    if (route.request().method() === 'PATCH') {
      patchBody = route.request().postDataJSON();
      providers = [{ ...managedProvider, base_url: 'https://api.z.ai/v2' }];
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(providers[0]) });
    }
    return route.fallback();
  });
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Edit zai', exact: true }).click();
  const form = dialog.getByRole('form', { name: 'Edit provider' });
  await form.getByRole('textbox', { name: 'Base URL' }).fill('https://api.z.ai/v2');
  // Credential radio stays on env with the existing name: the edit sends
  // the explicit credential object (same reference) plus the new URL.
  await dialog.getByRole('button', { name: 'Save changes' }).click();
  await expect(form).toHaveCount(0); // form closes on success
  await dialog.getByRole('button', { name: 'View zai' }).click();
  await expect(dialog.getByRole('textbox', { name: 'Base URL' })).toHaveValue('https://api.z.ai/v2');
  expect(patchBody).toEqual({ base_url: 'https://api.z.ai/v2', credential: { kind: 'env', env_name: 'ZAI_API_KEY' } });
});

test('delete requires confirmation naming the credential, then refreshes', async ({ page }) => {
  let providers = [managedProvider];
  // Live closure: the list route must see the delete's reassignment.
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers }) });
    }
    return route.fallback();
  });
  await page.route('**/api/providers/zai', async (route) => {
    if (route.request().method() === 'DELETE') {
      providers = [];
      return route.fulfill({ status: 204 });
    }
    return route.fallback();
  });
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'View zai' }).click();
  await page.getByRole('dialog', { name: 'View zai' }).getByRole('button', { name: 'Delete', exact: true }).click();
  const confirmation = page.getByRole('dialog', { name: 'Delete provider' });
  await expect(confirmation).toContainText('zai');
  await confirmation.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(dialog.getByText('No providers configured.')).toBeVisible();
});

test('daemon unreachable shows an explicit state, never fixture providers', async ({ page }) => {
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => route.abort());
  const dialog = await openSettings(page);
  await expect(dialog.getByText('Daemon unreachable.')).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Retry' })).toBeVisible();
  await expect(dialog.getByText('Local provider')).toHaveCount(0);
});

test('empty provider list explains how to start', async ({ page }) => {
  await mockProviderList(page, []);
  const dialog = await openSettings(page);
  await expect(dialog.getByText('No providers configured.')).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Add provider' })).toBeVisible();
});

test('reserved device names are blocked client-side with the rule named', async ({ page }) => {
  await mockProviderList(page, []);
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Add provider' }).click();
  const form = dialog.getByRole('form', { name: 'Add provider' });
  await form.getByRole('textbox', { name: 'Provider name' }).fill('con');
  await form.getByRole('textbox', { name: 'Base URL' }).fill('http://localhost:11434/v1');
  await form.getByRole('button', { name: 'Create provider' }).click();
  await expect(form.getByText(/reserved device name/i).first()).toBeVisible();
  await expect(form.getByRole('textbox', { name: 'Provider name' })).toHaveValue('con');
});

test('blank keyring key on create shows guidance next to the compact footer', async ({ page }) => {
  await page.setViewportSize({ width: 960, height: 640 });
  await mockProviderList(page, []);
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Add provider' }).click();
  const form = dialog.getByRole('form', { name: 'Add provider' });
  await form.getByRole('textbox', { name: 'Provider name' }).fill('zai');
  await form.getByRole('textbox', { name: 'Base URL' }).fill('https://api.z.ai/v1');
  await form.getByLabel('Store an API key in the OS keyring').check();
  await form.getByRole('button', { name: 'Create provider' }).click();
  await expect(form.getByRole('alert', { name: '' }).filter({ hasText: /Enter the API key to store/i })).toBeInViewport({ ratio: 1 });
});

test('keyring-unavailable create with a key entered keeps the draft', async ({ page }) => {
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers: [] }) });
    }
    if (route.request().method() === 'POST') {
      return route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ code: 'keyring_unavailable', message: 'keyring down' }) });
    }
    return route.fallback();
  });
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Add provider' }).click();
  const form = dialog.getByRole('form', { name: 'Add provider' });
  await form.getByRole('textbox', { name: 'Provider name' }).fill('zai');
  await form.getByRole('textbox', { name: 'Base URL' }).fill('https://api.z.ai/v1');
  await form.getByLabel('Store an API key in the OS keyring').check();
  await form.getByRole('textbox', { name: 'API key' }).fill('a-real-key');
  await form.getByRole('button', { name: 'Create provider' }).click();
  await expect(form.getByText(/keyring is unavailable/i)).toBeVisible();
  await expect(form.getByRole('textbox', { name: 'API key' })).toHaveValue('a-real-key');
});

test('create at capacity conflicts with typed guidance', async ({ page }) => {
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers: [] }) });
    }
    if (route.request().method() === 'POST') {
      return route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ code: 'provider_limit', message: 'list is full' }) });
    }
    return route.fallback();
  });
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Add provider' }).click();
  const form = dialog.getByRole('form', { name: 'Add provider' });
  await form.getByRole('textbox', { name: 'Provider name' }).fill('one-more');
  await form.getByRole('textbox', { name: 'Base URL' }).fill('http://x:1/v1');
  await form.getByRole('button', { name: 'Create provider' }).click();
  await expect(form.getByText(/provider list is full/i)).toBeVisible();
});

test('provider locality is explicit and resets when its endpoint changes', async ({ page }) => {
  let current = { ...managedProvider, locality: 'unknown' };
  const patches: Record<string, unknown>[] = [];
  await page.route('**/api/providers', (route) => route.fulfill({ json: { providers: [current] } }));
  await page.route('**/api/providers/zai', (route) => {
    if (route.request().method() !== 'PATCH') return route.fallback();
    const patch = route.request().postDataJSON() as Record<string, unknown>;
    patches.push(patch);
    current = { ...current, ...patch, locality: typeof patch.locality === 'string' ? patch.locality : patch.base_url ? 'unknown' : current.locality } as typeof current;
    return route.fulfill({ json: current });
  });
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Edit zai', exact: true }).click();
  let form = dialog.getByRole('form', { name: 'Edit provider' });
  await form.getByText('Advanced settings', { exact: true }).click();
  await form.getByLabel('Default model locality').selectOption('cloud');
  await form.getByRole('button', { name: 'Save changes' }).click();
  await expect(form).toHaveCount(0);
  expect(patches[0].locality).toBe('cloud');
  await dialog.getByRole('button', { name: 'Edit zai', exact: true }).click();
  form = dialog.getByRole('form', { name: 'Edit provider' });
  await form.getByRole('textbox', { name: 'Base URL' }).fill('http://localhost:11434/v1');
  await form.getByText('Advanced settings', { exact: true }).click();
  await expect(form.getByLabel('Default model locality')).toHaveValue('unknown');
  await form.getByRole('button', { name: 'Save changes' }).click();
  await expect(form).toHaveCount(0);
  expect(patches[1].locality).toBeUndefined();
  await dialog.getByRole('button', { name: 'View zai' }).click();
  await expect(dialog.getByRole('textbox', { name: 'Default model locality' })).toHaveValue('unknown');
});

test('provider cards filter and remain usable on a narrow viewport', async ({ page }) => {
  await mockProviderList(page, [configProvider, managedProvider]);
  await page.setViewportSize({ width: 390, height: 844 });
  await mockChat(page);
  await page.goto('/');
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await dialog.getByRole('button', { name: 'Providers', exact: true }).click();
  const search = dialog.getByRole('textbox', { name: 'Search providers' });
  await search.fill('zai');
  await expect(dialog.getByRole('article')).toHaveCount(1);
  await expect(dialog.getByRole('article', { name: 'zai' })).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Add provider' })).toBeInViewport();
  await dialog.getByRole('button', { name: 'Edit zai' }).click();
  await expect(dialog.getByRole('button', { name: 'Save changes' })).toBeInViewport({ ratio: 1 });
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog.getByRole('button', { name: 'Edit zai' })).toBeFocused();
});

test('a provider named constructor has working actions and isolated credential status', async ({ page }) => {
  await mockProviderList(page, [{ ...managedProvider, name: 'constructor' }]);
  await page.route('**/api/providers/constructor/models/refresh', route => route.fulfill({ json: { models: [{ id: 'model' }] } }));
  const dialog = await openSettings(page);
  const card = dialog.getByRole('article', { name: 'constructor' });
  await expect(card.getByRole('button', { name: 'Refresh models for constructor' })).toBeEnabled();
  await expect(card.getByRole('alert')).toHaveCount(0);
  await card.getByRole('button', { name: 'Refresh models for constructor' }).click();
  await expect(card.getByRole('status')).toHaveText('Connection OK · 1 model returned');
});

test('a refresh remains attributed after editing a different provider', async ({ page }) => {
  await mockProviderList(page, [configProvider, managedProvider]);
  let release!: () => void;
  const pending = new Promise<void>(resolve => { release = resolve; });
  await page.route('**/api/providers/ollama/models/refresh', async route => {
    await pending;
    await route.fulfill({ json: { models: [{ id: 'fresh' }] } });
  });
  await page.route('**/api/providers/zai', route => route.fulfill({ json: managedProvider }));
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Refresh models for ollama' }).click();
  await dialog.getByRole('button', { name: 'Edit zai' }).click();
  await dialog.getByRole('button', { name: 'Save changes' }).click();
  await expect(dialog.getByRole('form', { name: 'Edit provider' })).toHaveCount(0);
  release();
  await expect(dialog.getByRole('article', { name: 'ollama' }).getByRole('status')).toHaveText('Connection OK · 1 model returned');
  await expect(dialog.getByRole('article', { name: 'zai' }).getByRole('status')).toHaveCount(0);
});

test('the editor cannot be dismissed while a save is pending', async ({ page }) => {
  await mockProviderList(page, [managedProvider]);
  let release!: () => void;
  const pending = new Promise<void>(resolve => { release = resolve; });
  await page.route('**/api/providers/zai', async route => {
    await pending;
    await route.fulfill({ json: managedProvider });
  });
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Edit zai' }).click();
  const form = dialog.getByRole('form', { name: 'Edit provider' });
  await form.getByRole('button', { name: 'Save changes' }).click();
  await expect(form.getByRole('button', { name: 'Cancel' })).toBeDisabled();
  await page.keyboard.press('Escape');
  await expect(form).toBeVisible();
  release();
  await expect(form).toHaveCount(0);
  await expect(dialog.getByRole('button', { name: 'Edit zai' })).toBeFocused();
});

test('dirty editor asks before discarding and restores focus', async ({ page }) => {
  await mockProviderList(page, [managedProvider]);
  const dialog = await openSettings(page);
  const opener = dialog.getByRole('button', { name: 'Edit zai' });
  await opener.click();
  const editor = page.getByRole('dialog', { name: 'Edit provider' });
  await editor.getByRole('textbox', { name: 'Base URL' }).fill('https://api.z.ai/v2');
  await editor.getByRole('button', { name: 'Cancel' }).click();
  const confirm = page.getByRole('dialog', { name: 'Discard changes' });
  await expect(confirm).toBeVisible();
  await confirm.getByRole('button', { name: 'Keep editing' }).click();
  await expect(editor.getByRole('textbox', { name: 'Base URL' })).toHaveValue('https://api.z.ai/v2');
  await page.keyboard.press('Escape');
  await expect(confirm).toBeVisible();
  await confirm.getByRole('button', { name: 'Discard changes' }).click();
  await expect(editor).toHaveCount(0);
  await expect(opener).toBeFocused();
  await opener.click();
  await expect(editor.getByRole('textbox', { name: 'Base URL' })).toHaveValue('https://api.z.ai/v1');
  await page.keyboard.press('Escape');
  await expect(confirm).toHaveCount(0);
  await expect(editor).toHaveCount(0);
});

test('cached model details are searchable without testing the connection', async ({ page }) => {
  await mockProviderList(page, [managedProvider]);
  await page.route('**/api/models', route => route.fulfill({ json: { models: [
    { provider: 'zai', id: 'glm-chat', chat_capability: 'chat', effective_window: 128000, window_source: 'catalog' },
    { provider: 'zai', id: 'glm-other', chat_capability: 'unknown' },
    { provider: 'ollama', id: 'local-only', chat_capability: 'chat' },
  ] } }));
  let tests = 0;
  await page.route('**/api/providers/zai/models', route => { tests++; return route.fulfill({ json: { models: [] } }); });
  const dialog = await openSettings(page);
  await expect(dialog.getByRole('article', { name: 'zai' })).toContainText('1 chat · 1 unverified');
  await dialog.getByRole('button', { name: 'View zai' }).click();
  const details = page.getByRole('dialog', { name: 'View zai' });
  await expect(details.getByRole('heading', { name: 'Cached models (2)' })).toBeVisible();
  await details.getByRole('textbox', { name: 'Search models' }).fill('glm-chat');
  await expect(details.getByRole('listitem')).toHaveCount(1);
  await expect(details.getByRole('listitem')).toContainText('glm-chat');
  expect(tests).toBe(0);
});

test('an unconfirmed save unlocks the dialog and preserves the draft for review', async ({ page }) => {
  await mockProviderList(page, [managedProvider]);
  await page.route('**/api/providers/zai', route => route.fulfill({ status: 200, contentType: 'application/json', body: '{' }));
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Edit zai' }).click();
  const editor = page.getByRole('dialog', { name: 'Edit provider' });
  await editor.getByRole('textbox', { name: 'Base URL' }).fill('https://api.z.ai/v2');
  await editor.getByRole('button', { name: 'Save changes' }).click();
  await expect(editor.getByRole('alert')).toContainText('Could not confirm the save');
  await expect(editor.getByRole('textbox', { name: 'Base URL' })).toHaveValue('https://api.z.ai/v2');
  await expect(editor.getByRole('button', { name: 'Cancel' })).toBeEnabled();
  await expect(editor.getByRole('button', { name: 'Save changes' })).toBeDisabled();
  await editor.getByRole('button', { name: 'Cancel' }).click();
  await page.getByRole('dialog', { name: 'Discard changes' }).getByRole('button', { name: 'Discard changes' }).click();
  await expect(editor).toHaveCount(0);
});

test('save stays locked until the provider list has reconciled', async ({ page }) => {
  let provider = managedProvider;
  let edited = false;
  let release!: () => void;
  const pending = new Promise<void>(resolve => { release = resolve; });
  await page.route('**/api/providers', async route => {
    if (edited) await pending;
    return route.fulfill({ json: { providers: [provider] } });
  });
  await page.route('**/api/providers/zai', route => {
    provider = { ...managedProvider, base_url: 'https://api.z.ai/v2', api_key_env: 'NEW_KEY' };
    edited = true;
    return route.fulfill({ json: provider });
  });
  const dialog = await openSettings(page);
  await dialog.getByRole('button', { name: 'Edit zai' }).click();
  const editor = page.getByRole('dialog', { name: 'Edit provider' });
  await editor.getByRole('textbox', { name: 'Base URL' }).fill(provider.base_url + '2');
  await editor.getByRole('button', { name: 'Save changes' }).click();
  await expect.poll(() => edited).toBe(true);
  await expect(editor.getByRole('button', { name: 'Cancel' })).toBeDisabled();
  release();
  await expect(editor).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Edit zai' }).click();
  await expect(editor.getByRole('textbox', { name: 'Base URL' })).toHaveValue('https://api.z.ai/v2');
  await expect(editor.getByRole('textbox', { name: 'Variable name' })).toHaveValue('NEW_KEY');
});

test('ChatGPT sign-in opens a host authorization and renders the connection card', async ({ page }) => {
  await mockProviderList(page, [configProvider]);
  const existing = { id: 'acct-existing', provider: 'chatgpt-old', label: 'chatgpt-old', generation: 1, enabled: false, state: 'disconnected' };
  const connected = { id: 'acct-new', provider: 'chatgpt', label: 'chatgpt', generation: 1, enabled: true, state: 'connected' };
  let signedIn = false;
  await page.route('**/api/model-accounts/chatgpt', route => route.fulfill({json:{available:true,accounts: signedIn ? [existing,connected] : [existing]}}));
  await page.route('**/api/model-accounts/chatgpt/authorizations', route => {
    expect(route.request().postDataJSON()).toEqual({mode:'register',provider_name:'chatgpt'});
    return route.fulfill({status:202,json:{id:'auth-test',state:'waiting_for_browser',expires_at:new Date(Date.now()+120_000).toISOString()}});
  });
  await page.route('**/api/model-accounts/chatgpt/authorizations/auth-test', route => {
    signedIn=true;
    return route.fulfill({json:{id:'auth-test',state:'connected',expires_at:new Date(Date.now()+120_000).toISOString(),account:connected}});
  });
  await page.route('**/api/providers/chatgpt/models/refresh',route=>route.fulfill({json:{models:[{id:'gpt-test',display_name:'GPT Test'}]}}));
  const dialog=await openSettings(page);
  await expect(dialog.getByRole('article',{name:'chatgpt-old'})).toContainText('Signed out');
  await dialog.getByRole('button',{name:'Add provider',exact:true}).click();
  await page.getByRole('dialog',{name:'Add provider'}).getByRole('button',{name:'Continue with ChatGPT'}).click();
  const auth=page.getByRole('dialog',{name:'Continue with ChatGPT'});
  await auth.getByRole('button',{name:'Continue with ChatGPT'}).click();
  await expect(auth.getByText('Waiting for ChatGPT')).toBeVisible();
  await expect(dialog.getByRole('article',{name:'chatgpt',exact:true})).toContainText('Connected');
  await page.setViewportSize({width:390,height:844});
  await expect(dialog.getByRole('article',{name:'chatgpt',exact:true})).toBeVisible();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();
});

test('ChatGPT operator token unlocks account cards without sending it while typing', async ({ page }) => {
  await mockProviderList(page, [configProvider]);
  let calls=0;
  await page.route('**/api/model-accounts/chatgpt', route => {
    calls++;
    if(route.request().headers().authorization!=='Bearer operator-test')return route.fulfill({status:401,json:{code:'unauthorized',message:'Operator token required'}});
    return route.fulfill({json:{available:true,accounts:[{id:'acct-operator',provider:'chatgpt',label:'chatgpt',generation:1,enabled:false,state:'disabled'}]}});
  });
  const dialog=await openSettings(page);
  const token=dialog.getByLabel('Operator token');
  await expect(token).toBeVisible();
  const before=calls;
  await token.fill('operator-test');
  expect(calls).toBe(before);
  await dialog.getByRole('button',{name:'Unlock account management'}).click();
  await expect(dialog.getByRole('article',{name:'chatgpt',exact:true})).toContainText('Disabled');
});
