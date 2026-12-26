// workspace-panels 2.5 evidence: screenshots of the rail, a resized layout
// and a drawer against the dev server with route mocks (no daemon, no
// tokens). Run from agent-jk/ui/: `node tests/_live/workspace-shots.mjs`.
// Output: test-results/workspace-panels/*.png
import { chromium } from '@playwright/test';
import { mkdir } from 'node:fs/promises';

const OUT = new URL('../../test-results/workspace-panels/', import.meta.url).pathname;
await mkdir(OUT, { recursive: true });
const NOW = '2026-11-28T09:00:00Z';
const base = 'http://127.0.0.1:9245';

async function mock(page) {
  // Registered FIRST: Playwright matches routes in reverse registration
  // order, so the specific routes below win over this catch-all.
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
    { id: 'r-briefs', type: 'research', status: 'completed', ward: 'briefs', updated_at: NOW },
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
const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, colorScheme: 'dark' });
await mock(page);
await page.goto(base + '/');
await page.getByRole('navigation', { name: 'Workspace navigation' }).getByRole('button', { name: /Stock analysis/ }).click();
await page.getByRole('complementary', { name: 'Session context' }).waitFor();
await page.waitForTimeout(400);

// 1. The rail, with a ward icon's tooltip (hover) and the overlaid running badge.
await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
await page.getByRole('button', { name: 'stock-analysis — 1 session' }).hover();
await page.getByRole('tooltip').waitFor();
await page.waitForTimeout(300);
await page.screenshot({ path: OUT + 'rail-1440-dark.png' });

// 2. A resized layout at the two-panel docking width: preferences 480/560
//    set at 1440 (both fit), then the window narrows to 1280 — the left is
//    capped to 360, the right keeps 560, the centre keeps its 360 floor.
await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
await page.mouse.move(700, 500);
await page.keyboard.press('Escape');
const left = page.getByRole('separator', { name: 'Resize left sidebar' });
await left.focus();
await page.keyboard.press('End');
const right = page.getByRole('separator', { name: 'Resize right context panel' });
await right.focus();
await page.keyboard.press('End');
const width = (selector) => page.locator(selector).evaluate((el) => Math.round(el.getBoundingClientRect().width));
await page.waitForFunction(() => document.querySelector('#right-sidebar')?.getBoundingClientRect().width === 560);
await page.setViewportSize({ width: 1280, height: 800 });
await page.waitForFunction(() => document.querySelector('#left-sidebar')?.getBoundingClientRect().width === 360);
const measured = { left: await width('#left-sidebar'), centre: await width('.main-column'), right: await width('#right-sidebar') };
console.log('1280 widths', measured);
if (measured.left !== 360 || measured.right !== 560 || measured.centre !== 360) throw new Error('unexpected widths ' + JSON.stringify(measured));
await page.waitForTimeout(400);
await page.screenshot({ path: OUT + 'resized-1280-left360-right560-dark.png' });

// 3. Drawers below the docking widths (375×812): the left drawer, then the right.
await page.setViewportSize({ width: 375, height: 812 });
await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
await page.getByRole('dialog', { name: 'Workspace navigation' }).waitFor();
await page.waitForTimeout(300);
await page.screenshot({ path: OUT + 'drawer-left-375-dark.png' });
await page.keyboard.press('Escape');
await page.getByRole('button', { name: 'Toggle right sidebar' }).click();
await page.getByRole('dialog', { name: 'Session context' }).waitFor();
await page.waitForTimeout(300);
await page.screenshot({ path: OUT + 'drawer-right-375-dark.png' });

await browser.close();
console.log('screenshots in', OUT);
