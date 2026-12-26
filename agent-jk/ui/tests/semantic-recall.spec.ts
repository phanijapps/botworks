import { expect, test } from './helpers' // the hermetic preferences daemon: a spec that skips the helpers reaches the LIVE daemon through the dev proxy;

// The Semantic recall card (Settings → Advanced) shows the memory
// embeddings producer's state from the daemon's health
// (memory-recall-embeddings D-E1; @scenario:health.memory-embeddings for
// the web client): off with the reason and the command, on with the model
// and the pending count, and an honest "unknown" for an older daemon.
const health = (memory?: unknown) => ({
  service: 'zbotd',
  status: 'ok',
  version: 'test',
  ...(memory ? { memory } : {}),
});

async function openCard(page: import('@playwright/test').Page, body: unknown) {
  await page.route((url) => url.pathname === '/healthz', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
  );
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await dialog.getByRole('button', { name: 'Advanced', exact: true }).click();
  await dialog.getByRole('button', { name: /Semantic recall/ }).click();
  return dialog.getByRole('button', { name: /Semantic recall/ }).locator('..');
}

test('@scenario:health.memory-embeddings off: the cold cache is named with the command that fixes it', async ({ page }) => {
  const card = await openCard(
    page,
    health({ embeddings: { producer: 'off', reason: 'cold_cache', model: 'BAAI/bge-small-en-v1.5', pending: 1049 } })
  );
  await expect(card.getByRole('button', { name: /Semantic recall/ })).toContainText('off');
  await expect(card.getByText('the embedding model is not fetched yet')).toBeVisible();
  await expect(card.getByText(/zbot daemon setup/)).toBeVisible();
  await expect(card.getByText('1049')).toBeVisible();
});

test('@scenario:health.memory-embeddings on: the model and the pending count', async ({ page }) => {
  const card = await openCard(
    page,
    health({ embeddings: { producer: 'on', reason: '', model: 'BAAI/bge-small-en-v1.5', pending: 0 } })
  );
  await expect(card.getByRole('button', { name: /Semantic recall/ })).toContainText('on');
  await expect(card.getByText('BAAI/bge-small-en-v1.5').first()).toBeVisible();
  await expect(card.getByText(/zbot daemon setup/)).toHaveCount(0);
});

test('an older daemon that omits the state is reported as unknown, never guessed', async ({ page }) => {
  const card = await openCard(page, health());
  await expect(card.getByRole('button', { name: /Semantic recall/ })).toContainText('unknown');
  await expect(card.getByText(/does not report the memory producer/)).toBeVisible();
});
