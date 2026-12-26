import { test, expect, type Page } from './helpers';

const stamp = '2026-12-15T00:00:00Z';
const session = { id: 'cards', agent: 'research', ward: 'fixture', title: 'Cards', type: 'research',
  status: 'completed', is_warden: false, created_at: stamp, updated_at: stamp };

async function setup(page: Page) {
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => route.fulfill({ status: 404, json: {} }));
  await page.route('**/api/models', (route) => route.fulfill({ json: { models: [] } }));
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [{ name: 'research', type: 'ward', ward: 'fixture' }] } }));
  await page.route((url) => url.pathname === '/api/sessions', (route) => route.fulfill({ json: { sessions: [session], truncated: false } }));
  await page.route('**/api/sessions/cards/state', (route) => route.fulfill({ json: { session } }));
}

function card(id: string, component: string, title: string, data: object) {
  return { message: { version: '1.0', createSurface: { surfaceId: id, catalogId: 'https://karta.local/ui/catalog/v1',
    components: [{ id: 'root', component: 'Column', children: ['block-1'] },
      { id: 'block-1', component, title, ...data }] } } };
}

test('saved agent cards share one renderer with readable data and a written fallback', async ({ page, pageErrors }) => {
  await setup(page);
  const cards = [
    card('msg-1', 'Sources', 'Research evidence', { columns: ['Source', 'Status'], rows: [['Report A', 'Recorded']] }),
    card('msg-2', 'Metrics', 'Portfolio Snapshot', { columns: ['Amount', 'As of'], rows: [['USD 4,200', '15 Dec UTC']] }),
    card('msg-3', 'Timeline', 'Match Recap', { columns: ['Time', 'Event'], rows: [['19:00 UTC', 'Final']] }),
    card('msg-4', 'Summary', 'WhatsApp Draft', { text: 'Hello, I’ll follow up tomorrow.' }),
    card('msg-5', 'ExternalWidget', 'Invalid card', { url: 'https://example.test/unknown' }),
  ];
  let assetRequests = 0;
  await page.route('https://example.test/**', (route) => { assetRequests++; return route.abort(); });
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => route.fulfill({ json: {
    messages: [{ id: 'msg-question', seq: 1, role: 'user', content: 'Show results', created_at: stamp },
      ...cards.map((surface, i) => ({ id: `msg-${i + 1}`, seq: i + 2, role: 'assistant', agent: 'research',
        content: `Written fallback ${i + 1}`, surface, created_at: stamp }))],
    next_cursor: 6, truncated: false,
  } }));
  await page.setViewportSize({ width: 960, height: 640 });
  await page.goto('/research/cards');
  await expect(page.getByRole('group', { name: 'Generated result' })).toHaveCount(4);
  await page.getByRole('region', {name:'Chat'}).getByText('Research evidence', { exact: true }).focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('cell', { name: 'Report A' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(960);
  await expect(page.getByRole('cell', { name: 'USD 4,200' })).toBeVisible();
  await expect(page.getByRole('cell', { name: 'Final' })).toBeVisible();
  await expect(page.getByText('Hello, I’ll follow up tomorrow.')).toBeVisible();
  await expect(page.getByText('Written fallback 5')).toBeVisible();
  expect(assetRequests).toBe(0);
  expect(pageErrors.messages).toEqual([]);
});

test('catalog previews locally and publishes a selected-agent draft', async ({ page }) => {
  await setup(page);
  let mutation: unknown;
  let previewRequest: unknown;
  let modelCalls = 0;
  await page.route((url) => url.pathname === '/api/chat/send', (route) => { modelCalls++; return route.abort(); });
  await page.route((url) => url.pathname === '/api/ui/components', (route) => {
    if (route.request().method() === 'POST') {
      mutation = route.request().postDataJSON();
      return route.fulfill({ json: { id: 'weekly-snapshot', generation: 1, revision: 1, retired: false, built_in: false } });
    }
    return route.fulfill({ json: { agents: [{ id: 'agent-identity', name: 'finance' }], layouts: [] } });
  });
  await page.route('**/api/ui/components/preview', (route) => {
    previewRequest = route.request().postDataJSON();
    return route.fulfill({ json: card('preview', 'Summary', 'Summary', { text: 'Local example preview' }) });
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('button', { name: 'Components', exact: true }).click();
  await expect(page.getByText('No matching layouts.')).toBeVisible();
  await page.getByRole('button', { name: 'New layout' }).click();
  await page.getByLabel('Name', { exact: true }).fill('Weekly Snapshot');
  await page.getByLabel('When agents should use it').fill('A weekly portfolio summary.');
  await page.getByRole('button', { name: 'Add block' }).click();
  await page.locator('details.block').nth(1).locator('summary').click();
  await page.locator('details.block').nth(1).getByLabel('Title', { exact: true }).fill('Background');
  await page.getByRole('button', { name: 'Move Background up' }).focus();
  await page.keyboard.press('Enter');
  await expect(page.locator('details.block').first().locator('summary')).toHaveText('Background');
  await page.getByLabel('Available to').selectOption('selected');
  await page.getByLabel('finance', { exact: true }).check();
  await page.getByRole('button', { name: 'Preview sample values' }).click();
  await expect(page.getByText('Local example preview')).toBeVisible();
  expect(previewRequest).toMatchObject({ layout: { blocks: [{ title: 'Background' }, { title: 'Summary' }] } });
  expect(modelCalls).toBe(0);
  await page.getByRole('button', { name: 'Publish', exact: true }).click();
  await expect(page.getByText('Published for new agent runs.')).toBeVisible();
  expect(mutation).toMatchObject({ id: 'weekly-snapshot', operation: 'publish', layout: { agent_ids: ['agent-identity'] } });
});

test('a stale catalog publish preserves the editor until the user reloads it', async ({ page }) => {
  await setup(page);
  const layout = { title: 'Match Recap', description: 'Preview a sports result.',
    blocks: [{ component: 'Summary', title: 'Result', input: 'summary' }] };
  let stale = false;
  await page.route((url) => url.pathname === '/api/ui/components', (route) => {
    if (route.request().method() === 'POST') {
      stale = true;
      return route.fulfill({ status: 409, json: { code: 'layout_conflict', message: 'Layout changed in another editor.' } });
    }
    return route.fulfill({ json: { agents: [], layouts: [{ id: 'match-recap',
      generation: stale ? 2 : 1, revision: stale ? 2 : 1, retired: false, built_in: false,
      published: { ...layout, title: stale ? 'Newer Match Recap' : layout.title },
    }] } });
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('button', { name: 'Components', exact: true }).click();
  await page.getByRole('button', { name: 'Match Recap Published' }).click();
  const name = page.getByLabel('Name', { exact: true });
  await name.fill('Draft Match Recap');
  await page.getByRole('button', { name: 'Publish', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Settings' }).getByRole('alert')).toHaveText('Layout changed in another editor.');
  await expect(name).toHaveValue('Draft Match Recap');
  await page.getByRole('button', { name: 'Reload saved layout' }).click();
  await expect(name).toHaveValue('Newer Match Recap');
});

test('visual cards show chart values, a marked local image and a sticker preview', async ({ page, pageErrors }) => {
  await setup(page);
  const blocks = [
    { id: 'block-1', component: 'Chart', title: 'ODI comparison', chart: { kind: 'line', unit: 'runs',
      labels: ['First ODI', 'Second ODI'], series: [{ name: 'Kohli', values: [42, 75] }, { name: 'Sharma', values: [62, 45] }] } },
    { id: 'block-2', component: 'Image', title: 'Scorecard', text: 'Verified reference',
      image: { alt: 'Match scorecard', pins: [{ x: .4, y: .5, label: 'Total runs in the top row' }] } },
    { id: 'block-3', component: 'Sticker', title: 'Suggested sticker', sticker: 'celebrate' },
  ];
  const surface = { message: { version: '1.0', createSurface: {
    surfaceId: 'msg-visual', catalogId: 'https://karta.local/ui/catalog/v2',
    components: [{ id: 'root', component: 'Column', children: blocks.map((block) => block.id) }, ...blocks],
  } } };
  const messages = [{ id: 'msg-question', seq: 1, role: 'user', content: 'Show results', created_at: stamp },
    { id: 'msg-visual', seq: 2, role: 'assistant', content: 'Written comparison', surface, created_at: stamp }];
  await page.route((url) => url.pathname === '/api/chat/messages', (route) =>
    route.fulfill({ json: { messages, next_cursor: 2, truncated: false } }));
  await page.route('**/api/chat/surface-images/msg-visual/block-2', (route) =>
    route.fulfill({ path: 'public/icon-192.png', contentType: 'image/png' }));
  await page.setViewportSize({ width: 960, height: 640 });
  await page.goto('/research/cards');
  const result = page.getByRole('group', { name: 'Generated result' });
  await expect(result.locator('polyline')).toHaveCount(2);
  await result.getByText('View data', { exact: true }).focus();
  await page.keyboard.press('Enter');
  await expect(result.getByRole('cell', { name: '75', exact: true })).toBeVisible();
  await expect(result.getByText('Total runs in the top row')).toBeVisible();
  await expect(result.getByRole('img', { name: 'Celebrate' })).toBeVisible();
  await result.getByRole('button', { name: 'Hide sticker' }).click();
  await expect(result.getByRole('img', { name: 'Celebrate' })).toHaveCount(0);
  await result.getByRole('button', { name: 'Show sticker' }).click();
  await expect(result.getByRole('img', { name: 'Celebrate' })).toBeVisible();
  await result.getByRole('button', { name: 'Open full size' }).click();
  const original = page.getByRole('dialog', { name: 'Scorecard original image' });
  await expect(original.getByRole('img', { name: 'Match scorecard' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(original).toBeHidden();
  await expect(page.getByText('Written comparison')).toBeVisible();
  expect(pageErrors.messages).toEqual([]);
});

test('a reusable chart layout previews its typed values in Settings', async ({ page }) => {
  await setup(page);
  let input: unknown;
  await page.route('**/api/ui/components', (route) => route.fulfill({ json: { agents: [], layouts: [] } }));
  await page.route('**/api/ui/components/preview', (route) => {
    input = route.request().postDataJSON();
    const preview = card('preview', 'Chart', 'Performance', {
      chart: { kind: 'bar', unit: 'runs', labels: ['First ODI'], series: [{ name: 'Player A', values: [42] }] },
    });
    preview.message.createSurface.catalogId = 'https://karta.local/ui/catalog/v2';
    return route.fulfill({ json: preview });
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('button', { name: 'Components', exact: true }).click();
  const types = page.getByRole('list', { name: 'Installed components' });
  await expect(types.getByRole('button', { name: 'Start with Image' })).toBeVisible();
  await expect(types.getByRole('button', { name: 'Start with Sticker' })).toBeVisible();
  await types.getByRole('button', { name: 'Start with Chart' }).click();
  const name = page.getByLabel('Name', { exact: true });
  await expect(name).toBeFocused();
  await name.fill('Performance');
  await page.getByLabel('When agents should use it').fill('Compare measured performance.');
  await page.locator('details.block').first().locator('summary').click();
  await expect(page.getByLabel('Block type')).toHaveValue('Chart');
  await page.getByLabel('Title', { exact: true }).fill('Performance');
  await page.getByRole('button', { name: 'Preview sample values' }).click();
  await expect(page.getByRole('group', { name: 'Generated result' }).locator('rect')).toHaveCount(1);
  expect(input).toMatchObject({ layout: { blocks: [{ component: 'Chart', title: 'Performance', input: 'chart' }] } });
  expect(JSON.parse((input as { sample_values: string }).sample_values)).toMatchObject({
    chart: { kind: 'bar', unit: 'runs', series: [{ values: [42, 61] }, { values: [35, 74] }] },
  });
  await page.getByRole('button', { name: 'Components', exact: true }).last().click();
  await expect(types.getByRole('button', { name: 'Start with Chart' })).toBeFocused();
  for (const kind of ['Image', 'Sticker']) {
    await types.getByRole('button', { name: `Start with ${kind}` }).click();
    await expect(name).toBeFocused();
    await page.locator('details.block').first().locator('summary').click();
    await expect(page.getByLabel('Block type')).toHaveValue(kind);
    await page.getByRole('button', { name: 'Components', exact: true }).last().click();
    await expect(types.getByRole('button', { name: `Start with ${kind}` })).toBeFocused();
  }

});

test('Quick Chat replays a manual carousel with the caption and full-size image for the selected slide', async ({ page }) => {
  await setup(page);
  const id = 'msg-quick-gallery';
  const images = [
    { id: 'block-1', component: 'Image', title: 'Option A', text: 'First photo', image: { alt: 'Front view' } },
    { id: 'block-2', component: 'Image', title: 'Option B', text: 'Second photo', image: { alt: 'Side view' } },
    { id: 'block-3', component: 'Image', title: 'Option C', text: 'Third photo', image: { alt: 'Rear view' } },
  ];
  const surface = { message: { version: '1.0', createSurface: {
    surfaceId: id, catalogId: 'https://karta.local/ui/catalog/v2',
    components: [{ id: 'root', component: 'Column', children: images.map((item) => item.id) }, ...images],
  } } };
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => route.fulfill({ json: { messages: [
    { id: 'msg-question', seq: 1, role: 'user', content: 'Show the options', created_at: stamp },
    { id, seq: 2, role: 'assistant', content: 'Written comparison', surface, created_at: stamp },
  ], next_cursor: 2, truncated: false } }));
  await page.route(`**/api/chat/surface-images/${id}/*`, (route) =>
    route.fulfill({ path: 'public/icon-192.png', contentType: 'image/png' }));
  await page.goto('/');
  await page.getByRole('button', { name: 'Quick Chat', exact: true }).click();
  const gallery = page.getByRole('region', { name: 'Image gallery' });
  await expect(gallery.getByText('1 of 3')).toBeVisible();
  const next = gallery.getByRole('button', { name: 'Next image' });
  await next.focus();
  await page.keyboard.press('ArrowRight');
  await expect(gallery.getByText('2 of 3')).toBeVisible();
  await expect(gallery.getByText('Second photo')).toBeVisible();
  await expect(gallery.getByText('First photo')).toHaveCount(0);
  await gallery.getByRole('button', { name: 'Show image 3: Option C' }).click();
  await expect(gallery.getByRole('button', { name: 'Show image 3: Option C' })).toHaveAttribute('aria-pressed', 'true');
  await gallery.getByRole('button', { name: 'Open full size' }).click();
  await expect(page.getByRole('dialog', { name: 'Option C original image' }).getByRole('img', { name: 'Rear view' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByText('Written comparison')).toBeVisible();
  await page.reload();
  await expect(gallery.getByText('1 of 3')).toBeVisible();
});
