import { test, expect } from './helpers';
import type { Page } from '@playwright/test';

// The transcript follows its content once the page is full — the reader at
// the bottom stays at the bottom as the reply (and its Thinking block) grow;
// a reader who scrolled up is never yanked back. The old rule keyed on
// `sessions.messages` and ran before layout: in the Karta window's engine
// (WebKitGTK) a new reply stayed below the fold, under the composer, and
// its Thinking block with it — the operator's "overflowing" report. The
// streaming case was proven in that engine with a live SSE fixture; this
// spec pins the rule with DOM growth, which is what the rule watches.

const para = 'A line of the reply that is long enough to make the thread grow as it arrives. ';
const reasoning = Array.from({ length: 40 }, (_, i) => `Reasoning step ${i + 1}: ${para}`).join('\n');
const rows = (() => { const out: unknown[] = []; let seq = 1; for (let i = 0; i < 9; i++) { out.push({ id: 'u' + i, seq: seq++, role: 'user', content: 'question ' + i, created_at: '2026-01-01T00:00:00Z' }); out.push({ id: 'a' + i, seq: seq++, role: 'assistant', content: para.repeat(4), created_at: '2026-01-01T00:00:01Z' }); } out.push({ id: 'u9', seq: seq++, role: 'user', content: 'go on', created_at: '2026-01-01T00:00:02Z' }); out.push({ id: 'a9', seq: seq++, role: 'assistant', content: para.repeat(6), reasoning, created_at: '2026-01-01T00:00:03Z' }); return out; })();

async function mockChat(page: Page) {
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: rows, next_cursor: 0, truncated: false }) });
    return route.fallback();
  });
  await page.route('**/api/models', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ provider: 'ollama', id: 'glm-5.3:cloud' }], refreshed_at: '2026-01-01T00:00:00Z' }) }));
  await page.route((url) => url.pathname.startsWith('/api/') && !url.pathname.endsWith('/messages') && !url.pathname.endsWith('/models'), (route) => route.fulfill({ status: 200, contentType: 'application/json', body: '{}' }));
}

const measure = (page: Page) => page.evaluate(() => {
  const sc = document.querySelector('.transcript') as HTMLElement;
  const arts = document.querySelectorAll('article');
  const r = arts[arts.length - 1].getBoundingClientRect();
  const ta = document.querySelector('textarea') as HTMLElement;
  return { atBottom: Math.abs(sc.scrollHeight - sc.scrollTop - sc.clientHeight) < 8, lastBottom: Math.round(r.bottom), transcriptBottom: Math.round(sc.getBoundingClientRect().bottom), composerTop: Math.round(ta.getBoundingClientRect().top), scrollTop: Math.round(sc.scrollTop), full: sc.scrollHeight > sc.clientHeight + 100 };
});

test('the transcript follows its content when full, and leaves a reader who scrolled up alone', async ({ page }) => {
  await mockChat(page);
  await page.goto('/');
  await expect(page.getByLabel('Assistant message')).toHaveCount(10);
  await page.waitForTimeout(400);
  let m = await measure(page);
  expect(m.full, 'the page is full').toBe(true);
  expect(m.atBottom, 'loaded at the bottom').toBe(true);
  expect(m.lastBottom).toBeLessThan(m.composerTop);

  // Open the Thinking block: the reply grows by a page; the reader at the bottom stays at the bottom.
  await page.getByLabel('Assistant message').last().locator('details.thinking summary').click();
  await page.waitForTimeout(400);
  m = await measure(page);
  expect(m.atBottom, 'the Thinking block opens without pushing the reply below the fold').toBe(true);
  expect(m.lastBottom).toBeLessThanOrEqual(m.transcriptBottom + 1);

  // Close it again (shrinks): still at the bottom.
  await page.getByLabel('Assistant message').last().locator('details.thinking summary').click();
  await page.waitForTimeout(400);
  m = await measure(page);
  expect(m.atBottom, 'still at the bottom after a shrink').toBe(true);

  // Scroll up to read; growth must NOT yank the reader back.
  await page.evaluate(() => { const sc = document.querySelector('.transcript') as HTMLElement; sc.scrollTop = Math.max(0, sc.scrollTop - 400); sc.dispatchEvent(new Event('scroll')); });
  await page.waitForTimeout(200);
  const before = await measure(page);
  expect(before.atBottom).toBe(false);
  await page.evaluate(() => { const arts = document.querySelectorAll('article'); (arts[arts.length - 1] as HTMLElement).appendChild(Object.assign(document.createElement('p'), { textContent: 'late content that grows the thread' })); });
  await page.waitForTimeout(400);
  const after = await measure(page);
  expect(after.scrollTop, 'a reader who scrolled up is not yanked to the bottom').toBe(before.scrollTop);
});
