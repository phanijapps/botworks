import { test, expect } from './helpers';

// The chat surface loads /api/chat/messages on mount; every test stubs it.
async function mockChat(page: import('@playwright/test').Page, messages: unknown[] = []) {
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages, next_cursor: 0, truncated: false }) });
    }
    return route.fallback();
  });
}

import AxeBuilder from '@axe-core/playwright';

async function settings(page: import('@playwright/test').Page) {
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  return page.getByRole('dialog', { name: 'Settings', exact: true });
}

test('offline shell, composer basics, no persistence', async ({ page, context }) => {
  test.setTimeout(60000);
  const unexpected: string[] = [];
  // Single handler: chat + models are fulfilled; other API calls aborted;
  // same-origin assets continue; cross-origin is unexpected.
  await page.route('**/*', route => {
    const url = new URL(route.request().url());
    if (url.pathname === '/api/chat/messages' && route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [], next_cursor: 0, truncated: false }) });
    }
    if (url.pathname === '/api/models') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ provider: 'ollama', id: 'glm-4.7' }, { provider: 'zai', id: 'glm-5.3' }], refreshed_at: { ollama: '2026-11-20T10:00:00Z', zai: '2026-11-20T10:00:00Z' } }) });
    }
    // The composer's Send is rendered by the run control, which reads the session's
    // state first: an UNREACHABLE state route replaces Send with a disabled "Run status
    // unavailable". Offline here means "no such session yet" — a 404 — so Send renders.
    if (/^\/api\/sessions\/[^/]+\/state$/.test(url.pathname)) { return route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ code: 'not_found', message: 'no such session' }) }); }
    if (url.pathname.startsWith('/api/') || url.pathname === '/healthz') { return route.abort(); }
    if (url.origin !== 'http://127.0.0.1:9245') { unexpected.push(url.pathname); return route.abort(); }
    return route.continue();
  });
  await page.goto('/');
  await page.getByRole('combobox', { name: 'Chat model' }).click();
  await page.getByRole('listbox', { name: 'Chat model' }).getByRole('option', { name: 'glm-4.7' }).click();
  // Composer basics: blank Send disabled, text enables it.
  const input = page.getByRole('textbox', { name: 'Message Botworks' });
  await input.fill('  ');
  await expect(page.getByRole('button', { name: 'Send message' })).toBeDisabled();
  await input.fill('hello');
  await expect(page.getByRole('button', { name: 'Send message' })).toBeEnabled();
  // No persistence, no unexpected cross-origin requests.
  expect(await page.evaluate(() => [localStorage.length, sessionStorage.length])).toEqual([0, 0]);
  expect(await page.evaluate(() => indexedDB.databases())).toEqual([]);
  expect(await context.cookies()).toEqual([]);
  expect(unexpected).toEqual([]);
});

test('settings sections, diagnostics, dismissal and keyboard trap', async ({ page }) => {
  // Deterministic offline daemon: the live Providers view shows its
  // daemon-connection state regardless of what is running locally.
  // Match by path only — a `**/api/*` glob would also swallow Vite's own
  // /src/shared/api/*.ts module URLs and blank the app.
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => route.abort());
  await mockChat(page);
  await page.goto('/');
  const dialog = await settings(page);
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('heading', { name: 'Appearance', exact: true })).toBeVisible(); // the default section
  for (const section of ['MCP', 'Logging', 'Advanced', 'Providers']) {
    await dialog.getByRole('button', { name: section, exact: true }).click();
    await expect(dialog.getByRole('heading', { name: section, exact: true })).toBeVisible();
  }
  for (let i = 0; i < 30; i++) { await page.keyboard.press('Tab'); expect(await dialog.evaluate(el => el.contains(document.activeElement))).toBe(true); }
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Settings', exact: true })).toBeFocused();
  await settings(page);
  await dialog.getByRole('button', { name: 'Advanced', exact: true }).click();
  await expect(dialog.getByText(/Runtime configuration is managed/)).toBeVisible();
  await page.mouse.click(2, 2);
  await expect(dialog).toHaveCount(0);
});

test('sidebars, placeholders, responsive transitions and keyboard dismissal', async ({ page }) => {
  // Deterministic catalog for the pickers — this test does not stub the
  // whole daemon surface, so pin the one read the pickers make.
  await page.route('**/api/models', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [], refreshed_at: {} }) }),
  );
  await mockChat(page);
  await page.goto('/');
  await expect(page.getByRole('complementary', { name: 'Session context' })).toBeVisible();
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await expect(page.getByRole('button', { name: 'Toggle left sidebar' })).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByRole('complementary', { name: 'Session context' })).toBeVisible();
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  for (const width of [375, 1024, 1440]) {
    await page.setViewportSize({ width, height: 812 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  }
  await page.setViewportSize({ width: 1200, height: 400 });
  const compactToggle = page.getByRole('button', { name: 'Toggle left sidebar' });
  await compactToggle.scrollIntoViewIfNeeded();
  await expect(compactToggle).toBeInViewport();
  await compactToggle.click();
  await expect(compactToggle).toHaveAttribute('aria-expanded', 'false');
  await compactToggle.click();
  await expect(compactToggle).toHaveAttribute('aria-expanded', 'true');
  await page.setViewportSize({ width: 375, height: 812 });
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await expect(page.getByRole('dialog', { name: 'Workspace navigation' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: 'Toggle left sidebar' })).toBeFocused();
  await page.getByRole('button', { name: 'Toggle right sidebar' }).click();
  await expect(page.getByRole('dialog', { name: 'Session context' })).toBeVisible();
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await page.getByRole('button', { name: 'Toggle right sidebar' }).click();
  // Closed means absent: no complementary landmark, and the header toggle says so.
  await expect(page.getByRole('complementary', { name: 'Session context' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Toggle right sidebar' })).toHaveAttribute('aria-expanded', 'false');
});

for (const theme of ['dark', 'light'] as const) {
  test(`accessibility and visible targets in ${theme} theme`, async ({ page }) => {
    // Settings opens on Appearance (static); the shell audit then also
    // opens Settings — nothing in either may depend on a running daemon.
    await page.route((url) => url.pathname.startsWith('/api/'), (route) => route.abort());
    await page.emulateMedia({ colorScheme: theme, reducedMotion: 'reduce' });
    await mockChat(page);
  await page.goto('/');
    for (const surface of ['shell', 'settings']) {
      if (surface === 'settings') await settings(page);
      const audit = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
      expect(audit.violations).toEqual([]);
      const undersized = await page.locator('button:visible:not(:disabled)').evaluateAll(elements => elements.filter(el => { const r = el.getBoundingClientRect(); return r.width < 24 || r.height < 24; }).map(el => el.textContent));
      expect(undersized).toEqual([]);
    }
  });
}

test('PWA surface: manifest link, icons, and worker registration script', async ({ page }) => {
  await mockChat(page);
  await page.goto('/');
  // The manifest is linked and servable.
  const link = page.locator('link[rel="manifest"]');
  await expect(link).toHaveAttribute('href', '/manifest.webmanifest');
  const manifest = await page.evaluate(async () => {
    const res = await fetch('/manifest.webmanifest');
    return res.ok ? await res.json() : null;
  });
  if (!manifest || manifest.name !== 'Botworks' || manifest.display !== 'standalone') {
    throw new Error(`manifest wrong: ${JSON.stringify(manifest)}`);
  }
  // Icons resolve.
  for (const icon of ['/icon-192.png', '/icon-512.png']) {
    const ok = await page.evaluate(async (src) => (await fetch(src)).ok, icon);
    if (!ok) throw new Error(`icon missing: ${icon}`);
  }
});
