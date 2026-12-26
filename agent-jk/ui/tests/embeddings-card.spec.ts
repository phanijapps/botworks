import { test, expect } from './helpers';

// The Semantic recall card is a runtime state, not a setting: it reads the
// daemon's health as soon as it exists — collapsed or not — again on every
// open, and every few seconds while the producer is not on. Before, it read
// only when expanded and its collapsed default said "off"; the producer
// initialises after the server starts listening, so a card that cached its
// first reading stayed wrong until a reload.
test('the semantic recall card follows the producer, not its first reading', async ({ page }) => {
  let producer = 'off';
  let reason = 'init_failed';
  let reads = 0;
  await page.route((url) => url.pathname === '/healthz', (route) => {
    reads++;
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ status: 'ok', service: 'zbotd', memory: { embeddings: { producer, reason, model: producer === 'on' ? 'BAAI/bge-small-en-v1.5' : '', pending: 0 } } }) });
  });
  await page.route((url) => url.pathname.startsWith('/api/') && !url.pathname.endsWith('/healthz'), (route) => route.fulfill({ status: 200, contentType: 'application/json', body: '{}' }));
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('button', { name: /^Advanced/ }).click();
  const card = page.locator('.capability-card').filter({ hasText: 'Semantic recall' });
  await expect(card).toBeVisible();
  // Collapsed, never clicked: it has read on its own and says what the producer says.
  await expect(card.locator('.badge')).toHaveText('off');
  expect(reads).toBeGreaterThan(0);

  // The producer turns on while the card is open: the card follows.
  producer = 'on';
  reason = '';
  await expect(card.locator('.badge')).toHaveText('on', { timeout: 12_000 }); // followed while collapsed, no click
  await card.getByRole('button').first().click();
  await expect(page.getByText('Producer').locator('..')).toContainText('on');
  await expect(page.getByText('BAAI/bge-small-en-v1.5').first()).toBeVisible();
  expect(reads).toBeGreaterThan(1);

  // Close and reopen Settings: a fresh read, not the cached one.
  producer = 'off';
  reason = 'cold_cache';
  const before = reads;
  await page.getByRole('button', { name: /Back to workspace/ }).click();
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('button', { name: /^Advanced/ }).click();
  await expect(card.locator('.badge')).toHaveText('off', { timeout: 10_000 });
  await expect(page.getByText('the embedding model is not fetched yet')).toBeVisible({ timeout: 10_000 });
  expect(reads).toBeGreaterThan(before);
});
