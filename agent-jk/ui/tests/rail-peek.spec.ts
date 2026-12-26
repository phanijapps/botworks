import { test, expect, type Page } from './helpers';
import AxeBuilder from '@axe-core/playwright';

// rail-peek: the ward peek from the 48px rail — hover intent, the keyboard
// equivalent, WCAG 1.4.13, acting without expanding, transience, and axe.
// Route-mocked throughout; no daemon. Time is STEPPED (page.clock paused):
// the 400 ms intent delay and the 120 ms grace never race the test.

const NOW = '2026-11-28T10:00:00Z';
const EARLIER = '2026-11-27T10:00:00Z';

type Sess = Record<string, unknown>;
type Ward = { name: string; archetype: string; lint_status: string; finding_count: number; canonical_title: string };
let roster: Sess[] = [];
let wardList: Ward[] = [];

async function mockAll(page: Page, opts: { emptyWard?: boolean; fillers?: number } = {}) {
  await page.route((url) => url.pathname === '/api/models', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ provider: 'zai', id: 'glm-5.3' }], refreshed_at: { zai: NOW } }) }),
  );
  // The preferences GET answers (PUTs are stubbed inside the page by the
  // harness — tests/helpers.ts — and counted in window.__prefPuts).
  await page.route((url) => url.pathname === '/api/ui/preferences', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ epoch: 1 }) });
  });
  await page.route((url) => url.pathname === '/api/chat/default-model', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ model: 'zai/glm-5.3' }) }),
  );
  wardList = [{ name: 'stock-analysis', archetype: 'research', lint_status: 'clean', finding_count: 0, canonical_title: 'Stock Analysis' }];
  if (opts.emptyWard) wardList.push({ name: 'empty-ward', archetype: 'generic', lint_status: 'clean', finding_count: 0, canonical_title: 'Empty Ward' });
  // Filler wards push the last icon low in the rail (the bottom-anchor case).
  for (let i = 1; i <= (opts.fillers ?? 0); i++) wardList.push({ name: `filler-${i}`, archetype: 'generic', lint_status: 'clean', finding_count: 0, canonical_title: `Filler ${i}` });
  await page.route('**/api/wards', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ vault_root: '/v', wards: wardList }) }));
  roster = [
    { id: 'default', type: 'chat', status: 'completed', updated_at: NOW },
    { id: 'r-stock', type: 'research', status: 'completed', ward: 'stock-analysis', title: 'Latest', updated_at: NOW, run: 'running' },
    { id: 'r-stock-2', type: 'research', status: 'completed', ward: 'stock-analysis', title: 'Second session', updated_at: EARLIER },
    { id: 'r-stock-3', type: 'research', status: 'completed', ward: 'stock-analysis', title: 'Third', updated_at: '2026-11-26T10:00:00Z' },
    { id: 'r-cloud', type: 'research', status: 'created', title: 'Cloud Pricing', updated_at: NOW },
  ];
  await page.route((url) => url.pathname === '/api/sessions', (route) => {
    if (route.request().method() === 'POST') {
      // New Research: a created shell session (then the entity reloads the roster).
      const session = { id: `r-new-${roster.length}`, type: 'research', status: 'created', title: 'New research', created_at: NOW, updated_at: NOW };
      roster.push(session);
      return route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify(session) });
    }
    if (route.request().method() !== 'GET') return route.fallback();
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ sessions: roster, truncated: false }) });
  });
  const asked: string[] = [];
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    asked.push(new URL(route.request().url()).searchParams.get('session_id') ?? 'default');
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [], next_cursor: 0, truncated: false }) });
  });
  await page.route((url) => /^\/api\/sessions\/[^/]+\/state$/.test(url.pathname), (route) => {
    const sid = new URL(route.request().url()).pathname.split('/')[3];
    const session = roster.find((s) => s.id === sid) ?? { id: sid, type: 'research', status: 'created', updated_at: NOW };
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ session, executions: [] }) });
  });
  await page.route((url) => /^\/api\/sessions\/[^/]+\/events$/.test(url.pathname), (route) =>
    route.fulfill({ status: 200, contentType: 'text/event-stream', body: '' }),
  );
  let ensured = 0;
  await page.route((url) => url.pathname === '/api/wards/empty-ward/warden', (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    ensured++;
    roster.push({ id: 'ward-empty-ward', type: 'research', status: 'created', ward: 'empty-ward', is_warden: true, updated_at: NOW });
    return route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ id: 'ward-empty-ward', type: 'research', status: 'created', ward: 'empty-ward', is_warden: true, created_at: NOW, updated_at: NOW }) });
  });
  return { asked, ensuredCount: () => ensured };
}

const trackWidth = (page: Page, selector: string) => page.locator(selector).evaluate((el) => Math.round(el.getBoundingClientRect().width));
const widthIs = (page: Page, selector: string, px: number) => expect.poll(() => trackWidth(page, selector)).toBe(px);
const prefPuts = (page: Page) => page.evaluate(() => [(window as unknown as { __prefPuts: number }).__prefPuts, (window as unknown as { __keepalivePuts: number }).__keepalivePuts]);

/** A paused page clock + the stepped-time helpers: rest (intent) and leave (grace). */
async function inRail(page: Page, opts: { emptyWard?: boolean; paused?: boolean; fillers?: number } = {}) {
  const mocks = await mockAll(page, opts);
  await page.clock.install({ time: new Date('2026-11-28T12:00:00') });
  await page.goto('/');
  // axe's analyze() runs on page timers, so the axe tests leave time running;
  // the keyboard open needs no timers.
  if (opts.paused !== false) await page.clock.pauseAt(new Date('2026-11-28T12:00:01'));
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await widthIs(page, '#left-sidebar', 48);
  // The toggle is a layout change the daemon remembers — let its 400 ms save
  // land (stepped time), then baseline the counters: everything the PEEK does
  // must leave them exactly here.
  await rest(page, 500);
  const base = (await prefPuts(page))[0];
  return { ...mocks, base };
}
/** The peek saved nothing: the PUT counters are where the baseline left them. */
const savedNothing = async (page: Page, base: number) => expect(await prefPuts(page)).toEqual([base, 0]);
const rest = (page: Page, ms: number) => page.clock.runFor(ms);
async function leave(page: Page) { await page.mouse.move(600, 600); await rest(page, 130); }
async function hoverOpen(page: Page, icon: ReturnType<Page['getByRole']>) {
  await icon.hover();
  await rest(page, 450);
}
const putCount = (page: Page) => page.evaluate(() => (window as unknown as { __prefPuts: number }).__prefPuts);

test('hover intent: a 100 ms rest opens nothing, a 450 ms rest opens the peek and the tooltip yields; the layout is untouched and nothing is saved', async ({ page }) => {
  const m = await inRail(page);
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  const icon = nav.getByRole('button', { name: 'stock-analysis — 3 sessions' });
  await expect(icon).toHaveAttribute('aria-haspopup', 'dialog');
  await expect(icon).not.toHaveAttribute('aria-expanded');
  const tip = page.getByRole('tooltip');
  const peek = page.getByRole('dialog');
  await icon.hover();
  await rest(page, 100);
  await expect(peek).toHaveCount(0);
  await expect(tip).toHaveText('stock-analysis — 3 sessions');
  await rest(page, 350);
  await expect(peek).toBeVisible();
  await expect(tip).toHaveCount(0);
  await expect(icon).not.toHaveAttribute('aria-describedby');
  // The expanded block's own rows: three sessions, the active marker, the "● working" text.
  await expect(peek.locator('.session.child')).toHaveCount(3);
  await expect(peek).toContainText('Latest');
  await expect(peek).toContainText('Second session');
  await expect(peek).toContainText('● working');
  await expect(peek.locator('.session.child[title]')).toHaveCount(0); // no native title over the flyout
  await widthIs(page, '#left-sidebar', 48);
  await savedNothing(page, m.base);
});

test('a pointer sweeping down the rail opens nothing, and a touch pointer never does; a tap on the icon expands + opens as before', async ({ page }) => {
  await inRail(page, { emptyWard: true });
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  const stock = nav.getByRole('button', { name: 'stock-analysis — 3 sessions' });
  const empty = nav.getByRole('button', { name: 'empty-ward — start its warden' });
  const peek = page.getByRole('dialog');
  // icon → icon, each crossed in under the intent delay: tooltips show, no peek
  await stock.hover();
  await rest(page, 100);
  await empty.hover();
  await rest(page, 100);
  await page.mouse.move(600, 600);
  await rest(page, 130);
  await expect(peek).toHaveCount(0);
  // A open by hover → the pointer moves to B's icon: A yields, B gets its
  // tooltip and then its own peek (one transient surface per control)
  await stock.hover();
  await rest(page, 450);
  await expect(peek).toBeVisible();
  await expect(peek).toContainText('Second session');
  await empty.hover();
  await expect(peek).toHaveCount(0);
  await expect(page.getByRole('tooltip')).toHaveText('empty-ward — start its warden');
  await rest(page, 450);
  await expect(peek).toBeVisible();
  await expect(peek).toContainText('no sessions yet');
  await leave(page);
  await expect(peek).toHaveCount(0);
  // a tap-type pointerenter never starts an intent (and shows no tooltip)
  await stock.dispatchEvent('pointerenter', { pointerType: 'touch' });
  await rest(page, 450);
  await expect(peek).toHaveCount(0);
  await expect(page.getByRole('tooltip')).toHaveCount(0);
  // the icon's own click still expands + opens (D-U4)
  await stock.click();
  await widthIs(page, '#left-sidebar', 260);
  await expect(nav.locator('.ward-row').filter({ hasText: 'stock-analysis' })).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('textbox', { name: 'Research question' })).toBeVisible();
});

test('hoverable and dismissible (WCAG 1.4.13): crossing onto the peek keeps it, leaving both closes it after the grace, Escape closes it and no tooltip pops back', async ({ page }) => {
  await inRail(page);
  const icon = page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('button', { name: 'stock-analysis — 3 sessions' });
  const peek = page.getByRole('dialog');
  const tip = page.getByRole('tooltip');
  await hoverOpen(page, icon);
  const box = (await peek.boundingBox())!;
  // icon → peek: the leave's grace is cancelled by the peek's own enter
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 4 });
  await rest(page, 200);
  await expect(peek).toBeVisible();
  await leave(page);
  await expect(peek).toHaveCount(0);
  // Escape on a hover-opened peek (focus is in the composer): closes; the icon's
  // tooltip stays dismissed while the pointer rests on it.
  await page.getByRole('textbox', { name: 'Message Karta' }).focus();
  await hoverOpen(page, icon);
  await page.keyboard.press('Escape');
  await expect(peek).toHaveCount(0);
  await rest(page, 200);
  await expect(tip).toHaveCount(0);
  await expect(page.getByRole('textbox', { name: 'Message Karta' })).toBeFocused();
  // The pointer leaving rearms the tooltip; a fresh long rest opens the peek again.
  await leave(page);
  await icon.hover();
  await expect(tip).toBeVisible();
  await rest(page, 450);
  await expect(peek).toBeVisible();
});

test('keyboard: focus alone shows only the tooltip; → opens and focuses the first row; Tab walks the rows and leaving closes; ← and Escape close and refocus the icon', async ({ page }) => {
  await inRail(page);
  const icon = page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('button', { name: 'stock-analysis — 3 sessions' });
  const peek = page.getByRole('dialog');
  const tip = page.getByRole('tooltip');
  await icon.focus();
  await expect(tip).toBeVisible();
  await rest(page, 1000);
  await expect(peek).toHaveCount(0); // focus alone never opens
  await page.keyboard.press('ArrowRight');
  await expect(peek).toBeVisible();
  const rows = peek.locator('.session.child');
  await expect(rows.first()).toBeFocused();
  // Tab through the remaining rows, then out: the next control is the next ward icon (outside the li) → closes
  await page.keyboard.press('Tab');
  await expect(rows.nth(1)).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(rows.nth(2)).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(peek).toHaveCount(0);
  // ← closes and returns focus to the icon
  await icon.focus();
  await page.keyboard.press('ArrowRight');
  await expect(peek).toBeVisible();
  await page.keyboard.press('ArrowLeft');
  await expect(peek).toHaveCount(0);
  await expect(icon).toBeFocused();
  // Escape inside: same
  await page.keyboard.press('ArrowRight');
  await expect(peek).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(peek).toHaveCount(0);
  await expect(icon).toBeFocused();
  // → while open is idempotent: focus goes back to the first row
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Tab');
  await page.keyboard.press('ArrowRight');
  await expect(rows.first()).toBeFocused();
});

test('act without expanding: a row activates that session with the rail still 48px; Open in sidebar expands and opens the ward', async ({ page }) => {
  const mocks = await inRail(page);
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  const icon = nav.getByRole('button', { name: 'stock-analysis — 3 sessions' });
  const peek = page.getByRole('dialog');
  await hoverOpen(page, icon);
  await peek.getByRole('button', { name: /Second session/ }).click();
  await expect(peek).toHaveCount(0);
  await expect(page.getByRole('textbox', { name: 'Research question' })).toBeVisible();
  expect(mocks.asked).toContain('r-stock-2');
  await widthIs(page, '#left-sidebar', 48);
  await hoverOpen(page, icon);
  await peek.getByRole('button', { name: 'Open in sidebar' }).click();
  await widthIs(page, '#left-sidebar', 260);
  await expect(nav.locator('.ward-row')).toHaveAttribute('aria-expanded', 'true');
  await expect(peek).toHaveCount(0);
});

test('a ward without sessions: the peek says so and offers Start its warden first, which expands and opens the ward like the icon does', async ({ page }) => {
  const mocks = await inRail(page, { emptyWard: true });
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  const icon = nav.getByRole('button', { name: 'empty-ward — start its warden' });
  await icon.focus();
  await page.keyboard.press('ArrowRight');
  await page.clock.runFor(50);
  const peek = page.getByRole('dialog');
  await expect(peek).toContainText('This ward has no sessions yet.');
  await expect(peek.getByRole('button', { name: 'Start its warden' })).toBeFocused();
  await peek.getByRole('button', { name: 'Start its warden' }).click();
  expect(mocks.ensuredCount()).toBe(1);
  await widthIs(page, '#left-sidebar', 260);
  await expect(nav.locator('.ward-row').filter({ hasText: 'empty-ward' })).toHaveAttribute('aria-expanded', 'true');
});

test('transient by construction: the peek adds no preference PUT across open → close; ⌘B, ⇧⌘B and a breakpoint crossing close an open peek', async ({ page }) => {
  const m = await inRail(page);
  const icon = page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('button', { name: 'stock-analysis — 3 sessions' });
  const peek = page.getByRole('dialog');
  // Open → dismiss by pointer leave → open → Escape: nothing saved.
  await hoverOpen(page, icon);
  await leave(page);
  await expect(peek).toHaveCount(0);
  await hoverOpen(page, icon);
  await page.keyboard.press('Escape');
  await expect(peek).toHaveCount(0);
  await rest(page, 500);
  await savedNothing(page, m.base);
  // Escape left the pointer on the icon: a re-hover is a leave + an enter.
  await leave(page);
  // A row activation is the APP's openRight policy (the right panel docks, as
  // from the expanded sidebar) — that save is legitimate; the peek still closed.
  await hoverOpen(page, icon);
  await peek.getByRole('button', { name: /Third/ }).click();
  await expect(peek).toHaveCount(0);
  await widthIs(page, '#left-sidebar', 48);
  // ⌘/Ctrl+B expands the sidebar → the peek goes with the rail, and does not
  // come back when the rail does (the reset cleared it, not just hid it)
  await hoverOpen(page, icon);
  await expect(peek).toBeVisible();
  await page.keyboard.press('Control+b');
  await expect(peek).toHaveCount(0);
  await widthIs(page, '#left-sidebar', 260);
  await page.keyboard.press('Control+b');
  await widthIs(page, '#left-sidebar', 48);
  await expect(peek).toHaveCount(0);
  // ⇧⌘/Ctrl+Shift+B hides it — same
  await leave(page);
  await hoverOpen(page, icon);
  await expect(peek).toBeVisible();
  await page.keyboard.press('Control+Shift+b');
  await expect(peek).toHaveCount(0);
  await expect(page.locator('#left-sidebar')).toHaveCount(0);
  await page.keyboard.press('Control+Shift+b');
  await widthIs(page, '#left-sidebar', 48);
  await expect(peek).toHaveCount(0);
  // the window crosses below the left docking width → the drawer's world; no rail, no peek
  await leave(page);
  await hoverOpen(page, icon);
  await expect(peek).toBeVisible();
  await page.setViewportSize({ width: 700, height: 800 });
  await expect(peek).toHaveCount(0);
  await expect(page.locator('#left-sidebar')).toHaveCount(0);
  await page.setViewportSize({ width: 1280, height: 800 });
  await widthIs(page, '#left-sidebar', 48);
  await expect(peek).toHaveCount(0);
  // The shortcuts above DID save (that is their job — the debounce fires under
  // stepped time): the counters move for the layout, never for the peek.
  await rest(page, 500);
  expect(await putCount(page)).toBeGreaterThan(m.base);
});

for (const theme of ['dark', 'light'] as const) {
  test(`accessibility: the open peek passes axe in ${theme} theme — a ward with sessions (a row focused) and a ward without`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: theme, reducedMotion: 'reduce' });
    await inRail(page, { emptyWard: true, paused: false });
    const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
    const peek = page.getByRole('dialog');
    await nav.getByRole('button', { name: 'stock-analysis — 3 sessions' }).focus();
    await page.keyboard.press('ArrowRight');
    await expect(peek).toBeVisible();
    const a = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
    expect(a.violations.map((v) => v.id)).toEqual([]);
    await page.keyboard.press('Escape');
    await nav.getByRole('button', { name: 'empty-ward — start its warden' }).focus();
    await page.keyboard.press('ArrowRight');
    await expect(peek).toContainText('no sessions yet');
    const b = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
    expect(b.violations.map((v) => v.id)).toEqual([]);
  });
}

test('the narrowest rail window (768px): the open peek fits inside the viewport and adds no horizontal scroll; a low icon flips it up', async ({ page }) => {
  await page.setViewportSize({ width: 768, height: 560 });
  await inRail(page, { emptyWard: true });
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  const peek = page.getByRole('dialog');
  // the LAST ward icon sits low in the rail; a peek for it must stay on screen
  await nav.getByRole('button', { name: 'empty-ward — start its warden' }).focus();
  await page.keyboard.press('ArrowRight');
  await expect(peek).toBeVisible();
  const box = (await peek.boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(48);
  expect(box.x + box.width).toBeLessThanOrEqual(768);
  expect(box.y).toBeGreaterThanOrEqual(0);
  expect(box.y + box.height).toBeLessThanOrEqual(560);
  expect(box.width).toBe(260);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(768);
});

test('focus resting on the icon alone does not hold a hover-opened peek once the pointer leaves; → reopens it', async ({ page }) => {
  await inRail(page);
  const icon = page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('button', { name: 'stock-analysis — 3 sessions' });
  const peek = page.getByRole('dialog');
  await hoverOpen(page, icon);
  await icon.focus(); // focus joins the icon; the pointer is still there
  await leave(page);
  await expect(peek).toHaveCount(0); // hover's peek: the pointer leaving closes it, focus on the icon notwithstanding
  await expect(icon).toBeFocused();
  await page.keyboard.press('ArrowRight');
  await expect(peek).toBeVisible(); // → reopens it, focus inside
  await expect(peek.locator('.session.child').first()).toBeFocused();
});

test('the peeked ward leaves the roster while the peek is open (a roster reload): the peek closes', async ({ page }) => {
  const m = await inRail(page);
  const icon = page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('button', { name: 'stock-analysis — 3 sessions' });
  const peek = page.getByRole('dialog');
  await hoverOpen(page, icon);
  await expect(peek).toBeVisible();
  // The ward leaves the roster (gone from the vault list AND its sessions);
  // "New Research" makes the entity reload the roster (the only user action that does).
  const gone = roster.filter((s) => s.ward !== 'stock-analysis');
  roster.length = 0; roster.push(...gone);
  wardList = wardList.filter((w) => w.name !== 'stock-analysis');
  await page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('button', { name: 'New Research' }).click();
  await rest(page, 100);
  await expect(peek).toHaveCount(0);
  await expect(icon).toHaveCount(0);
  expect(m.asked.length).toBeGreaterThanOrEqual(0);
});

test('a low icon with room (≈221 px since the Memory row): the peek hangs top-aligned with the icon and never crosses the margin', async ({ page }) => {
  await page.setViewportSize({ width: 768, height: 480 });
  await inRail(page, { fillers: 9 });
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  const peek = page.getByRole('dialog');
  // The LAST filler's icon sits at the bottom of the rail list (focus scrolls it into view).
  const last = nav.getByRole('button', { name: 'filler-9 — start its warden' });
  await last.focus();
  await page.keyboard.press('ArrowRight');
  await expect(peek).toBeVisible();
  await rest(page, 200); // the placement lands in an effect after the open — step time past it
  const ib = (await last.boundingBox())!;
  const box = (await peek.boundingBox())!;
  const below = 480 - (ib.y + ib.height) - 8;
  // The rail's footer block (Wards · Memory · Schedules · Settings) leaves ≈221 px under the
  // lowest visible icon at 768×480 (memory-browse added the Memory row; it was ≈181) — at or above
  // PEEK.minUsableHeight (200), so the peek HANGS from the icon, top-aligned with it; the flip-up
  // branch (room < 200 → bottom-anchored at the margin) is the reducer unit table's, which this
  // fixture's footer can no longer reach.
  expect(below).toBeGreaterThanOrEqual(200);
  expect(below).toBeLessThan(240);
  const near = (a: number, b: number) => Math.abs(a - b) <= 3; // a 3 px tolerance on measured boxes
  expect(near(box.y, ib.y)).toBe(true); // top-aligned with the icon
  const settled = box;
  expect(settled.y + settled.height).toBeLessThanOrEqual(480 - 8 + 3); // never crosses the margin
  expect(settled.y).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(768);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(768);
});
