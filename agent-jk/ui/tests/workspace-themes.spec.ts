import { test, expect, type Locator, type Page } from './helpers';
import AxeBuilder from '@axe-core/playwright';
import { resolved, THEMES, type Scheme, type ThemeId } from '../src/shared/styles/themes.ts';
import { LEFT, RIGHT } from '../src/app/layout-rules.ts';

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
    const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data;
    return `${r},${g},${b},${a}`;
  }, colour);
}
/** A computed colour as rendered, polled (buttons transition their background over 120 ms). */
async function expectColour(page: Page, selector: string, colour: string, prop: 'backgroundColor' | 'color' | 'borderTopColor' | 'borderLeftColor' | 'outlineColor' = 'backgroundColor') {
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
    { id: 'r-stock', type: 'research', title: 'Stock analysis', status: 'running', ward: 'stock-analysis', updated_at: NOW, run: 'running' },
  ], truncated: false }) }));
  await page.route((url) => url.pathname === '/api/chat/messages', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [
    { id: 'u1', seq: 1, role: 'user', content: 'AMD vs NVIDIA?', created_at: NOW },
    { id: 'a1', seq: 2, role: 'assistant', content: 'Pulling the filings first.', tool_calls: JSON.stringify([{ id: 'c1', function: { name: 'ward_use', arguments: JSON.stringify({ name: 'stock-analysis' }) } }]), created_at: NOW },
    { id: 't1', seq: 3, role: 'tool', tool_name: 'ward_use', tool_call_id: 'c1', content: 'ACTIVE WARD: stock-analysis', created_at: NOW },
    { id: 'a2', seq: 4, role: 'assistant', content: 'NVIDIA holds [90–98% of share](https://example.com).', created_at: NOW },
  ], next_cursor: 4, truncated: false }) }));
  await page.route((url) => /^\/api\/sessions\/[^/]+\/state$/.test(url.pathname), (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ session: { id: 'r-stock', type: 'research', title: 'Stock analysis', status: 'running', ward: 'stock-analysis', updated_at: NOW }, executions: [] }) }));
  await page.route((url) => url.pathname === '/api/sessions/r-stock/events', (r) => r.fulfill({ status: 200, contentType: 'text/event-stream', body: [
    'event: ward_entered\ndata: ' + JSON.stringify({ id: 'w1', kind: 'ward_entered', text: '📁 entered stock-analysis', ward: { name: 'stock-analysis', action: 'use_existing' } }),
    'event: delegation_started\ndata: ' + JSON.stringify({ id: 'd1', kind: 'delegation_started', text: 'research-agent', delegation: { child_agent: 'research-agent', task: 'market share estimates', execution_id: 'x1' } }),
    'event: delegation_completed\ndata: ' + JSON.stringify({ id: 'd2', kind: 'delegation_completed', text: 'done', delegation: { child_agent: 'builder-agent', task: 'charts', execution_id: 'x2', status: 'failed' } }),
  ].join('\n\n') + '\n\n' }));
}
async function openResearch(page: Page) {
  await page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('button', { name: /Stock analysis/ }).click();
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
  await themeRadio(await openAppearance(page), 'graphite').click();
  await page.keyboard.press('Escape');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'graphite');
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'light');
  const light = resolved('graphite', 'light');
  await expectColour(page, 'body', light['--ds-color-background']);
  await expectColour(page, 'body', light['--ds-color-text'], 'color');
  await expectColour(page, '.sidebar .live-dot', light['--ds-color-navigation-success']);
  await expectColour(page, '.composer', light['--ds-color-composer-border'], 'borderTopColor'); // input boundaries
  await expectColour(page, 'button.send', light['--ds-color-primary']); // the filled emphasis
  expect(await page.locator('meta[name="theme-color"]').getAttribute('content')).toBe(light['--ds-color-background']);
  // Dark follows the system until overridden.
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
  const dark = resolved('graphite', 'dark');
  await expectColour(page, 'body', dark['--ds-color-background']);
  await expectColour(page, 'body', dark['--ds-color-text'], 'color');
  await expectColour(page, '.composer', dark['--ds-color-composer-border'], 'borderTopColor');
  await expectColour(page, 'button.send', dark['--ds-color-primary']);
});

test('selecting a theme re-colours every surface from the registry and no element keeps the previous theme\'s colours', async ({ page }) => {
  await mockResearch(page);
  await page.emulateMedia({ colorScheme: 'light' });
  await page.goto('/');
  await themeRadio(await openAppearance(page), 'graphite').click();
  await page.keyboard.press('Escape');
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
  const tracers = [graphiteLight['--ds-color-rail-background'], graphiteLight['--ds-color-index-background']];
  for (const c of tracers) expect(await tracer(c)).toBeGreaterThan(0);
  const dialog = await openAppearance(page);
  await themeRadio(dialog, 'violet').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'violet');
  await expect(dialog.getByRole('radio', { name: /Violet/ })).toHaveAttribute('aria-checked', 'true');
  await page.waitForTimeout(250); // button background transitions (120 ms) settle
  await expect(dialog.getByRole('radio', { name: /Graphite/ })).toHaveAttribute('aria-checked', 'false');
  const violet = resolved('violet', 'light');
  await expectColour(page, 'body', violet['--ds-color-background']);
  await expectColour(page, 'nav.sidebar', violet['--ds-color-rail-background']);
  await expectColour(page, 'button.send', violet['--ds-color-accent']);
  await expectColour(page, '.sidebar .live-dot', violet['--ds-color-navigation-success']);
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
  await graphite.click();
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
  await openAppearance(page);
  await expect(dialog.getByRole('radio', { name: 'Light', exact: true })).toHaveAttribute('aria-checked', 'true');
  // The PWA theme-color follows every change.
  expect(await page.locator('meta[name="theme-color"]').getAttribute('content')).toBe(resolved('signature', 'light')['--ds-color-background']);
  await themeRadio(dialog, 'teal').click();
  await dialog.getByRole('radio', { name: 'Dark', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'teal');
  expect(await page.locator('meta[name="theme-color"]').getAttribute('content')).toBe(resolved('teal', 'dark')['--ds-color-background']);
  await dialog.getByRole('button', { name: 'Reset appearance' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'signature');
  await expect(dialog.getByRole('radio', { name: 'System', exact: true })).toHaveAttribute('aria-checked', 'true');
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark'); // System, and the OS is dark right now
  // With no stored preferences (the shared mock answers an empty document): a
  // NON-default choice, then a reload, returns to Signature + System; System
  // follows the OS again after the reload (ui-preferences covers persistence).
  await themeRadio(dialog, 'violet').click();
  await dialog.getByRole('radio', { name: 'Light', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'violet');
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'signature');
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
      // The editor holds unsaved edits, so Escape asks before discarding (5d108ce) —
      // the confirmation is a Settings surface too, and axe runs over it as well.
      await page.keyboard.press('Escape');
      const discard = page.getByRole('dialog', { name: 'Discard changes' });
      await expect(discard).toBeVisible();
      await audit('Settings on a dirty editor\'s discard confirmation');
      await discard.getByRole('button', { name: 'Discard changes' }).click();
      await expect(form).toHaveCount(0);
      await expect(dialog).toBeVisible();
      await page.keyboard.press('Escape');
      await expect(dialog).toHaveCount(0);
      await openResearch(page); // a populated research session: bubbles, links, badges, the Work tab
      await audit('the populated shell');
      // Hovered controls (hover-only styles are gated on hover-capable pointers, which this context has).
      await page.getByRole('button', { name: 'New chat' }).hover();
      await audit('the shell with New chat hovered');
      await page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('button', { name: 'Chats', exact: true }).hover(); // the destination was Quick Chat before the workspace refresh
      await page.locator('.analysis-chip .info-btn').hover();
      await audit('the shell with a row and the analysis (i) hovered');
      await page.mouse.move(700, 500);
      // The focused composer's indicator is the shared focus colour, not the accent.
      await page.getByRole('textbox', { name: 'Research question' }).focus();
      await expectColour(page, '.composer', resolved(theme.id, scheme)['--ds-color-focus'], 'outlineColor');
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
  await expect(cards).toHaveCount(THEMES.length);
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

test('navigation keeps hover, selection and keyboard focus distinct', async ({ page }) => {
  await mockResearch(page);
  await page.goto('/');
  await themeRadio(await openAppearance(page), 'graphite').click();
  await page.keyboard.press('Escape');
  const navigation = page.getByRole('navigation', { name: 'Workspace navigation' });
  const chats = navigation.getByRole('button', { name: 'Chats', exact: true });
  const agents = navigation.getByRole('button', { name: 'Agents', exact: true });
  for (const scheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'no-preference' });
    const palette = resolved('graphite', scheme);
    await expect(chats).toHaveAttribute('aria-current', 'page');
    await agents.hover();
    await expectColour(page, '.nav-row[aria-label="Agents"]', palette['--ds-color-navigation-hover']);
    await expectColour(page, '.nav-row[aria-label="Chats"]', palette['--ds-color-rail-selected']);
    await expect(chats).toHaveCSS('box-shadow', 'none');
    await expect(chats).toHaveCSS('font-weight', '600');
    await expect(agents).toHaveCSS('transition-duration', '0.13s');
    await page.keyboard.press('Tab');
    await chats.focus();
    await expect(chats).toHaveCSS('outline-style', 'solid');
    await agents.click();
    await expect(agents).toHaveAttribute('aria-current', 'page');
    expect(await agents.evaluate((el) => el.matches(':focus-visible'))).toBe(false);
    await chats.click();
  }
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await expect(chats).toHaveCSS('transition-duration', '0s');
});

test('View work opens the recorded turn and restores the reader’s focus', async ({ page }) => {
  await mockResearch(page);
  await page.goto('/');
  await openResearch(page);
  await page.getByRole('tab', { name: 'Outputs' }).click();
  const work = page.getByRole('button', { name: 'View log', exact: true });
  await work.click();
  const turn = page.getByRole('tabpanel', { name: 'Log' }).locator('details[data-work-key=u1]');
  await expect(turn).toHaveAttribute('open', '');
  await expect(turn.locator('summary')).toBeFocused();
  await expect(turn).toContainText('builder-agent');
  await expect(turn).toContainText('failed');
  await page.keyboard.press('Escape');
  await expect(work).toBeFocused();
  await expect(page.getByRole('tabpanel', { name: 'Log' })).toHaveCount(0);

  // Narrow enough that the context panel is a drawer, not a dock: RIGHT.dockAt moved from
  // 1280 to 801 with the workspace refresh (2782af7), so 960 now docks.
  await page.setViewportSize({ width: 760, height: 640 });
  await work.click();
  const drawer = page.getByRole('dialog', { name: 'Session context' });
  await expect(drawer).toBeVisible();
  await expect(turn.locator('summary')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(drawer).toHaveCount(0);
  await expect(work).toBeFocused();
});

test('palette changes keep the mounted workspace and its result geometry', async ({ page }) => {
  await mockResearch(page);
  await page.emulateMedia({ colorScheme: 'light', reducedMotion: 'reduce' });
  await page.setViewportSize({ width: 1400, height: 870 });
  await page.route('**/api/models', (r) => r.fulfill({ json: { models: [{ provider: 'local', id: 'preview' }, { provider: 'local', id: 'preview-override' }] } }));
  await page.route('**/api/chat/default-model', (r) => r.fulfill({ json: { model: 'local/preview' } }));
  await page.addInitScript(() => {
    const NativeEventSource = window.EventSource;
    let streams = 0;
    window.EventSource = class extends NativeEventSource {
      constructor(url: string | URL, options?: EventSourceInit) {
        super(url, options);
        if (String(url).includes('/sessions/r-stock/events')) streams++;
      }
    };
    Object.defineProperty(window, 'themeTestStreams', { get: () => streams });
  });
  const streamCount = () => page.evaluate(() =>
    (window as Window & { themeTestStreams?: number }).themeTestStreams);
  await page.route('**/api/sessions/r-stock/events', (r) =>
    r.fulfill({ contentType: 'text/event-stream', body: 'event: replay_done\ndata: {}\n\n' }));
  await page.route('**/api/chat/messages?**', (r) => r.fulfill({ json: {
    messages: [
      { id: 'question', seq: 1, role: 'user', content: 'Compare the reports.', created_at: NOW },
      { id: 'msg-decision', seq: 2, role: 'assistant', content: 'Start with **Report A**.\n\n' + 'The results are available below.\n\n'.repeat(25), created_at: NOW,
        surface: { message: { version: '1.0', createSurface: {
          surfaceId: 'msg-decision', catalogId: 'https://karta.local/ui/catalog/v2',
          components: [
            { id: 'root', component: 'Column', children: ['summary', 'metrics'] },
            { id: 'summary', component: 'Summary', title: 'Recommendation and evidence for the next planning meeting across the entire workspace', text: 'Report A' },
            { id: 'metrics', component: 'Metrics', title: 'Evidence', text: 'One source is provisional.', columns: ['Sources'], rows: [['4']] },
          ],
        } } } },
    ], next_cursor: 2, truncated: false,
  } }));
  await page.goto('/research/r-stock');
  const model = page.getByRole('combobox', { name: 'Chat model' });
  await expect(model).toHaveAttribute('title', 'local/preview');
  await model.click();
  await page.getByRole('option', { name: /preview-override/ }).click(); // the option's name carries its provider
  await expect(model).toHaveAttribute('title', 'local/preview-override');
  const result = page.getByRole('group', { name: 'Generated result' });
  await expect(result).toBeAttached();
  const handle = await result.elementHandle();
  const transcript = page.locator('.transcript');
  await page.locator('#composer-input').fill('Keep this draft.');
  await transcript.evaluate((el) => { el.scrollTop = 55; });
  const layout = () => page.evaluate(() => {
    const measure = (selector: string) => {
      const el = document.querySelector(selector);
      return el ? [el.getBoundingClientRect().width, el.getBoundingClientRect().height, getComputedStyle(el).display] : null;
    };
    return {
      header: measure('.workspace-brand'), nav: measure('.nav-footer'), workspace: measure('.workspace'),
      column: measure('.main-column'), composer: measure('.composer'), panel: measure('.right-panel'),
      workLabel: measure('.work-label'), result: measure('.result-card'), metrics: measure('.metric-values'),
      typography: getComputedStyle(document.querySelector('.lead-summary .summary')!).fontFamily,
    };
  });
  const before = await layout();
  const url = page.url();
  const dialog = await openAppearance(page);
  const scroll = await transcript.evaluate((el) => el.scrollTop);
  await expect.poll(streamCount).toBe(1);
  for (const theme of ['warm-paper', 'graphite', 'high-contrast', 'signature'] as const) {
    const radio = themeRadio(dialog, theme);
    await radio.click();
    await expect(radio).toBeFocused();
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    await expect.poll(layout).toEqual(before);
    await expectColour(page, '.result-heading', resolved(theme, 'light')['--ds-color-result-header']);
    // The conversation column's leading edge is the theme's workspace outline — transparent
    // in most themes, black in High Contrast, a visible frame in Signature — never the
    // text colour a zero-width border falls back to.
    await expectColour(page, '.conversation-sidebar', resolved(theme, 'light')['--ds-color-workspace-outline'], 'borderLeftColor');
    // The workspace refresh (2782af7) frames a result visibly on its WRAPPER, in every
    // theme; the card inside carries no border of its own (a width, not a colour, so
    // it is read as one — a zero-width border's colour is the text colour).
    await expectColour(page, '.result-frame', resolved(theme, 'light')['--ds-color-border'], 'borderTopColor');
    await expect.poll(() => result.evaluate((el) => getComputedStyle(el).borderTopWidth)).toBe('0px');
    expect(await handle!.evaluate((node) => node.isConnected)).toBe(true);
    expect(await transcript.evaluate((el) => el.scrollTop)).toBe(scroll);
  }
  await expect(dialog.getByRole('radio', { name: 'System', exact: true })).toHaveAttribute('aria-checked', 'true');
  await page.emulateMedia({ colorScheme: 'dark', reducedMotion: 'reduce' });
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
  await expect.poll(layout).toEqual(before);
  await page.keyboard.press('Escape');
  expect(page.url()).toBe(url);
  await expect.poll(streamCount).toBe(1);
  await expect(page.locator('#composer-input')).toHaveValue('Keep this draft.');
  await expect(model).toHaveAttribute('title', 'local/preview-override');
  await expect(page.getByRole('tabpanel', { name: 'Outputs' })).toBeVisible();
  await expect(result.getByText('One source is provisional.', { exact: true })).toBeAttached();
  await page.setViewportSize({ width: 390, height: 720 });
  await page.locator('html').evaluate((el) => { el.dataset.fontSize = 'extra-large'; });
  const heading = await result.locator('.result-heading').boundingBox();
  const body = await result.locator('.lead-summary').boundingBox();
  expect(heading!.height).toBeGreaterThan(44);
  expect(body!.y).toBeGreaterThanOrEqual(heading!.y + heading!.height);
  await page.getByRole('button', { name: 'Toggle right sidebar · Outputs' }).click();
  const drawer = page.getByRole('dialog', { name: 'Session context' });
  await expect(drawer).toBeVisible();
  await page.emulateMedia({ colorScheme: 'light', reducedMotion: 'reduce' });
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'light');
  await expect(drawer).toBeVisible();
  await page.keyboard.press('Escape');

  await page.route('**/api/ui/preferences', (r) => r.fulfill({ json: {
    epoch: 1, appearance: { theme: 'warm-paper', scheme: 'light' },
    // The stored layout reproduces the DEFAULTS the snapshot was taken with — read from the
    // rules, so a moved default cannot go stale here again (214/255 were the pre-refresh ones).
    layout: { left_width: LEFT.default, right_width: RIGHT.default, right_mode: 'docked', right_tab: 'outputs' },
  } }));
  await page.setViewportSize({ width: 1400, height: 870 });
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'warm-paper');
  await expect(result).toBeAttached();
  await expect.poll(layout).toEqual(before);
});
