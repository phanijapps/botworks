// @scenario:memory.proposals — the web side of the route the Go scenario
// proves against the real binary: the card lists what the dream left (a
// correction with the two records it cites, oldest first; a near-duplicate with
// the record it repeats), and every decision is one POST with the decision in
// the body. The routes are stubbed AFTER the shell's catch-all: the last
// registration wins, so these answer before the `{}`.

import { expect, test } from './helpers'; // the hermetic preferences daemon: a spec that skips the helpers reaches the LIVE daemon through the dev proxy
import type { Page } from '@playwright/test';

type Record = {
  id: string;
  content: string;
  created_at: string;
  confidence: number;
  status: 'active';
  tags: string[];
};

const rec = (id: string, content: string, created_at: string, tags: string[] = []): Record => ({ id, content, created_at, confidence: 0.5, status: 'active', tags });

async function stubShell(page: Page) {
  await page.route((url) => url.pathname === '/healthz', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ status: 'ok', memory: { embeddings: { producer: 'on', model: 'm', pending: 0, reason: '' } } }) })
  );
  await page.route((url) => url.pathname.startsWith('/api/') && !url.pathname.endsWith('/healthz'), (route) => route.fulfill({ status: 200, contentType: 'application/json', body: '{}' }));
}

async function openAdvanced(page: Page) {
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('button', { name: /^Advanced/ }).click();
}

test('@scenario:memory.proposals the dream’s proposals are listed with their evidence; apply, merge and dismiss each post one decision', async ({ page }) => {
  await stubShell(page);
  let corrections = [
    {
      record: rec('mem_c1', 'I work from the Paris office now.', '2026-12-20T10:00:00Z', ['dream:correction']),
      evidence: [rec('mem_old', 'Works from the Berlin office', '2026-03-01T09:00:00Z'), rec('mem_new', 'Works from the Paris office', '2026-11-01T09:00:00Z')],
    },
  ];
  let merges = [
    { record: rec('mem_newer', 'Reviews pull requests each morning', '2026-11-10T09:00:00Z', ['merge-candidate', 'duplicate-of:mem_older']), duplicate_of: rec('mem_older', 'Reviews pull requests every morning', '2026-03-10T09:00:00Z') },
  ];
  const decisions: { id: string; body: string }[] = [];
  await page.route((url) => url.pathname === '/api/memory/proposals', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ corrections, merges }) })
  );
  await page.route((url) => /\/api\/memory\/proposals\/[^/]+\/decide$/.test(url.pathname), async (route) => {
    const id = new URL(route.request().url()).pathname.split('/').at(-2) ?? '';
    const body = route.request().postData() ?? '';
    decisions.push({ id, body });
    const decision = (JSON.parse(body) as { decision: string }).decision;
    if (id === 'mem_c1') {
      corrections = []; // applied or dismissed: either way it leaves the listing
      if (decision === 'dismiss') return route.fulfill({ status: 200, contentType: 'application/json', body: 'null' });
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ...rec('mem_c1', 'I work from the Paris office now.', '2026-12-20T10:00:00Z', ['dream:correction', 'operator:applied']), supersedes: 'mem_old', confidence: 0.9 }) });
    }
    merges = [];
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ...rec('mem_newer', 'Reviews pull requests each morning', '2026-11-10T09:00:00Z'), mention_count: 2 }) });
  });

  await openAdvanced(page);
  const card = page.locator('.capability-card').filter({ hasText: 'Proposals' });
  // The badge counts what waits; the collapsed summary splits it by kind.
  await expect(card.locator('.badge')).toHaveText('2 waiting');
  await expect(card.locator('.card-summary')).toHaveText('1 correction · 1 merge');
  await card.getByRole('button', { name: /Proposals/ }).click();

  // A correction: the dream's text, then the two records it cites — the older
  // first, and marked as the one that ends.
  const correction = card.locator('li[data-kind="correction"]');
  await expect(correction.locator('.claim')).toHaveText('“I work from the Paris office now.”');
  const evidence = correction.locator('.evidence > li');
  await expect(evidence).toHaveCount(2);
  await expect(evidence.nth(0)).toContainText('Works from the Berlin office');
  await expect(evidence.nth(0)).toContainText('ends if applied');
  await expect(evidence.nth(1)).toContainText('Works from the Paris office');
  // A merge: the newer statement, then the one it repeats.
  const merge = card.locator('li[data-kind="merge"]');
  await expect(merge.locator('.claim')).toHaveText('Reviews pull requests each morning');
  await expect(merge.locator('.dup')).toContainText('Reviews pull requests every morning');

  // Apply the correction: one POST, the decision in the body, the outcome said,
  // and the listing reloaded — one proposal left.
  await correction.getByRole('button', { name: 'Apply correction' }).click();
  await expect(card.getByRole('status')).toHaveText(/Applied — the older statement is superseded/);
  await expect(card.locator('.badge')).toHaveText('1 waiting');
  expect(decisions[0]).toEqual({ id: 'mem_c1', body: JSON.stringify({ decision: 'apply' }) });

  // Merge the pair; then nothing is left to decide, and the card says so.
  await merge.getByRole('button', { name: 'Merge into this' }).click();
  await expect(card.getByRole('status')).toHaveText(/Merged — the older statement folded into the newer/);
  await expect(card.locator('.badge')).toHaveText('Nothing to decide');
  expect(decisions[1]).toEqual({ id: 'mem_newer', body: JSON.stringify({ decision: 'apply' }) });
  await expect(card.getByText('Nothing to decide. When a dream finds two records', { exact: false })).toBeVisible();
});

test('@scenario:memory.proposals a dismissed merge candidate posts dismiss; a refused decision is the daemon’s message, not a silence', async ({ page }) => {
  await stubShell(page);
  let merges = [{ record: rec('mem_newer', 'Reviews pull requests each morning', '2026-11-10T09:00:00Z', ['merge-candidate', 'duplicate-of:mem_older']), duplicate_of: rec('mem_older', 'Reviews pull requests every morning', '2026-03-10T09:00:00Z') }];
  const decisions: string[] = [];
  await page.route((url) => url.pathname === '/api/memory/proposals', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ corrections: [], merges }) }));
  await page.route((url) => /\/api\/memory\/proposals\/[^/]+\/decide$/.test(url.pathname), async (route) => {
    const body = route.request().postData() ?? '';
    decisions.push(body);
    if (JSON.parse(body).decision === 'dismiss') {
      merges = [];
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(rec('mem_newer', 'Reviews pull requests each morning', '2026-11-10T09:00:00Z')) });
    }
    return route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ code: 'invalid_input', message: 'record mem_newer is not an open proposal' }) });
  });
  await openAdvanced(page);
  const card = page.locator('.capability-card').filter({ hasText: 'Proposals' });
  await card.getByRole('button', { name: /Proposals/ }).click();
  await card.locator('li[data-kind="merge"]').getByRole('button', { name: 'Dismiss' }).click();
  await expect(card.getByRole('status')).toHaveText(/Dismissed — both statements stand/);
  expect(decisions[0]).toBe(JSON.stringify({ decision: 'dismiss' }));
  await expect(card.locator('.badge')).toHaveText('Nothing to decide');
});

test('@scenario:memory.proposals a refused decision is the daemon’s message, not a silence', async ({ page }) => {
  await stubShell(page);
  const merges = [{ record: rec('mem_newer', 'Reviews pull requests each morning', '2026-11-10T09:00:00Z', ['merge-candidate', 'duplicate-of:mem_older']), duplicate_of: rec('mem_older', 'Reviews pull requests every morning', '2026-03-10T09:00:00Z') }];
  await page.route((url) => url.pathname === '/api/memory/proposals', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ corrections: [], merges }) }));
  await page.route((url) => /\/api\/memory\/proposals\/[^/]+\/decide$/.test(url.pathname), (route) =>
    // The daemon refuses by name (another client decided it first); the proposal stays listed.
    route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ code: 'invalid_input', message: 'record mem_newer is not an open proposal' }) })
  );
  await openAdvanced(page);
  const card = page.locator('.capability-card').filter({ hasText: 'Proposals' });
  await card.getByRole('button', { name: /Proposals/ }).click();
  await card.locator('li[data-kind="merge"]').getByRole('button', { name: 'Merge into this' }).click();
  await expect(card.getByRole('alert')).toHaveText('record mem_newer is not an open proposal');
  await expect(card.locator('.badge')).toHaveText('1 waiting');
});
