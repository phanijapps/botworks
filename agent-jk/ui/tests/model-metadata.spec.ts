import { test, expect, type Page } from './helpers';

// The model-metadata snapshot in Settings (Providers): its provenance, the
// one explicit refresh — a click, never automatic — every typed outcome,
// no control when the refresh is disabled, and each model's window label
// naming its source. Route-mocked; no daemon, no catalog server.

const provider = {
  name: 'zai',
  type: 'openai-compatible',
  base_url: 'https://api.z.ai/api/coding/paas/v4',
  credential: 'none',
  credential_status: 'unset',
  origin: 'config',
  catalog: 'zai-coding-plan',
};

const bundled = {
  source: 'https://models.dev/api.json?token=SECRET',
  fetched_at: '2026-12-07T16:40:18Z',
  sha256: 'ab'.repeat(32),
  vendors: 328,
  models: 9915,
  origin: 'bundled',
  refresh_enabled: true,
};

const refreshed = {
  ...bundled,
  source: 'https://mirror.example/api.json',
  fetched_at: '2026-12-20T10:00:00Z',
  last_checked_at: '2026-12-21T10:00:00Z',
  etag: '"v2"',
  origin: 'refreshed',
};

const labelled = [
  { id: 'glm-5.3', effective_window: 1000000, window_source: 'catalog', output_limit: 131072, metadata_scope: 'bound', tools: 'supported', reasoning: true, accepted_efforts: ['low', 'high', 'max'] },
  { id: 'glm-5.3:cloud', effective_window: 1048576, window_source: 'ollama', context_window: 1048576 },
  { id: 'some-vendor/glm-5.3:latest', effective_window: 131072, window_source: 'catalog-min', metadata_scope: 'cross', output_limit: 16384 },
  { id: 'qwen3:32b', effective_window: 40960, window_source: 'file' },
  { id: 'llama3.1:8b', effective_window: 131072, window_source: 'table' },
  { id: 'mystery', effective_window: 128000, window_source: 'fallback' },
];

type RefreshAnswer = { status: number; body: unknown };

async function mockDaemon(page: Page, opts: { status?: unknown; refresh?: RefreshAnswer; patches?: unknown[] } = {}) {
  let status: unknown = opts.status ?? bundled;
  const counts = { refresh: 0, catalogReads: 0 };
  // Registered first: the last matching route wins in Playwright, so the
  // specific routes below must come after this catch-all.
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => route.fulfill({ status: 200, contentType: 'application/json', body: '{}' }));
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [], next_cursor: 0, truncated: false }) });
    return route.fallback();
  });
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers: [provider] }) });
    return route.fallback();
  });
  await page.route('**/api/models', (route) => {
    counts.catalogReads++;
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [], refreshed_at: {}, catalog: status }) });
  });
  await page.route('**/api/models/catalog/refresh', (route) => {
    counts.refresh++;
    const answer = opts.refresh ?? { status: 200, body: refreshed };
    if (answer.status === 200) status = answer.body;
    return route.fulfill({ status: answer.status, contentType: 'application/json', body: JSON.stringify(answer.body) });
  });
  await page.route('**/api/providers/zai/models', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: labelled }) }),
  );
  await page.route('**/api/providers/zai', (route) => {
    if (route.request().method() === 'PATCH') {
      opts.patches?.push(route.request().postDataJSON());
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(provider) });
    }
    return route.fallback();
  });
  return counts;
}

async function openProviders(page: Page) {
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await dialog.getByRole('button', { name: 'Providers', exact: true }).click();
  await dialog.locator('.metadata-disclosure summary').click();
  return dialog;
}

test('snapshot provenance is shown — counts, fetch date, origin — scheme, host and path only, never the query', async ({ page }) => {
  await mockDaemon(page);
  const dialog = await openProviders(page);
  const block = dialog.getByRole('region', { name: 'Model metadata' });
  await expect(block).toContainText('9,915 models from 328 vendors');
  await expect(block).toContainText('fetched Dec 7, 2026');
  await expect(block).toContainText('bundled with this version');
  await expect(block).not.toContainText('stale');
  await expect(block).toContainText('https://models.dev/api.json');
  await expect(block).not.toContainText('SECRET');
  await expect(block).not.toContainText('token=');
});

test('a stale snapshot is marked, measured from its last check', async ({ page }) => {
  const fortyDaysAgo = new Date(Date.now() - 40 * 86_400_000).toISOString();
  await mockDaemon(page, { status: { ...refreshed, last_checked_at: fortyDaysAgo } });
  const dialog = await openProviders(page);
  const block = dialog.getByRole('region', { name: 'Model metadata' });
  await expect(block.getByText('stale', { exact: true })).toBeVisible();
  await expect(block).toContainText('last checked');
  await expect(block).toContainText('refreshed');
});

test('refresh is a click, never automatic: opening, idling and a connection test request nothing; the button requests exactly once', async ({ page }) => {
  const counts = await mockDaemon(page);
  const dialog = await openProviders(page);
  await expect(dialog.getByRole('region', { name: 'Model metadata' })).toBeVisible();
  await page.waitForTimeout(600);
  expect(counts.refresh).toBe(0);
  await dialog.getByRole('button', { name: 'View zai' }).click();
  await dialog.getByRole('button', { name: 'Test connection' }).click();
  await expect(dialog.getByRole('heading', { name: /Connection OK/ })).toBeVisible();
  expect(counts.refresh).toBe(0);
  await page.keyboard.press('Escape');
  await dialog.getByRole('button', { name: 'Refresh catalog' }).click();
  await expect(dialog.getByRole('region', { name: 'Model metadata' })).toContainText('Catalog current'); // the mock's last check is later than its fetch
  await expect(dialog.getByRole('region', { name: 'Model metadata' })).toContainText('https://mirror.example/api.json');
  await expect(dialog.getByRole('region', { name: 'Model metadata' })).toContainText('refreshed');
  expect(counts.refresh).toBe(1);
});

const failures = [
  { name: 'unreachable', status: 502, body: { code: 'catalog_unreachable', message: 'the catalog could not be reached' }, text: 'could not be reached' },
  { name: 'refused', status: 502, body: { code: 'catalog_invalid', message: 'the catalog answered with a redirect (302), which is not followed' }, text: 'redirect' },
  { name: 'disabled', status: 404, body: { code: 'not_found', message: 'no model catalog URL is configured' }, text: 'nothing to refresh' },
];
for (const c of failures) {
  test(`a ${c.name} refresh has its outcome line and leaves the snapshot as it was${c.name === 'disabled' ? ' @scenario:models.catalog-refresh' : ''}`, async ({ page }) => {
    await mockDaemon(page, { refresh: c });
    const dialog = await openProviders(page);
    await dialog.getByRole('button', { name: 'Refresh catalog' }).click();
    const block = dialog.getByRole('region', { name: 'Model metadata' });
    await expect(block.getByRole('alert')).toContainText(c.text);
    await expect(block).toContainText('bundled with this version');
    await expect(block).toContainText('https://models.dev/api.json');
  });
}

test('no refresh control when no catalog URL is configured; nothing is ever requested', async ({ page }) => {
  const counts = await mockDaemon(page, { status: { ...bundled, refresh_enabled: false } });
  const dialog = await openProviders(page);
  const block = dialog.getByRole('region', { name: 'Model metadata' });
  await expect(block).toContainText('Refresh is off');
  await expect(dialog.getByRole('button', { name: 'Refresh catalog' })).toHaveCount(0);
  await page.waitForTimeout(400);
  expect(counts.refresh).toBe(0);
});

test('each listed model carries its window with its source — and the conservative one says so', async ({ page }) => {
  await mockDaemon(page);
  const dialog = await openProviders(page);
  await dialog.getByRole('button', { name: 'View zai' }).click();
  await dialog.getByRole('button', { name: 'Test connection' }).click();
  const list = dialog.getByRole('heading', { name: /Connection OK/ }).locator('..');
  await expect(list.locator('li')).toHaveCount(6);
  await expect(list).toContainText('1M · models.dev · max output 131.1k');
  await expect(list).toContainText('1M · reported by Ollama');
  await expect(list).toContainText('131.1k · the smallest the catalog publishes — pin it in model_limits.yaml if it is too low · max output 16.4k');
  await expect(list).toContainText('41k · your model_limits.yaml');
  await expect(list).toContainText('131.1k · limits table');
  await expect(list).toContainText('128k · 128k fallback');
  await expect(list).not.toContainText('32k');
});

test('the catalog vendor is visible on the provider and editable on a managed one; an edit sends only a change', async ({ page }) => {
  const patches: unknown[] = [];
  await mockDaemon(page, { patches });
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers: [{ ...provider, origin: 'file' }] }) });
    return route.fallback();
  });
  const dialog = await openProviders(page);
  await dialog.getByRole('button', { name: 'View zai' }).click();
  await expect(dialog.getByRole('textbox', { name: 'Catalog vendor' })).toHaveValue('zai-coding-plan');
  await page.keyboard.press('Escape');
  await dialog.getByRole('button', { name: 'Edit zai', exact: true }).click();
  const form = dialog.getByRole('form', { name: 'Edit provider' });
  await form.getByText('Advanced settings', { exact: true }).click();
  const field = form.getByRole('textbox', { name: 'Catalog vendor' });
  await expect(field).toHaveValue('zai-coding-plan');
  await field.fill('zai');
  await form.getByRole('button', { name: 'Save changes' }).click();
  await expect.poll(() => patches.length).toBe(1);
  const patch = patches[0] as Record<string, unknown>;
  expect(patch.catalog).toBe('zai');
  expect(patch).not.toHaveProperty('locality');
  expect(patch).not.toHaveProperty('base_url');
});

test('a freshly fetched snapshot reads "fetched"; a not-modified one carries the daemon\'s note', async ({ page }) => {
  // 200: last check == fetch time → "Catalog fetched".
  const fresh = { ...bundled, source: 'https://mirror.example/api.json', fetched_at: '2026-12-20T10:00:00Z', last_checked_at: '2026-12-20T10:00:00Z', origin: 'refreshed' };
  await mockDaemon(page, { refresh: { status: 200, body: fresh } });
  let dialog = await openProviders(page);
  await dialog.getByRole('button', { name: 'Refresh catalog' }).click();
  await expect(dialog.getByRole('status').filter({ hasText: 'Catalog fetched' })).toBeVisible();
  // A not-modified answer: the daemon's note is the outcome line.
  const noted = { ...refreshed, note: 'not modified — the catalog still serves the fetched snapshot' };
  await mockDaemon(page, { refresh: { status: 200, body: noted } });
  dialog = await openProviders(page);
  await dialog.getByRole('button', { name: 'Refresh catalog' }).click();
  await expect(dialog.getByRole('status').filter({ hasText: 'not modified' })).toBeVisible();
});

test('the live region is the outcome line, not the block with the button in it', async ({ page }) => {
  await mockDaemon(page);
  const dialog = await openProviders(page);
  const block = dialog.getByRole('region', { name: 'Model metadata' });
  await expect(block).toBeVisible();
  await expect(block.getByRole('status')).toHaveCount(0); // nothing to announce until an outcome exists
  await block.getByRole('button', { name: 'Refresh catalog' }).click();
  await expect(block.getByRole('status')).toHaveCount(1);
});

test('a broken pin is said, not shown as a snapshot of nothing', async ({ page }) => {
  await mockDaemon(page, { status: { source: 'none', fetched_at: '0001-01-01T00:00:00Z', vendors: 0, models: 0, origin: 'none', refresh_enabled: false } });
  const dialog = await openProviders(page);
  const block = dialog.getByRole('region', { name: 'Model metadata' });
  await expect(block).toContainText('could not load a model-metadata snapshot');
  await expect(block).not.toContainText('0 models from 0 vendors');
  await expect(block).not.toContainText('bundled with this version');
});

test('create omits an empty catalog vendor; an edit that clears it sends ""', async ({ page }) => {
  const posts: unknown[] = [];
  const patches: unknown[] = [];
  await mockDaemon(page, { patches });
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'POST') {
      posts.push(route.request().postDataJSON());
      return route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ ...provider, origin: 'file' }) });
    }
    if (route.request().method() === 'GET') return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers: [{ ...provider, origin: 'file' }] }) });
    return route.fallback();
  });
  const dialog = await openProviders(page);
  await dialog.getByRole('button', { name: 'Add provider' }).click();
  let form = dialog.getByRole('form', { name: 'Add provider' });
  await form.getByRole('textbox', { name: 'Provider name' }).fill('newone');
  await form.getByRole('textbox', { name: /Base URL/ }).fill('http://localhost:11434/v1');
  await form.getByRole('button', { name: 'Create provider' }).click();
  await expect.poll(() => posts.length).toBe(1);
  expect(posts[0]).not.toHaveProperty('catalog');
  await dialog.getByRole('button', { name: 'Edit zai', exact: true }).click();
  form = dialog.getByRole('form', { name: 'Edit provider' });
  await form.getByText('Advanced settings', { exact: true }).click();
  await form.getByRole('textbox', { name: 'Catalog vendor' }).fill('');
  await form.getByRole('button', { name: 'Save changes' }).click();
  await expect.poll(() => patches.length).toBeGreaterThanOrEqual(1);
  expect((patches[patches.length - 1] as Record<string, unknown>).catalog).toBe('');
});
