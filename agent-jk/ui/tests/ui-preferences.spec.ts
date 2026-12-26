import { test, expect, type Page } from './helpers';
import { computeLayout, LEFT, RIGHT } from '../src/app/layout-rules.ts';

// ui-preferences: the daemon remembers the shell's PREFERRED layout and
// appearance (GET/PUT /api/ui/preferences, ~/.zbot/config/ui.yaml); the
// shell loads once at start, saves on change (debounced, coalesced,
// pagehide flush), never sends a measured width, and writes no browser
// storage. The daemon is a stateful mock: PUT stores, GET returns it.

const NOW = '2026-11-24T10:00:00Z';

type Stored = Record<string, unknown> | null;
async function mockShell(page: Page) {
  await page.route((url) => url.pathname.startsWith('/api/'), (r) => r.fulfill({ status: 200, contentType: 'application/json', body: '{}' }));
  await page.route((url) => url.pathname === '/api/models', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ provider: 'zai', id: 'glm-5.3' }], refreshed_at: { zai: NOW } }) }));
  await page.route('**/api/wards', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ vault_root: '/v', wards: [{ name: 'stock-analysis', archetype: 'research', lint_status: 'clean', finding_count: 0 }] }) }));
  await page.route((url) => url.pathname === '/api/sessions', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ sessions: [{ id: 'default', type: 'chat', status: 'completed', updated_at: NOW }], truncated: false }) }));
  await page.route((url) => url.pathname === '/api/chat/messages', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [], next_cursor: 0, truncated: false }) }));
}

/** The preferences endpoint as a stateful daemon. `holdGet` keeps the GET
 *  pending until released (the race test). */
async function mockPreferences(page: Page, initial: Stored = null, holdGet = false) {
  // `held` collects the routes of PUTs issued while `holdPuts` is set; the
  // test settles them later with `releaseHeld(status)` — a PUT in flight.
  // The daemon's write-order rule (ui.yaml): every GET reserves the page the
  // next epoch (a counter kept apart from the document, like the daemon's ui.epoch); a PUT carries (epoch, seq)
  // and is accepted only when the pair beats the last accepted write.
  const state = { stored: initial as Stored, epoch: 0, puts: [] as Record<string, any>[], gets: 0, putStatus: 200, holdPuts: false, held: [] as import('@playwright/test').Route[] };
  // These specs observe the NETWORK path through the stateful mock below,
  // so their pages opt out of the shared context-level PUT stub (helpers.ts)
  // with a LATER init script (context scripts run first).
  await page.addInitScript(() => { (window as unknown as { __stubPreferencePuts?: boolean }).__stubPreferencePuts = false; });
  let release!: () => void;
  const held = holdGet ? new Promise<void>((resolve) => { release = resolve; }) : null;
  await page.route((url) => url.pathname.startsWith('/api/ui/preferences'), (route) => {
    if (route.request().method() === 'GET') {
      state.gets++;
      const respond = () => {
        // NextEpoch: the counter (kept apart from the document, like the daemon's ui.epoch) …
        state.epoch = Math.max(state.epoch, Number((state.stored ?? {}).write_epoch ?? 0)) + 1;
        // … is returned with the stored document; the document itself is not written.
        const doc = { ...(state.stored ?? {}), epoch: state.epoch } as Record<string, any>;
        delete doc.seq;
        delete doc.write_epoch;
        delete doc.write_seq;
        return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(doc) });
      };
      if (held) void held.then(respond); else respond();
      return;
    }
    const body = route.request().postDataJSON() as Record<string, any>;
    state.puts.push(body);
    // A held PUT is not answered yet (a PUT in flight); the test settles it later.
    if (state.holdPuts) {
      state.held.push(route);
      return;
    }
    return settle(state, route, body);
  });
  /** Settle a held PUT like the daemon would (ordering rule + store). */
  const releaseHeld = (status = 200) => {
    const routes = state.held;
    state.held = [];
    return Promise.all(routes.map((route) => status === 200 ? settle(state, route, route.request().postDataJSON() as Record<string, any>) : route.fulfill({ status, contentType: 'application/json', body: JSON.stringify({ code: 'io_error', message: 'disk full' }) })));
  };
  return { state, release: () => release?.(), releaseHeld };
}

async function settle(state: { stored: Stored; putStatus: number }, route: import('@playwright/test').Route, body: Record<string, any>) {
  if (state.putStatus !== 200) return route.fulfill({ status: state.putStatus, contentType: 'application/json', body: JSON.stringify({ code: 'io_error', message: 'disk full' }) });
  // The daemon's ordering rule (ui.yaml): (epoch, seq) must beat the last accepted write.
  const last = state.stored ?? {};
  const we = Number(last.write_epoch ?? 0), ws = Number(last.write_seq ?? 0);
  const e = Number(body.epoch ?? 0), q = Number(body.seq ?? 0);
  const greater = we === 0 && ws === 0 ? true : e !== we ? e > we : q > ws;
  if (!greater) {
    return route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ code: 'stale_write', message: '(epoch, seq) is not greater than the last accepted write' }) });
  }
  const { seq: _seq, epoch: _epoch, ...doc } = body;
  state.stored = { ...state.stored, ...doc, write_epoch: e, write_seq: q } as Stored;
  return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ...doc, epoch: e, seq: q }) });
}

const lastPut = (s: { puts: Record<string, any>[] }) => s.puts.at(-1)!;
/** The bodies the shared page stub swallowed (keepalive flushes), with their flags. */
const stubbedPuts = (page: Page) => page.evaluate(() => (window as unknown as { __prefBodies: { body: Record<string, any>; keepalive: boolean }[] }).__prefBodies);

test('reload restores the preferred layout and appearance from the daemon @scenario:preferences.get-reserves', async ({ page }) => {
  await mockShell(page);
  const prefs = await mockPreferences(page);
  await page.goto('/');
  // The user shapes the workspace: rail at 480, the right panel docked on Context, Violet + Dark.
  const left = page.getByRole('separator', { name: 'Resize left sidebar' });
  await left.focus();
  await page.keyboard.press('End');
  await page.keyboard.press('Escape'); // leave the separator
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click(); // → rail
  const rightToggle = page.getByRole('button', { name: 'Toggle right sidebar' }); // docked by default since 2782af7: open only if closed
  if ((await rightToggle.getAttribute('aria-expanded')) !== 'true') await rightToggle.click();
  await page.getByRole('complementary', { name: 'Session context' }).getByRole('tab', { name: 'Outputs' }).click();
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await dialog.getByRole('radio', { name: /Violet/ }).click();
  await dialog.getByRole('radio', { name: 'Dark', exact: true }).click();
  await page.keyboard.press('Escape');
  // Debounced: the last PUT carries the whole preferred document (not the
  // measured 67px rail, not the viewport). The layout changes may have
  // been sent in an earlier PUT if Settings took longer than the debounce.
  await expect.poll(() => prefs.state.puts.at(-1)?.appearance?.theme).toBe('violet');
  const body = lastPut(prefs.state);
  expect(body).toMatchObject({ epoch: 1, seq: expect.any(Number), appearance: { theme: 'violet', scheme: 'dark' } });
  expect(body.layout).toBeUndefined();
  await expect.poll(() => prefs.state.stored?.layout).toEqual({
    left_mode: 'rail', left_width: 480, left_last_shown: 'rail', right_mode: 'docked', right_width: RIGHT.default, right_tab: 'outputs',
  });
  expect(Number(body.seq)).toBeGreaterThanOrEqual(1);
  expect(JSON.stringify(body)).not.toMatch(/viewport|effective|right_range|saved_at/i);
  // Reload with the daemon answering: everything comes back.
  await page.emulateMedia({ colorScheme: 'light' });
  await page.reload();
  await expect(page.locator('#left-sidebar')).toHaveCSS('width', '67px');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'violet');
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark'); // explicit, although the OS is light
  const panel = page.getByRole('complementary', { name: 'Session context' });
  await expect(panel).toBeVisible();
  await expect(panel.getByRole('tab', { name: 'Outputs' })).toHaveAttribute('aria-selected', 'true');
  // The stored width is the PREFERENCE: expanding shows 480 again.
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await expect(page.locator('#left-sidebar')).toHaveCSS('width', '480px');
  // Nothing extra was saved by the reload itself (the loaded document equals the stored one).
  await expect.poll(() => prefs.state.puts.at(-1)?.layout?.left_mode).toBe('expanded'); // the toggle before the reload was saved
  const putsBeforeReload = prefs.state.puts.length;
  await page.reload();
  await expect(page.locator('#left-sidebar')).toHaveCSS('width', '480px'); // expanded at the preference
  await page.waitForTimeout(600);
  expect(prefs.state.puts.length).toBe(putsBeforeReload); // the reload itself saved nothing
});

test('hidden is remembered, and showing it restores the last shown mode', async ({ page }) => {
  await mockShell(page);
  const prefs = await mockPreferences(page);
  await page.goto('/');
  await page.keyboard.press('Meta+b'); // → rail
  await page.keyboard.press('Meta+Shift+b'); // → hidden
  await expect(page.locator('#left-sidebar')).toHaveCount(0);
  await expect.poll(() => prefs.state.puts.length).toBeGreaterThanOrEqual(1);
  expect(lastPut(prefs.state).layout).toMatchObject({ left_mode: 'hidden', left_last_shown: 'rail' });
  await page.reload();
  await expect(page.locator('#left-sidebar')).toHaveCount(0);
  await page.keyboard.press('Meta+b'); // from hidden → last shown (rail)
  await expect(page.locator('#left-sidebar')).toHaveCSS('width', '67px');
});

test('offline: defaults, no saves, no browser storage', async ({ page, context }) => {
  await mockShell(page);
  await page.unrouteAll({ behavior: 'wait' }); // drops every route; the page-level stub is an init script and stays
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => route.abort());
  await page.addInitScript(() => { (window as unknown as { __stubPreferencePuts?: boolean }).__stubPreferencePuts = false; });
  let puts = 0;
  page.on('request', (req) => { if (req.url().includes('/api/ui/preferences') && req.method() === 'PUT') puts++; });
  await page.goto('/');
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await page.getByRole('button', { name: 'Toggle right sidebar' }).click();
  await page.waitForTimeout(800); // past the debounce
  expect(puts).toBe(0); // offline: the load failed, so nothing is attempted
  await expect(page.locator('#left-sidebar')).toHaveCSS('width', '67px'); // the in-memory change still applies
  expect(await page.evaluate(() => [localStorage.length, sessionStorage.length])).toEqual([0, 0]);
  expect(await page.evaluate(() => indexedDB.databases())).toEqual([]);
  expect(await context.cookies()).toEqual([]);
});

test('an action that races the load is kept — even one returned to the default: the arriving stored value never undoes it', async ({ page }) => {
  await mockShell(page);
  // The right panel's DEFAULT is docked (2782af7), so the stored value is the other one: the
  // user's final state below is docked — the default, but TOUCHED — and the arriving "closed"
  // must not undo it.
  const prefs = await mockPreferences(page, { layout: { left_mode: 'expanded', right_mode: 'closed' }, appearance: { theme: 'amber' } }, true);
  await page.goto('/');
  await expect.poll(() => prefs.state.gets).toBe(1); // the GET is pending
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click(); // → rail before the answer
  // Reversed before the answer: the right panel closed then reopened, a theme chosen then reset.
  await page.getByRole('button', { name: 'Toggle right sidebar' }).click();
  await page.getByRole('button', { name: 'Toggle right sidebar' }).click();
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await dialog.getByRole('radio', { name: /Violet/ }).click();
  await dialog.getByRole('button', { name: 'Reset appearance' }).click();
  await page.keyboard.press('Escape');
  prefs.release();
  await page.waitForTimeout(600);
  await expect(page.locator('#left-sidebar')).toHaveCSS('width', '67px'); // the rail (non-default) stays
  await expect(page.getByRole('complementary', { name: 'Session context' })).toBeVisible(); // docked stays docked against the stored "closed": "at default" ≠ "untouched"
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'signature'); // the reset stays a reset
  await expect.poll(() => prefs.state.puts.length).toBeGreaterThanOrEqual(1);
  expect(prefs.state.puts.find((put) => put.layout)?.layout).toMatchObject({ left_mode: 'rail', right_mode: 'docked' });
  expect(prefs.state.puts.find((put) => put.appearance)?.appearance).toMatchObject({ theme: 'signature' });
});

test('a change undone before the debounce fires is never sent; the debounce trails the LAST change', async ({ page }) => {
  await mockShell(page);
  const prefs = await mockPreferences(page);
  await page.goto('/');
  await expect.poll(() => prefs.state.gets).toBe(1);
  await page.waitForTimeout(300); // the load settled (nothing to save: the stored {} equals the defaults)
  const toggle = page.getByRole('button', { name: 'Toggle left sidebar' });
  await toggle.click();
  await toggle.click(); // back to expanded within the 400 ms window
  await page.waitForTimeout(900);
  expect(prefs.state.puts.length).toBe(0);
  // Trailing, not throttled: three toggles 250 ms apart (750 ms total — longer than the window) save once, 400 ms after the last.
  await toggle.click();
  await page.waitForTimeout(250);
  await toggle.click();
  await page.waitForTimeout(250);
  await toggle.click(); // rail, 250 ms ago: still inside the trailing window
  expect(prefs.state.puts.length).toBe(0);
  await expect.poll(() => prefs.state.puts.length, { timeout: 1500 }).toBe(1); // one trailing window after the last toggle
  expect(lastPut(prefs.state).layout.left_mode).toBe('rail');
});

test('a reversal while a PUT is in flight is sent after it: the daemon ends on the user\'s final state', async ({ page }) => {
  await mockShell(page);
  const prefs = await mockPreferences(page);
  await page.goto('/');
  await expect.poll(() => prefs.state.gets).toBe(1);
  await page.waitForTimeout(300);
  const toggle = page.getByRole('button', { name: 'Toggle left sidebar' });
  prefs.state.holdPuts = true;
  await toggle.click(); // → rail; its PUT is held (in flight)
  await expect.poll(() => prefs.state.puts.length).toBe(1);
  await expect(page.locator('#left-sidebar')).toHaveCSS('width', '67px');
  prefs.state.holdPuts = false;
  await toggle.click(); // back to expanded — equal to the CONFIRMED document, but not to the in-flight one
  await page.waitForTimeout(600); // past the debounce: the reversal waits behind the held PUT
  expect(prefs.state.puts.length).toBe(1);
  expect(prefs.state.stored?.layout).toBeUndefined(); // nothing committed yet (the GET only reserved an epoch)
  await prefs.releaseHeld(200); // the in-flight PUT commits "rail" …
  await expect.poll(() => prefs.state.puts.length).toBe(2); // … and the reversal follows at once …
  await expect.poll(() => (prefs.state.stored?.layout as Record<string, any> | undefined)?.left_mode).toBe('expanded'); // … so the daemon ends on the user's final state
  expect(lastPut(prefs.state).layout.left_mode).toBe('expanded');
  // Write order: the same epoch, a strictly greater seq — no clock involved.
  expect(lastPut(prefs.state).epoch).toBe(prefs.state.puts[0].epoch);
  expect(lastPut(prefs.state).seq).toBeGreaterThan(prefs.state.puts[0].seq);
});

test('a newer page outranks an older one whatever the clock: the reload reserved a higher epoch, and an old page\'s late write is stale @scenario:preferences.put-409', async ({ page, context }) => {
  await mockShell(page);
  const prefs = await mockPreferences(page);
  await page.goto('/');
  await expect.poll(() => prefs.state.gets).toBe(1);
  await page.waitForTimeout(300);
  const oldPage = page;
  // A second page (a "reload" in another tab) reserves the next epoch …
  const newPage = await context.newPage();
  await newPage.unrouteAll({ behavior: 'ignoreErrors' }).catch(() => {});
  await mockShell(newPage); // its own mocks (the shared fixture covers preferences)
  await newPage.addInitScript(() => { (window as unknown as { __stubPreferencePuts?: boolean }).__stubPreferencePuts = false; });
  await newPage.route((url) => url.pathname.startsWith('/api/ui/preferences'), (route) => {
    if (route.request().method() === 'GET') {
      prefs.state.gets++;
      const doc = { ...(prefs.state.stored ?? {}) };
      prefs.state.epoch = Math.max(prefs.state.epoch, Number((prefs.state.stored ?? {}).write_epoch ?? 0)) + 1; // NextEpoch
      doc.epoch = prefs.state.epoch;
      delete doc.seq;
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(doc) });
    }
    prefs.state.puts.push(route.request().postDataJSON() as Record<string, any>);
    return settle(prefs.state, route, route.request().postDataJSON() as Record<string, any>);
  });
  await newPage.goto('/');
  await newPage.waitForTimeout(400);
  await newPage.getByRole('button', { name: 'Toggle right sidebar' }).click(); // the newer page writes with epoch 2
  await expect.poll(() => prefs.state.puts.length).toBe(1);
  expect(prefs.state.puts[0].epoch).toBe(2); // the new page reserved the next epoch
  // The OLD page (epoch 1) writes afterwards — with a higher seq, it does not matter: stale.
  await oldPage.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await expect.poll(() => prefs.state.puts.length).toBe(2);
  expect(prefs.state.puts[1].epoch).toBe(1);
  expect((prefs.state.stored?.layout as Record<string, any>).right_mode).toBe('closed'); // the newer page's write stands (a toggle from the docked default)
  expect((prefs.state.stored?.layout as Record<string, any>).left_mode).toBe('expanded'); // the old page's "rail" was stale (409, silent) — not applied
  expect([prefs.state.stored?.write_epoch, prefs.state.stored?.write_seq]).toEqual([2, 1]);
  await newPage.close();
});

test('pagehide with a PUT in flight flushes a reversal to the confirmed state too (keepalive, a later seq)', async ({ page }) => {
  await mockShell(page);
  const prefs = await mockPreferences(page);
  await page.goto('/');
  await expect.poll(() => prefs.state.gets).toBe(1);
  await page.waitForTimeout(300);
  const toggle = page.getByRole('button', { name: 'Toggle left sidebar' });
  prefs.state.holdPuts = true;
  await toggle.click(); // → rail; its PUT is held (in flight)
  await expect.poll(() => prefs.state.puts.length).toBe(1);
  prefs.state.holdPuts = false;
  await toggle.click(); // back to expanded (= the confirmed document): nothing to flush by the OLD rule …
  await page.evaluate(() => { (window as unknown as { __stubPreferencePuts?: boolean }).__stubPreferencePuts = true; });
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pagehide')));
  // … but the in-flight PUT carries "rail": the flush goes out (keepalive, stubbed) so the daemon ends on expanded.
  await expect.poll(() => page.evaluate(() => (window as unknown as { __keepalivePuts?: number }).__keepalivePuts)).toBe(1);
  expect(prefs.state.puts.length).toBe(1); // the held PUT never took the network again; the flush was stubbed
  // The flush carries the user's FINAL document and a pair later than the held PUT's.
  const held = prefs.state.puts[0];
  const flush = (await stubbedPuts(page)).at(-1)!;
  expect(flush.keepalive).toBe(true);
  expect(flush.body).toMatchObject({ epoch: held.epoch, layout: { left_mode: 'expanded' } });
  expect(flush.body.seq).toBeGreaterThan(held.seq);
});

test('a drag saves the clamped preference at most twice per gesture and never a measured width', async ({ page }) => {
  await mockShell(page);
  const prefs = await mockPreferences(page);
  // Docked (≥ LEFT.dockAt, 801 since 2782af7 — 768 no longer docks), not compact (> 1000, where the
  // width is fixed), and narrow enough that the clamp binds below LEFT.max. The numbers come from
  // the rules, so a moved breakpoint cannot stale this again.
  const w = 1040;
  const prefsAt = (width: number) => computeLayout({ leftMode: 'expanded', leftWidth: LEFT.default, rightMode: 'docked', rightWidth: RIGHT.default }, width, null);
  await page.setViewportSize({ width: w, height: 800 });
  await page.goto('/');
  const sep = page.getByRole('separator', { name: 'Resize left sidebar' });
  await expect(sep).toHaveAttribute('aria-valuenow', String(LEFT.default));
  const box = (await sep.boundingBox())!;
  await page.mouse.move(box.x + 3, box.y + 200);
  await page.mouse.down();
  for (let i = 1; i <= 12; i++) await page.mouse.move(box.x + 3 + i * 30, box.y + 200, { steps: 2 }); // 12 moves → up to 620, clamped at 480
  await page.mouse.up();
  await expect(sep).toHaveAttribute('aria-valuenow', String(prefsAt(w).leftRange[1])); // capped by the window (the measured width)
  await expect.poll(() => prefs.state.puts.length).toBeGreaterThanOrEqual(1);
  await page.waitForTimeout(500);
  expect(prefs.state.puts.length).toBeLessThanOrEqual(2);
  expect(lastPut(prefs.state).layout.left_width).toBe(LEFT.max); // the preference, not the measured width
  expect(Object.keys(lastPut(prefs.state).layout).sort()).toEqual(['left_last_shown', 'left_mode', 'left_width', 'right_mode', 'right_tab', 'right_width']);
  expect(Object.keys(lastPut(prefs.state)).sort()).toEqual(['epoch', 'layout', 'seq']);
});

test('a pending save is flushed when the page goes away — as keepalive, even behind a PUT still in flight; a failed save is silent', async ({ page }) => {
  await mockShell(page);
  const prefs = await mockPreferences(page);
  await page.goto('/');
  // The stub is re-enabled for the keepalive flush, which bypasses network
  // interception (helpers.ts) and is counted on window.__keepalivePuts.
  await page.evaluate(() => { (window as unknown as { __stubPreferencePuts?: boolean }).__stubPreferencePuts = true; });
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pagehide')));
  await expect.poll(() => page.evaluate(() => (window as unknown as { __keepalivePuts?: number }).__keepalivePuts)).toBe(1); // flushed at once, not after the debounce
  await page.waitForTimeout(500);
  expect(await page.evaluate(() => (window as unknown as { __keepalivePuts: number }).__keepalivePuts)).toBe(1); // once, not again after the debounce
  // Behind an in-flight PUT: the first PUT is held (never answered), a
  // DIFFERENT change follows (the daemon's confirmed state is the defaults,
  // so undoing the first change would need no save at all), the page goes
  // away — the flush is still keepalive, and the older PUT is aborted so it
  // cannot overtake the newer document.
  await page.evaluate(() => { (window as unknown as { __stubPreferencePuts?: boolean }).__stubPreferencePuts = false; });
  prefs.state.holdPuts = true;
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await expect.poll(() => prefs.state.puts.length).toBe(1); // the held PUT reached the network (the first flush was stubbed, not sent)
  await page.getByRole('button', { name: 'Toggle right sidebar' }).click(); // a change while it is in flight
  await page.evaluate(() => { (window as unknown as { __stubPreferencePuts?: boolean }).__stubPreferencePuts = true; });
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pagehide')));
  await expect.poll(() => page.evaluate(() => (window as unknown as { __keepalivePuts?: number }).__keepalivePuts), { timeout: 3000 }).toBe(2);
  await page.waitForTimeout(500);
  expect(await page.evaluate(() => (window as unknown as { __keepalivePuts: number }).__keepalivePuts)).toBe(2);
  expect(prefs.state.puts.length).toBe(1); // the flush never took the network path
  // Both flushes carried the right document: the first the rail, the second (behind the held PUT) the current state …
  const bodies = await stubbedPuts(page);
  expect(bodies.map((b) => [b.keepalive, b.body.layout?.left_mode, b.body.layout?.right_mode])).toEqual([[true, 'rail', 'docked'], [true, 'expanded', 'closed']]); // the right panel starts docked; the toggle closes it
  const heldPut = prefs.state.puts[0];
  expect(bodies[1].body.epoch).toBe(heldPut.epoch); // … the page's epoch …
  expect(bodies[1].body.seq).toBeGreaterThan(heldPut.seq); // … and a seq later than the PUT it pre-empted
  await prefs.releaseHeld(200); // the daemon would still process the aborted PUT: its "rail" pair is OLDER than the flush → stale on the daemon (handler test), ignored here
  // A failing daemon: no error surface, the in-memory preference stands.
  await page.evaluate(() => { (window as unknown as { __stubPreferencePuts?: boolean }).__stubPreferencePuts = false; });
  prefs.state.holdPuts = false;
  prefs.state.putStatus = 500;
  await page.getByRole('button', { name: 'Toggle right sidebar' }).click(); // the right panel is closed after the flush; reopen it → the failed PUT
  await expect(page.getByRole('complementary', { name: 'Session context' })).toBeVisible(); // the in-memory preference stands
  await expect.poll(() => prefs.state.puts.length).toBe(2); // the failed PUT was sent …
  expect(lastPut(prefs.state).layout).toMatchObject({ left_mode: 'expanded', right_mode: 'docked' }); // … carrying the current state (the aborted 'rail' never won)
  await page.waitForTimeout(600); // … and handled (500) silently
  await expect(page.getByRole('alert')).toHaveCount(0);
  await expect(page.getByText(/disk full|io_error/)).toHaveCount(0);
  await expect(page.locator('#left-sidebar')).toHaveCSS('width', `${LEFT.default}px`);
});

test('an unknown theme slug falls back to the default; a null tab clears', async ({ page }) => {
  await mockShell(page);
  await mockPreferences(page, { appearance: { theme: 'retro-wave', scheme: 'dark' }, layout: { right_tab: null, right_mode: 'docked' } });
  await page.emulateMedia({ colorScheme: 'light' });
  await page.goto('/');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'graphite');
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark'); // the scheme is known and applies
  const panel = page.getByRole('complementary', { name: 'Session context' });
  await expect(panel.getByRole('tab', { name: 'Outputs' })).toHaveAttribute('aria-selected', 'true'); // null tab → the session default (Context for the quick chat)
});

test('unrelated preferences preserve an unavailable theme until the user replaces it', async ({ page }) => {
  await mockShell(page);
  const prefs = await mockPreferences(page, { appearance: { theme: 'retro-wave', scheme: 'dark' } });
  await page.goto('/');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'graphite');
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');

  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await expect.poll(() => prefs.state.puts.at(-1)?.layout?.left_mode).toBe('rail');
  expect(lastPut(prefs.state).appearance).toBeUndefined();

  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await dialog.getByRole('radio', { name: 'Light', exact: true }).click();
  await expect.poll(() => prefs.state.puts.at(-1)?.appearance?.scheme).toBe('light');
  expect(lastPut(prefs.state).appearance.theme).toBe('retro-wave');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'graphite');

  await dialog.getByRole('radio', { name: /Violet/ }).click();
  await expect.poll(() => prefs.state.puts.at(-1)?.appearance?.theme).toBe('violet');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'violet');
});

test('font and size save through Appearance without changing Layout', async ({ page }) => {
  await mockShell(page);
  const prefs = await mockPreferences(page, { appearance: { font_family: 'future-font' }, layout: { left_width: 320 } });
  await page.setViewportSize({ width: 960, height: 640 });
  await page.goto('/');
  await expect(page.locator('html')).toHaveAttribute('data-font-family', 'inter');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const settings = page.getByRole('dialog', { name: 'Settings', exact: true });
  const size = settings.getByRole('combobox', { name: 'Font size', exact: true });
  for (const [option, pixels] of [['small', 13], ['default', 14], ['large', 16], ['extra-large', 18]] as const) {
    await size.selectOption(option);
    await expect(page.locator('body')).toHaveCSS('font-size', `${pixels}px`);
    await size.click({ trial: true });
    await settings.getByRole('button', { name: 'Reset appearance' }).click({ trial: true });
  }
  await expect.poll(() => prefs.state.puts.at(-1)?.appearance?.font_family).toBe('future-font');
  await settings.getByRole('combobox', { name: 'Font', exact: true }).selectOption('geist');
  await expect.poll(() => page.evaluate(async () => {
    await document.fonts.load('500 18px Geist');
    return [...document.fonts].some((face) => face.family === 'Geist' && face.status === 'loaded');
  })).toBe(true);
  await expect.poll(() => prefs.state.puts.at(-1)?.appearance?.font_family).toBe('geist');
  expect(prefs.state.puts.every((put) => put.layout === undefined)).toBe(true);
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-font-family', 'geist');
  await expect(page.locator('body')).toHaveCSS('font-size', '18px');
  await page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('button', { name: 'Agents', exact: true }).click();
  await page.route('**/api/agents/setup/inspect', (route) =>
    route.fulfill({ json: { path: '/work/wards/demo', actions: ['create'], fingerprint: 'a'.repeat(64),
      has_instructions: false, local_only: false, locality_unknown: false } }));
  await page.getByRole('button', { name: 'Create agent', exact: true }).click();
  const creator = page.getByRole('form', { name: 'Create agent' });
  await creator.getByRole('button', { name: 'Detailed authoring' }).click();
  await expect(creator.getByRole('radio', { name: 'Default location' })).toBeChecked();
  await creator.getByRole('textbox', { name: 'Ward name' }).fill('release');
  await creator.getByRole('button', { name: 'Continue' }).click();
  await creator.getByRole('button', { name: 'Continue', exact: true }).click({ trial: true });
  await expect.poll(() => creator.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
  await creator.getByRole('button', { name: 'Cancel', exact: true }).click();
  await page.getByRole('button', { name: 'Discard changes', exact: true }).click();
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await settings.getByRole('button', { name: 'Reset appearance' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-font-family', 'inter');
  await expect(page.locator('body')).toHaveCSS('font-size', '14px');
  await expect.poll(() => prefs.state.stored?.layout).toEqual({ left_width: 320 });
});
