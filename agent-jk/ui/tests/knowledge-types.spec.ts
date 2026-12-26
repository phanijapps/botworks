import { expect, test } from './helpers' // the hermetic preferences daemon: a spec that skips the helpers reaches the LIVE daemon through the dev proxy;

// The Knowledge types card (Settings → Advanced) over the contract
// surface (knowledge-ontology D-O10; @scenario:knowledge.types for the
// web client): the registry by kind and status with definitions, the
// quota usage, a type's evidence (proposals, conflicts); accept with
// confirmation (a proposal, and a retired legacy name after review) with
// the daemon's updated row reloaded; a typed refusal (a protected root)
// shown with its reason, never swallowed.
const type = (over: Record<string, unknown>) => ({
  id: 'entity:tool',
  kind: 'entity',
  key: 'tool',
  name: 'tool',
  definition: 'Software or an instrument used to do work.',
  aliases: [],
  parent_key: '',
  status: 'accepted',
  origin: 'seed',
  support: 0,
  usage: 3,
  revision: 1,
  created_at: '2026-11-29T00:00:00Z',
  updated_at: '2026-11-29T00:00:00Z',
  ...over,
});

const editor = type({ id: 'entity:editor', key: 'editor', name: 'editor', definition: 'A text editor.', parent_key: 'tool', status: 'proposed', origin: 'proposal', support: 2, usage: 0 });
// the review loop the legacy definition promises: a retired name, offered Accept
const legacy = type({ id: 'entity:legacy_one', key: 'legacy_one', name: 'legacy_one', definition: 'Stored before the registry existed.', parent_key: 'other', status: 'retired', origin: 'legacy', support: 0, usage: 3 });

async function openCard(page: import('@playwright/test').Page, fixtures: unknown[], patch?: (status: number, body: unknown) => void) {
  // the list the card shows; the registry the card reads unfiltered (quota usage).
  // Copied: a PATCH mutates the rows (the reload reflects it) and the fixtures are shared module state.
  const types = fixtures.map((t) => ({ ...(t as object) })) as Record<string, unknown>[];
  await page.route((url) => url.pathname === '/api/knowledge/types' && !url.searchParams.has('cursor'), (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: types }) })
  );
  await page.route((url) => url.pathname.startsWith('/api/knowledge/types/'), (route) => {
    const id = decodeURIComponent(route.request().url().split('/api/knowledge/types/')[1]);
    if (route.request().method() === 'GET') {
      // the evidence: two sessions, one vote that counted and one that did not (and why)
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ type: types.find((t) => t.id === id) ?? type({}), proposals: [
        { type_id: id, session_id: 'sess-a', definition: 'A thing.', parent_key: '', valid: true, created_at: '2026-11-29T00:00:00Z' },
        { type_id: id, session_id: 'sess-b', definition: 'A thing.', parent_key: '', valid: false, reason: 'conflicts with pending entity:tool', created_at: '2026-11-29T00:00:01Z' },
      ] }) });
    }
    if (route.request().method() === 'PATCH') {
      if (patch) {
        patch(409, { code: 'protected_root', message: 'a seed root cannot be retired' });
        return route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ code: 'protected_root', message: 'a seed root cannot be retired' }) });
      }
      // the daemon answers with the updated row — and the list reflects it on reload
      const body = route.request().postDataJSON() as { action: 'accept' | 'retire' };
      const row = types.find((t) => t.id === id) as Record<string, unknown>;
      Object.assign(row, { status: body.action === 'accept' ? 'accepted' : 'retired', revision: 2 });
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(row) });
    }
    return route.fulfill({ status: 405 });
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await dialog.getByRole('button', { name: 'Advanced', exact: true }).click();
  await dialog.getByRole('button', { name: /Knowledge types/ }).click();
  return dialog.getByRole('button', { name: /Knowledge types/ }).locator('..');
}

test('@scenario:knowledge.types the registry with its definitions, the evidence, the quota, and a pending type accepted with confirmation', async ({ page }) => {
  const card = await openCard(page, [type({}), editor, legacy]);
  await expect(card.getByText('Software or an instrument used to do work.')).toBeVisible();
  await expect(card.getByText('A text editor.')).toBeVisible();
  await expect(card.getByText('a kind of tool')).toBeVisible();
  await expect(card.getByRole('button', { name: 'Retire', exact: true })).toHaveCount(0); // a seed root is never offered retirement (exact: "retired" is a status word)
  await expect(card.getByTestId('quota')).toHaveText('1 of 128 accepted types · 1 of 64 pending proposals'); // the quota usage, never silent caps
  // the evidence: every proposal with its session and why it did not count
  await card.getByRole('button', { name: /tool accepted/ }).click();
  await expect(card.getByText('sess-b')).toBeVisible();
  await expect(card.getByText(/did not count — conflicts with pending/)).toBeVisible();
  // a proposal is accepted with confirmation; the daemon's updated row is reloaded
  await card.getByRole('button', { name: 'Accept', exact: true }).first().click();
  await expect(card.getByRole('dialog', { name: 'Confirm the decision' })).toContainText('Accept editor as an accepted type?');
  await card.getByRole('button', { name: 'Confirm' }).click();
  await expect(card.getByRole('status').filter({ hasText: 'Accepted editor.' })).toBeVisible();
  await expect(card.getByTestId('quota')).toHaveText('2 of 128 accepted types · 0 of 64 pending proposals');
  // a retired legacy name: the review loop
  await card.locator('li').filter({ hasText: 'legacy_one' }).getByRole('button', { name: 'Accept' }).click();
  await card.getByRole('button', { name: 'Confirm' }).click();
  await expect(card.getByRole('status').filter({ hasText: 'Accepted legacy_one.' })).toBeVisible();
  await expect(card.getByTestId('quota')).toHaveText('3 of 128 accepted types · 0 of 64 pending proposals');
});

test('@scenario:knowledge.types a refused decision explains itself', async ({ page }) => {
  const card = await openCard(page, [type({}), type({ ...editor, status: 'accepted', origin: 'user', support: 3, usage: 1, revision: 4 })], () => {});
  await expect(card.getByRole('button', { name: 'Retire', exact: true })).toBeVisible();
  await card.getByRole('button', { name: 'Retire', exact: true }).click();
  await expect(card.getByRole('dialog', { name: 'Confirm the decision' })).toContainText('Retire editor?');
  await card.getByRole('button', { name: 'Confirm', exact: true }).click();
  await expect(card.getByRole('alert')).toContainText('a seed root cannot be retired'); // the daemon's reason, verbatim
});

for (const [what, status, body, hint] of [
  ['a configured token (401)', 401, { code: 'unauthorized', message: 'missing or wrong bearer token (server.api_token)' }, 'requires its API token for registry changes'],
  ['an exposed bind without a token (403 token_required)', 403, { code: 'token_required', message: 'an exposed daemon needs server.api_token' }, 'reachable beyond this computer without an API token'],
] as const) {
  test(`@scenario:knowledge.types a daemon that requires a token says so — ${what}`, async ({ page }) => {
    // the web client sends no bearer by design: the daemon's refusal is explained, never a bare status
    const card = await openCard(page, [type({}), editor], undefined);
    await page.route((url) => url.pathname.startsWith('/api/knowledge/types/') && url.pathname !== '/api/knowledge/types', (route) =>
      route.request().method() === 'PATCH'
        ? route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })
        : route.fallback(),
    );
    await card.getByRole('button', { name: 'Accept', exact: true }).first().click();
    await card.getByRole('button', { name: 'Confirm' }).click();
    await expect(card.getByRole('alert')).toContainText(hint);
    await expect(card.getByRole('status')).toHaveCount(0); // nothing is shown as accepted
  });
}

test('@scenario:knowledge.types a malformed answer is never shown as success', async ({ page }) => {
  // a 200 that is not a type row, and a 409 without a code: both are errors with the daemon's words
  const card = await openCard(page, [type({}), editor], undefined);
  await page.route((url) => url.pathname.startsWith('/api/knowledge/types/') && url.pathname !== '/api/knowledge/types', (route) =>
    route.request().method() === 'PATCH'
      ? route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ok: true }) })
      : route.fallback(),
  );
  // an ID-only 200 is still not a type row
  await page.route((url) => url.pathname.startsWith('/api/knowledge/types/') && url.pathname !== '/api/knowledge/types', (route) =>
    route.request().method() === 'PATCH'
      ? route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ id: 'entity:editor' }) })
      : route.fallback(),
  );
  await card.getByRole('button', { name: 'Accept', exact: true }).first().click();
  await card.getByRole('button', { name: 'Confirm' }).click();
  await expect(card.getByRole('alert')).toContainText("the daemon's answer was not the type decided on");
  await expect(card.getByRole('status')).toHaveCount(0);
  await page.unrouteAll({ behavior: 'wait' });
  await page.route((url) => url.pathname.startsWith('/api/knowledge/types/') && url.pathname !== '/api/knowledge/types', (route) =>
    route.request().method() === 'PATCH'
      ? route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ok: true }) })
      : route.fallback(),
  );
  await card.getByRole('button', { name: 'Accept', exact: true }).first().click();
  await card.getByRole('button', { name: 'Confirm' }).click();
  await expect(card.getByRole('alert')).toContainText("the daemon's answer was not the type decided on");
  await expect(card.getByRole('status')).toHaveCount(0);
  await page.unrouteAll({ behavior: 'wait' });
  await page.route((url) => url.pathname.startsWith('/api/knowledge/types/') && url.pathname !== '/api/knowledge/types', (route) =>
    route.request().method() === 'PATCH'
      ? route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ message: 'nope' }) })
      : route.fallback(),
  );
  await card.getByRole('button', { name: 'Accept', exact: true }).first().click();
  await card.getByRole('button', { name: 'Confirm' }).click();
  await expect(card.getByRole('alert')).toContainText('nope');
  await expect(card.getByRole('alert')).not.toContainText('unreachable');
  // a complete, valid row for ANOTHER type is not the decided type
  await page.unrouteAll({ behavior: 'wait' });
  await page.route((url) => url.pathname.startsWith('/api/knowledge/types/') && url.pathname !== '/api/knowledge/types', (route) =>
    route.request().method() === 'PATCH'
      ? route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(type({ id: 'entity:other_one', key: 'other_one', name: 'other_one', status: 'accepted' })) })
      : route.fallback(),
  );
  await card.getByRole('button', { name: 'Accept', exact: true }).first().click();
  await card.getByRole('button', { name: 'Confirm' }).click();
  await expect(card.getByRole('alert')).toContainText("the daemon's answer was not the type decided on");
  // an UNKNOWN 409 code is the daemon's message, never a typed refusal
  await page.unrouteAll({ behavior: 'wait' });
  await page.route((url) => url.pathname.startsWith('/api/knowledge/types/') && url.pathname !== '/api/knowledge/types', (route) =>
    route.request().method() === 'PATCH'
      ? route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ code: 'something_new', message: 'a reason from a newer daemon' }) })
      : route.fallback(),
  );
  await card.getByRole('button', { name: 'Accept', exact: true }).first().click();
  await card.getByRole('button', { name: 'Confirm' }).click();
  await expect(card.getByRole('alert')).toContainText('a reason from a newer daemon');
  await expect(card.getByRole('alert')).not.toContainText('Refused (');
});
