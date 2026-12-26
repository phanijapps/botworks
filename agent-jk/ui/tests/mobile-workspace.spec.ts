import { test, expect } from './helpers';

test.use({ hasTouch: true });

test('narrow workspace keeps one full-width surface and all chat controls inside the viewport', async ({ page, preferencesDaemon }, testInfo) => {
  preferencesDaemon.stored = { epoch: 1, appearance: { theme: 'signature', scheme: 'light', font_family: 'inter' },
    layout: { left_mode: 'expanded', left_width: 205, right_mode: 'docked', right_width: 265, right_tab: 'outputs' } };
  const stamp = '2026-12-18T12:00:00Z';
  const session = { id: 'mobile', type: 'research', status: 'completed', title: 'A very long conversation title that needs truncating on a phone', agent: 'research', ward: 'local', created_at: stamp, updated_at: stamp };
  await page.route(url => url.pathname.startsWith('/api/') && !url.pathname.startsWith('/api/ui/preferences') && !url.pathname.endsWith('/draft'), route => route.fulfill({ status: 404, json: {} }));
  await page.route('**/api/models', route => route.fulfill({ json: { models: [{ provider: 'local', id: 'a-long-model-name-for-mobile' }] } }));
  await page.route('**/api/chat/default-model', route => route.fulfill({ json: { model: 'local/a-long-model-name-for-mobile' } }));
  await page.route('**/api/agents', route => route.fulfill({ json: { agents: [{ name: 'research', display_name: 'Research agent with a long name', type: 'ward', ward: 'local', model: 'local/a-long-model-name-for-mobile' }] } }));
  await page.route(url => url.pathname === '/api/sessions', route => route.fulfill({ json: { sessions: [session], truncated: false } }));
  await page.route('**/api/sessions/mobile/state', route => route.fulfill({ json: { session, executions: [] } }));
  await page.route('**/api/sessions/mobile/events', route => route.fulfill({ contentType: 'text/event-stream', body: 'event: replay_done\ndata: {}\n\n' }));
  await page.route(url => url.pathname === '/api/chat/messages', route => route.fulfill({ json: { messages: [
    { id: 'question', seq: 1, role: 'user', content: 'What should we book?', created_at: stamp },
    { id: 'answer', seq: 2, role: 'assistant', agent: 'research', content: '**Book Cedar Library.** It has a step-free entrance and room for the workshop.', created_at: stamp },
  ], next_cursor: 2, truncated: false } }));
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/research/mobile');
  await expect(page.getByText('Book Cedar Library.', { exact: true })).toBeVisible();
  const output = page.getByRole('button', { name: /Toggle right sidebar/ });
  const navigation = page.getByRole('button', { name: 'Toggle left sidebar' });
  const composer = page.locator('#composer-input');
  await expect(page.getByRole('button', {name:'Agent',exact:true})).toBeVisible();
  for (const width of [320, 360, 390, 600, 800]) {
    await page.setViewportSize({ width, height: 800 });
    await expect(page.locator('.left-panel,.right-panel')).toHaveCount(0);
    await expect(page.locator('.workspace-brand')).toBeHidden();
    await expect(output).toBeInViewport({ ratio: 1 });
    await expect(navigation).toBeInViewport({ ratio: 1 });
    await expect(page.getByRole('button', { name: 'Send message' })).toBeInViewport({ ratio: 1 });
    await expect(page.getByRole('button', { name: 'Agent', exact: true })).toBeInViewport({ratio:1});
    await expect(page.getByRole('button', { name: 'Skill', exact: true })).toBeInViewport({ratio:1});
    await expect(page.getByRole('combobox', { name: 'Chat model' })).toBeInViewport({ ratio: 1 });
    expect(await output.evaluate(button => button.scrollWidth <= button.clientWidth)).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.screenshot({ path: testInfo.outputPath(`chat-${width}.png`) });
  }
  await page.setViewportSize({ width: 844, height: 390 });
  await expect(page.locator('.left-panel,.right-panel')).toHaveCount(0);
  await expect(output).toBeInViewport({ ratio: 1 });
  await page.screenshot({ path: testInfo.outputPath('chat-landscape.png') });
  await page.setViewportSize({ width: 390, height: 844 });
  await composer.fill('Retain this draft');
  await output.click();
  const inspector = page.getByRole('dialog', { name: 'Session context' });
  await expect(inspector).toBeVisible();
  expect((await inspector.boundingBox())?.width).toBe(390);
  await inspector.getByRole('tab', { name: 'Log' }).click();
  await expect(inspector.getByRole('tabpanel', { name: 'Log' })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('log-phone.png') });
  await inspector.getByRole('button', { name: 'Close right sidebar' }).click();
  await expect(output).toBeFocused();
  await navigation.click();
  const drawer = page.getByRole('dialog', { name: 'Workspace navigation' });
  await expect(drawer).toBeVisible();
  await expect(drawer.locator('.drawer-brand-icon')).toBeVisible();
  await expect(drawer.locator('.drawer-brand-icon')).toHaveAttribute('src','/icon-192.png');
  expect((await drawer.boundingBox())?.width).toBe(390);
  await page.screenshot({ path: testInfo.outputPath('navigation-phone.png') });
  await drawer.getByRole('button', { name: 'Close navigation' }).click();
  await expect(navigation).toBeFocused();
  await expect(composer).toHaveValue('Retain this draft');
  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(page.locator('.left-panel,.right-panel')).toHaveCount(2);
});
