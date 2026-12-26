// workspace-themes evidence: every theme in light and dark, on the shell
// with a research session open, against the dev server with route mocks
// (no daemon, no tokens). Run from agent-jk/ui/: `node tests/_live/theme-shots.mjs`.
// Output: test-results/workspace-themes/<theme>-<scheme>.png
import { chromium } from '@playwright/test';
import { mkdir } from 'node:fs/promises';
import { THEMES } from '../../src/shared/styles/themes.ts';

const OUT = new URL('../../test-results/workspace-themes/', import.meta.url).pathname;
await mkdir(OUT, { recursive: true });
const NOW = '2026-11-28T09:00:00Z';
const base = 'http://127.0.0.1:9245';

async function mock(page) {
  // Registered FIRST: Playwright matches routes in reverse registration order.
  await page.route((url) => url.pathname.startsWith('/api/'), (r) => r.fulfill({ status: 200, contentType: 'application/json', body: '{}' }));
  await page.route((url) => url.pathname === '/api/models', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ provider: 'zai', id: 'glm-5.3' }, { provider: 'ollama', id: 'glm-4.7' }], refreshed_at: { zai: NOW } }) }));
  await page.route((url) => url.pathname === '/api/chat/default-model', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ model: 'zai/glm-5.3' }) }));
  await page.route('**/api/wards', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ vault_root: '/v', wards: [
    { name: 'stock-analysis', archetype: 'research', lint_status: 'clean', finding_count: 0, canonical_title: 'Stock Analysis', description: 'Equity research on NVDA vs AMD.' },
    { name: 'briefs', archetype: 'research', lint_status: 'clean', finding_count: 0, canonical_title: 'Briefs' },
  ] }) }));
  await page.route((url) => url.pathname === '/api/sessions', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ sessions: [
    { id: 'default', type: 'chat', status: 'completed', updated_at: NOW },
    { id: 'r-stock', type: 'research', title: 'Stock analysis', status: 'running', ward: 'stock-analysis', updated_at: NOW, run: 'running' },
    { id: 'r-cloud', type: 'research', status: 'created', title: 'Cloud Pricing', updated_at: NOW },
  ], truncated: false }) }));
  await page.route((url) => url.pathname === '/api/chat/messages', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [
    { id: 'u1', seq: 1, role: 'user', content: 'AMD vs NVIDIA — who holds the datacenter?', created_at: NOW },
    { id: 'a1', seq: 2, role: 'assistant', content: 'Pulling the filings first.', tool_calls: JSON.stringify([{ id: 'c1', function: { name: 'ward_use', arguments: JSON.stringify({ name: 'stock-analysis' }) } }]), created_at: NOW },
    { id: 't1', seq: 3, role: 'tool', tool_name: 'ward_use', tool_call_id: 'c1', content: 'ACTIVE WARD: stock-analysis', created_at: NOW },
    { id: 'a2', seq: 4, role: 'assistant', content: 'NVIDIA holds 90–98% of datacenter share; AMD gains in inference.', created_at: NOW },
  ], next_cursor: 4, truncated: false }) }));
  await page.route((url) => /^\/api\/sessions\/[^/]+\/state$/.test(url.pathname), (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ session: { id: 'r-stock', type: 'research', title: 'Stock analysis', status: 'running', ward: 'stock-analysis', updated_at: NOW }, executions: [], intent_analysis: { status: 'analyzed', primary_intent: 'comparative-research', complexity: 'M', step_budget: 8, approach: 'graph', ward_name: 'stock-analysis', recommended_skills: ['pdf'] } }) }));
  await page.route((url) => url.pathname === '/api/sessions/r-stock/events', (r) => r.fulfill({ status: 200, contentType: 'text/event-stream', body: [
    'event: ward_entered\ndata: ' + JSON.stringify({ id: 'w1', kind: 'ward_entered', text: '📁 entered stock-analysis', ward: { name: 'stock-analysis', action: 'use_existing' } }),
    'event: delegation_started\ndata: ' + JSON.stringify({ id: 'd1', kind: 'delegation_started', text: 'research-agent: market share estimates', delegation: { child_agent: 'research-agent', task: 'market share estimates', execution_id: 'x1' } }),
  ].join('\n\n') + '\n\n' }));
}

const browser = await chromium.launch();
for (const theme of THEMES) {
  for (const scheme of ['light', 'dark']) {
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, colorScheme: scheme, reducedMotion: 'reduce' });
    await mock(page);
    await page.goto(base + '/');
    await page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('button', { name: /Stock analysis/ }).click();
    await page.getByRole('complementary', { name: 'Session context' }).waitFor();
    await page.getByRole('button', { name: 'Settings', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
    await dialog.getByRole('radio', { name: new RegExp(theme.label) }).click();
    await dialog.getByRole('radio', { name: scheme === 'light' ? 'Light' : 'Dark', exact: true }).click();
    await page.waitForTimeout(250);
    await page.screenshot({ path: `${OUT}${theme.id}-${scheme}-settings.png` });
    await page.keyboard.press('Escape');
    await page.mouse.move(700, 500);
    await page.waitForTimeout(250);
    await page.screenshot({ path: `${OUT}${theme.id}-${scheme}.png` });
    await page.close();
  }
}
await browser.close();
console.log('screenshots in', OUT);
