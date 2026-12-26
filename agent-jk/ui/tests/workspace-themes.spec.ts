import { test, expect, type Locator, type Page } from './helpers';
import AxeBuilder from '@axe-core/playwright';
import { resolved, THEMES, type Scheme, type ThemeId } from '../src/shared/styles/themes.ts';

// workspace-themes: the registry drives every colour, Appearance selects a
// theme by pointer and keyboard, the scheme follows the system until
// overridden, and every theme × scheme passes axe on the shell + Settings.

async function mockChat(page: Page) {
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [], next_cursor: 0, truncated: false }) });
    return route.fallback();
  });
  await page.route((url) => url.pathname === '/api/models', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [], refreshed_at: {} }) }));
}

/** A colour as the browser actually renders it (any CSS syntax → sRGB bytes via a 1×1 canvas), so computed values in oklch/oklab/rgb syntax compare equal. */
async function rendered(page: Page, colour: string): Promise<string> {
  return page.evaluate((c) => {
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = 1;
    const ctx = canvas.getContext('2d')!;
    ctx.fillStyle = c;
    ctx.fillRect(0, 0, 1, 1);
    const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data;
    return `${r},${g},${b}`;
  }, colour);
}
/** A computed colour as rendered, polled (buttons transition their background over 120 ms). */
async function expectColour(page: Page, selector: string, colour: string, prop: 'backgroundColor' | 'color' | 'borderTopColor' = 'backgroundColor') {
  await expect.poll(() => page.locator(selector).first().evaluate((el, p) => getComputedStyle(el)[p], prop).then((c) => rendered(page, c))).toBe(await rendered(page, colour));
}

const NOW = '2026-11-24T10:00:00Z';
/** A populated research session: a transcript with a user bubble, an answer
 *  card, a link and badges; the Work tab with delegations and ward lines. */
async function mockResearch(page: Page) {
  await page.route((url) => url.pathname.startsWith('/api/'), (r) => r.fulfill({ status: 200, contentType: 'application/json', body: '{}' }));
  await page.route('**/api/wards', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ vault_root: '/v', wards: [{ name: 'stock-analysis', archetype: 'research', lint_status: 'clean', finding_count: 0, canonical_title: 'Stock Analysis', description: 'Equity research.' }] }) }));
  await page.route((url) => url.pathname === '/api/sessions', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ sessions: [
    { id: 'default', type: 'chat', status: 'completed', updated_at: NOW },
    { id: 'r-stock', type: 'research', status: 'running', ward: 'stock-analysis', updated_at: NOW, run: 'running' },
  ], truncated: false }) }));
  await page.route((url) => url.pathname === '/api/chat/messages', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [
    { id: 'u1', seq: 1, role: 'user', content: 'AMD vs NVIDIA?', created_at: NOW },
    { id: 'a1', seq: 2, role: 'assistant', content: 'Pulling the filings first.', tool_calls: JSON.stringify([{ id: 'c1', function: { name: 'ward_use', arguments: JSON.stringify({ name: 'stock-analysis' }) } }]), created_at: NOW },
    { id: 't1', seq: 3, role: 'tool', tool_name: 'ward_use', tool_call_id: 'c1', content: 'ACTIVE WARD: stock-analysis', created_at: NOW },
    { id: 'a2', seq: 4, role: 'assistant', content: 'NVIDIA holds [90–98% of share](https://example.com).', created_at: NOW },
  ], next_cursor: 4, truncated: false }) }));
  await page.route((url) => /^\/api\/sessions\/[^/]+\/state$/.test(url.pathname), (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ session: { id: 'r-stock', type: 'research', status: 'running', ward: 'stock-analysis', updated_at: NOW }, executions: [], intent_analysis: { status: 'analyzed', primary_intent: 'comparative-research', complexity: 'M', approach: 'graph', step_budget: 8, ward_name: 'stock-analysis', recommended_skills: ['pdf'] } }) }));
  await page.route((url) => url.pathname === '/api/sessions/r-stock/events', (r) => r.fulfill({ status: 200, contentType: 'text/event-stream', body: [
    'event: ward_entered\ndata: ' + JSON.stringify({ id: 'w1', kind: 'ward_entered', text: '📁 entered stock-analysis', ward: { name: 'stock-analysis', action: 'use_existing' } }),
    'event: delegation_started\ndata: ' + JSON.stringify({ id: 'd1', kind: 'delegation_started', text: 'research-agent', delegation: { child_agent: 'research-agent', task: 'market share estimates', execution_id: 'x1' } }),
    'event: delegation_completed\ndata: ' + JSON.stringify({ id: 'd2', kind: 'delegation_completed', text: 'done', delegation: { child_agent: 'builder-agent', task: 'charts', execution_id: 'x2', status: 'failed' } }),
  ].join('\n\n') + '\n\n' }));
}
async function openResearch(page: Page) {
  await page.getByRole('navigation', { name: 'Workspace navigation' }).locator('.ward-row', { hasText: 'stock-analysis' }).click();
  await expect(page.getByRole('complementary', { name: 'Session context' })).toBeVisible();
}

async function openAppearance(page: Page) {
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await expect(dialog.getByRole('heading', { name: 'Appearance', exact: true })).toBeVisible();
  return dialog;
}
const themeLabel = (id: ThemeId) => THEMES.find((t) => t.id === id)!.label;
const themeRadio = (dialog: Locator, id: ThemeId) => dialog.getByRole('radio', { name: new RegExp(themeLabel(id)) });

test('Graphite is today: the registry reproduces the shell\'s colours in both schemes and pins them to the DOM', async ({ page }) => {
  await mockResearch(page); // hermetic: wards, sessions, transcript, state, events (never the daemon)
  await page.emulateMedia({ colorScheme: 'light' });
  await page.goto('/');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'graphite');
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'light');
  const light = resolved('graphite', 'light');
  await expectColour(page, 'body', light['--ds-color-background']);
  await expectColour(page, 'body', light['--ds-color-text'], 'color');
  await expectColour(page, '.icon.ward', light['--ds-color-success'], 'color');
  await expectColour(page, '.composer', light['--ds-color-border-strong'], 'borderTopColor'); // input boundaries
  await expectColour(page, 'button.send', light['--ds-color-primary']); // the filled emphasis
  expect(await page.locator('meta[name="theme-color"]').getAttribute('content')).toBe(light['--ds-color-background']);
  // Dark follows the system until overridden.
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
  const dark = resolved('graphite', 'dark');
  await expectColour(page, 'body', dark['--ds-color-background']);
  await expectColour(page, 'body', dark['--ds-color-text'], 'color');
  await expectColour(page, '.composer', dark['--ds-color-border-strong'], 'borderTopColor');
  await expectColour(page, 'button.send', dark['--ds-color-primary']);
});

test('selecting a theme re-colours every surface from the registry and no element keeps the previous theme\'s colours', async ({ page }) => {
  await mockResearch(page);
  await page.emulateMedia({ colorScheme: 'light' });
  await page.goto('/');
  await openResearch(page);
  // Graphite's achromatic sidebar and hover greys are its signature; a
  // tinted theme cannot render them, so after the switch none may remain.
  const tracer = async (colour: string) => page.evaluate((c) => {
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = 1;
    const ctx = canvas.getContext('2d')!;
    ctx.fillStyle = c; ctx.fillRect(0, 0, 1, 1);
    const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data;
    canvas.remove();
    return [...document.querySelectorAll('*')].filter((el) => {
      if (el.closest('[aria-hidden="true"]')) return false; // the picker's swatches preview other themes on purpose
      const bg = getComputedStyle(el).backgroundColor;
      if (bg === 'rgba(0, 0, 0, 0)') return false;
      ctx.fillStyle = bg; ctx.fillRect(0, 0, 1, 1);
      const d = ctx.getImageData(0, 0, 1, 1).data;
      return d[0] === r && d[1] === g && d[2] === b;
    }).length;
  }, colour);
  const graphiteLight = resolved('graphite', 'light');
  const tracers = [graphiteLight['--ds-color-sidebar'], graphiteLight['--ds-color-hover']];
  for (const c of tracers) expect(await tracer(c)).toBeGreaterThan(0);
  const dialog = await openAppearance(page);
  await themeRadio(dialog, 'violet').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'violet');
  await expect(dialog.getByRole('radio', { name: /Violet/ })).toHaveAttribute('aria-checked', 'true');
  await page.waitForTimeout(250); // button background transitions (120 ms) settle
  await expect(dialog.getByRole('radio', { name: /Graphite/ })).toHaveAttribute('aria-checked', 'false');
  const violet = resolved('violet', 'light');
  await expectColour(page, 'body', violet['--ds-color-background']);
  await expectColour(page, 'nav.sidebar', violet['--ds-color-sidebar']);
  await expectColour(page, 'button.send', violet['--ds-color-accent']);
  await expectColour(page, 'nav.sidebar .icon.ward', violet['--ds-color-success'], 'color');
  for (const c of tracers) expect(await tracer(c)).toBe(0);
  // The dark variant of the same theme, then back to Graphite: the registry drives both.
  await dialog.getByRole('radio', { name: 'Dark', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
  await expectColour(page, 'body', resolved('violet', 'dark')['--ds-color-background']);
  await expectColour(page, 'button.send', resolved('violet', 'dark')['--ds-color-accent']);
  await themeRadio(dialog, 'graphite').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'graphite');
  await expectColour(page, 'body', resolved('graphite', 'dark')['--ds-color-background']);
});

test('the pickers are APG radio groups: arrows wrap, Home/End jump, selection follows focus, the scheme group is horizontal', async ({ page }) => {
  await mockChat(page);
  await page.goto('/');
  const dialog = await openAppearance(page);
  const graphite = dialog.getByRole('radio', { name: /Graphite/ });
  await graphite.focus();
  await expect(graphite).toBeFocused();
  await expect(graphite).toHaveAttribute('tabindex', '0');
  await expect(dialog.getByRole('radio', { name: /Violet/ })).toHaveAttribute('tabindex', '-1');
  await page.keyboard.press('ArrowDown');
  await expect(dialog.getByRole('radio', { name: /Violet/ })).toBeFocused();
  await expect(dialog.getByRole('radio', { name: /Violet/ })).toHaveAttribute('aria-checked', 'true');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'violet');
  await page.keyboard.press('End');
  await expect(dialog.getByRole('radio', { name: /High Contrast/ })).toBeFocused();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'high-contrast');
  await page.keyboard.press('ArrowDown'); // wraps
  await expect(graphite).toBeFocused();
  await page.keyboard.press('ArrowUp'); // wraps back
  await expect(dialog.getByRole('radio', { name: /High Contrast/ })).toBeFocused();
  await page.keyboard.press('Home');
  await expect(graphite).toBeFocused();
  // The cards form a grid: ←/→ move too, wrapping.
  await page.keyboard.press('ArrowRight');
  await expect(dialog.getByRole('radio', { name: /Violet/ })).toBeFocused();
  await page.keyboard.press('ArrowLeft');
  await expect(graphite).toBeFocused();
  await page.keyboard.press('ArrowLeft'); // wraps to the last card
  await expect(dialog.getByRole('radio', { name: /High Contrast/ })).toBeFocused();
  // One Tab stop per group: Tab leaves the theme group.
  await page.keyboard.press('Tab');
  await expect(dialog.getByRole('radio', { name: /Graphite/ })).not.toBeFocused();
  // The scheme group: horizontal arrows; the roving tabindex moves with the choice.
  const system = dialog.getByRole('radio', { name: 'System', exact: true });
  await system.focus();
  await page.keyboard.press('ArrowRight');
  await expect(dialog.getByRole('radio', { name: 'Light', exact: true })).toBeFocused();
  await expect(dialog.getByRole('radio', { name: 'Light', exact: true })).toHaveAttribute('aria-checked', 'true');
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'light');
  await page.keyboard.press('ArrowLeft');
  await expect(system).toBeFocused();
  await expect(system).toHaveAttribute('aria-checked', 'true');
});

test('System follows the OS live; Light or Dark stays fixed; the header toggle makes the choice explicit; Reset restores the defaults', async ({ page }) => {
  await mockChat(page);
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/');
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'light'); // still System: follows
  const dialog = await openAppearance(page);
  await dialog.getByRole('radio', { name: 'Dark', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
  await page.emulateMedia({ colorScheme: 'light' });
  await page.waitForTimeout(100);
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark'); // explicit: fixed
  // An explicit Light stays light when the OS flips to dark (the reverse of the above).
  await dialog.getByRole('radio', { name: 'Light', exact: true }).click();
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.waitForTimeout(100);
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'light');
  await page.keyboard.press('Escape');
  // The header toggle flips the shown variant (light → dark) and makes it the explicit choice.
  await page.getByRole('button', { name: 'Switch to dark theme' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
  await page.getByRole('button', { name: 'Switch to light theme' }).click(); // and back
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'light');
  await openAppearance(page);
  await expect(dialog.getByRole('radio', { name: 'Light', exact: true })).toHaveAttribute('aria-checked', 'true');
  // The PWA theme-color follows every change.
  expect(await page.locator('meta[name="theme-color"]').getAttribute('content')).toBe(resolved('graphite', 'light')['--ds-color-background']);
  await themeRadio(dialog, 'teal').click();
  await dialog.getByRole('radio', { name: 'Dark', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'teal');
  expect(await page.locator('meta[name="theme-color"]').getAttribute('content')).toBe(resolved('teal', 'dark')['--ds-color-background']);
  await dialog.getByRole('button', { name: 'Reset appearance' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'graphite');
  await expect(dialog.getByRole('radio', { name: 'System', exact: true })).toHaveAttribute('aria-checked', 'true');
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark'); // System, and the OS is dark right now
  // With no stored preferences (the shared mock answers an empty document): a
  // NON-default choice, then a reload, returns to Graphite + System; System
  // follows the OS again after the reload (ui-preferences covers persistence).
  await themeRadio(dialog, 'violet').click();
  await dialog.getByRole('radio', { name: 'Light', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'violet');
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'graphite');
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark'); // System again: the OS is dark right now
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'light'); // and it follows the OS again
});

for (const theme of THEMES) {
  for (const scheme of ['light', 'dark'] as const) {
    test(`accessibility: ${theme.label} / ${scheme} passes axe on Settings, the populated shell and hovered controls, with visible targets`, async ({ page }) => {
      await mockResearch(page);
      await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
      await page.goto('/');
          // The store owns the colours: select through the picker, so the registry writes them.
      const dialog = await openAppearance(page);
      await themeRadio(dialog, theme.id).click();
      await dialog.getByRole('radio', { name: scheme === 'light' ? 'Light' : 'Dark', exact: true }).click();
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme.id);
      await expect(page.locator('html')).toHaveAttribute('data-scheme', scheme);
      const audit = async (label: string) => {
        const result = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
        expect(result.violations.map((v) => v.id), label).toEqual([]);
        const undersized = await page.locator('button:visible:not(:disabled), [role="radio"]:visible').evaluateAll((els) => els.filter((el) => { const r = el.getBoundingClientRect(); return r.width < 24 || r.height < 24; }).map((el) => el.textContent?.trim().slice(0, 40)));
        expect(undersized, label).toEqual([]);
      };
      await audit('Settings on Appearance');
      // Settings error states, asserted by their specific copy before axe: an
      // unreachable Providers list, an unreachable MCP list, and a `.form-error`
      // on a failed provider create (409).
      await page.unrouteAll({ behavior: 'wait' });
      await mockResearch(page);
      await page.route((url) => url.pathname === '/api/providers' || url.pathname === '/api/mcps', (route) => {
        if (route.request().method() === 'POST') return route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ code: 'duplicate_name', message: 'name already exists' }) });
        return route.abort();
      });
      await dialog.getByRole('button', { name: 'Providers', exact: true }).click();
      await expect(dialog.getByText('Daemon unreachable.')).toBeVisible();
      await audit('Settings on Providers (unreachable)');
      await dialog.getByRole('button', { name: 'MCP', exact: true }).click();
      await expect(dialog.getByText('Daemon unreachable.')).toBeVisible();
      await audit('Settings on MCP (unreachable)');
      await dialog.getByRole('button', { name: 'Providers', exact: true }).click();
      await page.route((url) => url.pathname === '/api/providers', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers: [] }) }));
      await dialog.getByRole('button', { name: 'Retry' }).click(); // the list recovers …
      await dialog.getByRole('button', { name: 'Add provider' }).first().click(); // … and the create form opens
      const form = dialog.getByRole('form', { name: 'Add provider' });
      await form.getByRole('textbox', { name: 'Provider name' }).fill('ollama');
      await form.getByRole('textbox', { name: 'Base URL' }).fill('http://localhost:11434/v1');
      await page.route((url) => url.pathname === '/api/providers', (route) => {
        if (route.request().method() === 'POST') return route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ code: 'duplicate_name', message: 'name already exists' }) });
        return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers: [] }) });
      });
      await dialog.getByRole('button', { name: 'Create provider' }).click();
      await expect(dialog.locator('.form-error')).toBeVisible();
      await expect(dialog.locator('.form-error')).toContainText('already exists');
      await audit('Settings on a failed provider create (.form-error)');
      await page.keyboard.press('Escape');
      await openResearch(page); // a populated research session: bubbles, links, badges, the Work tab
      await audit('the populated shell');
      // Hovered controls (hover-only styles are gated on hover-capable pointers, which this context has).
      await page.getByRole('button', { name: 'New Research' }).hover();
      await audit('the shell with New Research hovered');
      await page.getByRole('navigation', { name: 'Workspace navigation' }).locator('.session', { hasText: 'Quick Chat' }).hover();
      await page.locator('.analysis-chip .info-btn').hover();
      await audit('the shell with a row and the analysis (i) hovered');
      await page.mouse.move(700, 500);
      // The focused composer's indicator is the shared focus colour, not the accent.
      await page.getByRole('textbox', { name: 'Research question' }).focus();
      await expectColour(page, '.composer', resolved(theme.id, scheme)['--ds-color-focus'], 'borderTopColor');
    });
  }
}

test('Appearance reflows at 320px and survives 200% text', async ({ page }) => {
  await mockChat(page);
  await page.goto('/');
  await page.setViewportSize({ width: 320, height: 800 });
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click(); // the drawer holds Settings at this width
  await page.getByRole('dialog', { name: 'Workspace navigation' }).getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await expect(dialog.getByRole('heading', { name: 'Appearance', exact: true })).toBeVisible();
  const cards = dialog.getByRole('radiogroup', { name: 'Theme' }).getByRole('radio');
  await expect(cards).toHaveCount(5);
  for (const card of await cards.all()) {
    const box = (await card.boundingBox())!;
    expect(box.width).toBeLessThanOrEqual(320);
    expect(box.x).toBeGreaterThanOrEqual(0);
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
  await page.waitForTimeout(100);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  const card = (await dialog.getByRole('radio', { name: /Violet/ }).boundingBox())!;
  expect(card.height).toBeGreaterThan(112); // the card grows with its text
});
