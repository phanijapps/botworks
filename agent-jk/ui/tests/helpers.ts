import { test as base, expect } from '@playwright/test';

// The shared Playwright fixture: every spec gets a hermetic preferences
// daemon. The shell now loads and saves its layout/appearance over
// GET/PUT /api/ui/preferences; a spec that does not mock those paths would
// otherwise reach the LIVE daemon through the dev proxy and write test
// residue into the operator's ~/.zbot/ui/. The auto fixture
// answers {} to every GET and swallows every PUT unless the spec installs
// its own route for the path (routes registered later win).
export type PreferencesDaemon = { stored: Record<string, unknown> | null; puts: Record<string, any>[] };

// The page-error guard (17): every uncaught exception every page of a test
// raises is recorded, and afterEach fails that test naming the first —
// whatever its own assertions said. The suite's pass therefore means zero
// unhandled page errors. Vite 8 forwards browser errors to the dev
// server's terminal (Vite 6 did not); that log line is a convenience, never
// the check — the guard is the suite's own. Console errors are not page
// errors and are not counted.
export type PageErrors = { messages: string[] };

export const test = base.extend<{ preferencesDaemon: PreferencesDaemon; pageErrors: PageErrors }>({
  pageErrors: [async ({ context }, use) => {
    const state: PageErrors = { messages: [] };
    const listen = (page: import('@playwright/test').Page) => {
      // The whole message, capped: Svelte's errors lead with a code line
      // (each_key_duplicate) and the detail — the key, the indexes — follows.
      page.on('pageerror', (err) => state.messages.push(String(err.message).slice(0, 600)));
    };
    // Pages the fixture order may already have created, and every later one.
    context.pages().forEach(listen);
    context.on('page', listen);
    await use(state);
  }, { auto: true }],
  preferencesDaemon: [async ({ context }, use) => {
    const state: PreferencesDaemon = { stored: null, puts: [] };
    // Every preference PUT is stubbed INSIDE the page by default, counted
    // on window.__prefPuts (keepalive ones also on __keepalivePuts; every
    // stubbed body on window.__prefBodies). Two
    // reasons: Chromium's keepalive requests after pagehide bypass EVERY
    // network-level interception (page.route and context.route alike), and
    // a spec that unroutes its mocks mid-test (or reloads within the 400 ms
    // debounce) would otherwise reach the live daemon through the dev proxy
    // and write test residue into the operator's ~/.zbot/ui/ —
    // observed, timing-dependent under parallel workers. Installed at the
    // CONTEXT level so every page of a test (auxiliary pages included) gets
    // it; a spec that needs the network path (ui-preferences.spec's
    // stateful mock) opts its pages back in with
    // `window.__stubPreferencePuts = false` from a later init script.
    await context.addInitScript(() => {
      const original = window.fetch.bind(window);
      const w = window as unknown as { __prefPuts: number; __keepalivePuts: number; __prefBodies: { body: unknown; keepalive: boolean }[]; __stubPreferencePuts?: boolean };
      w.__prefPuts = 0;
      w.__keepalivePuts = 0;
      w.__prefBodies = []; // every stubbed PUT body, in order (keepalive ones flagged)
      window.fetch = ((input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
        if ((init?.method ?? 'GET').toUpperCase() === 'PUT' && /\/api\/sessions\/[^/]+\/draft$/.test(url) && init?.keepalive) {
          const draft = JSON.parse(String(init.body ?? '{}'));
          return Promise.resolve(new Response(JSON.stringify({ ...draft, revision: (draft.revision ?? 0) + 1 }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
        }
        const isPrefPut = (init?.method ?? 'GET').toUpperCase() === 'PUT' && url.includes('/api/ui/preferences');
        if (isPrefPut && w.__stubPreferencePuts !== false) {
          w.__prefPuts++;
          let body: unknown = null;
          try { body = typeof init?.body === 'string' ? JSON.parse(init.body) : null; } catch { /* the test asserts on it */ }
          w.__prefBodies.push({ body, keepalive: !!init?.keepalive });
          if (init?.keepalive) w.__keepalivePuts++;
          return Promise.resolve(new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } }));
        }
        return original(input, init);
      }) as typeof fetch;
    });
    // The fallback daemon for the GET (and any PUT a spec lets through at
    // the network level): context-wide, so auxiliary pages are hermetic
    // too; a spec's own page route for the path wins over it.
    await context.route((url) => url.pathname.startsWith('/api/ui/preferences'), (route) => {
      if (route.request().method() === 'GET') {
        return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(state.stored ?? {}) });
      }
      state.puts.push(route.request().postDataJSON());
      return route.fulfill({ status: 200, contentType: 'application/json', body: route.request().postData() ?? '{}' });
    });
    // Account discovery remains hermetic unless a spec supplies its own status.
    await context.route(url => url.pathname === "/api/model-accounts/chatgpt", route => route.fulfill({json:{available:false,reason:"runtime_not_ready",accounts:[]}}));
    // Quick Chat now consumes the same timeline for context estimates.
    await context.route(url => url.pathname === '/api/sessions/default/events', route =>
      route.fulfill({ contentType: 'text/event-stream', body: 'event: replay_done\ndata: {}\n\n' }));
    const drafts = new Map<string, { text: string; revision: number }>();
    await context.route(url => /\/api\/sessions\/[^/]+\/draft$/.test(url.pathname), async route => {
      const path = new URL(route.request().url()).pathname;
      const current = drafts.get(path) ?? { text: '', revision: 0 };
      if (route.request().method() !== 'PUT') return route.fulfill({ json: current });
      const input = route.request().postDataJSON();
      if (input.revision !== current.revision) return route.fulfill({ status: 409, json: {} });
      const draft = { text: input.text, revision: current.revision + 1 };
      drafts.set(path, draft);
      return route.fulfill({ json: draft });
    });
    await use(state);
  }, { auto: true }],
});

test.afterEach(async ({ pageErrors }, testInfo) => {
  if (pageErrors.messages.length === 0) return;
  const first = pageErrors.messages[0];
  throw new Error(`page error guard: ${pageErrors.messages.length} uncaught exception(s) in this test's page(s) — first: ${first} (${testInfo.file}:${testInfo.line})`);
});

export { expect };
export type { Page, Locator, JSHandle, BrowserContext } from '@playwright/test';
