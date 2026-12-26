import { test, expect, type Page } from './helpers';
import type { components } from '../src/shared/api/schema';

const now = '2025-05-22T12:00:00Z';
const session = { id: 'default', type: 'chat', status: 'completed', updated_at: now };
const known = (value: number) => ({ status: 'known' as const, value });
const counts = (input: number, output: number, cached: number) => ({
  input: known(input), output: known(output), cached: known(cached), uncached: known(input - cached),
});
const last = { usage: counts(83855, 5218, 51712), duration_ms: 66740, provider_requests: 8, tool_count: 9 };
const usage: components['schemas']['ChatUsage'] = {
  last_response: last, current_conversation: last.usage, historical_usage: counts(1530023, 68454, 51712),
};
const rows: components['schemas']['ChatMessage'][] = [
  { id: 'u1', seq: 1, role: 'user', content: 'What did we learn about the Harbor project?', created_at: now },
  { id: 'a1', seq: 2, role: 'assistant', content: 'The saved findings from May 20, corrected on May 22, put the launch in July.', created_at: now },
];

async function fixture(page: Page, data: components['schemas']['ChatUsage'] | undefined = usage) {
  let current = data;
  let messages: components['schemas']['ChatMessage'][] = [...rows];
  if (data === usage) {
    messages = [rows[0]];
    for (let i = 0; i < 6; i++) {
      const calls = Array.from({ length: i === 0 ? 4 : 1 }, (_, j) => ({
        id: `c${i}-${j}`, type: 'function', function: { name: 'bash', arguments: '{"command":"karta help"}' },
      }));
      messages.push({ id: `intent-${i}`, seq: messages.length + 1, role: 'assistant', content: '', tool_calls: JSON.stringify(calls), created_at: now });
      for (const call of calls) {
        messages.push({ id: call.id, seq: messages.length + 1, role: 'tool', tool_call_id: call.id, tool_name: 'bash', content: 'Fixture result', created_at: now });
      }
    }
    messages.push({ ...rows[1], seq: messages.length + 1 });
  }
  await page.route('**/api/models', route => route.fulfill({ json: { models: [{ provider: 'local', id: 'fixture' }] } }));
  await page.route('**/api/chat/default-model', route => route.fulfill({ json: { model: 'local/fixture' } }));
  await page.route(url => url.pathname === '/api/sessions', route => route.fulfill({ json: { sessions: [session], truncated: false } }));
  await page.route('**/api/sessions/default/state', route => route.fulfill({ json: {
    session, chat_usage: current, executions: [{ id: 'exec-root-default', role: 'root', agent: 'root', status: 'completed',
      tokens_in: 1530023, tokens_out: 68454, started_at: now, finished_at: '2025-05-22T12:01:06.740Z' }],
  } }));
  await page.route(url => url.pathname === '/api/chat/messages', route => {
    if (route.request().method() === 'DELETE') {
      messages = [];
      current = { current_conversation: counts(0, 0, 0), historical_usage: counts(1446168, 63236, 0) };
      return route.fulfill({ status: 204 });
    }
    return route.fulfill({ json: { messages, next_cursor: messages.length, truncated: false } });
  });
  await page.goto('/');
  await expect(page.getByLabel('Your message')).toBeVisible();
  const panel = page.getByRole('complementary', { name: 'Session context' });
  if (!await panel.count()) await page.getByRole('button', { name: 'Toggle right sidebar' }).click();
  await panel.getByRole('tab', { name: 'Log' }).click();
  return panel.getByRole('tabpanel', { name: 'Log' });
}

test('Quick Chat separates one response from current and historical spending', async ({ page }) => {
  const log = await fixture(page);
  const response = log.getByRole('region', { name: 'Last response' });
  await expect(response).toContainText('Input 83,855');
  await expect(response).toContainText('Cached 51,712');
  await expect(response).toContainText('Uncached 32,143');
  await expect(response).toContainText('Output 5,218');
  await expect(response).toContainText('8 model requests · 9 tool calls');
  await expect(response.getByLabel('Response duration')).toHaveText('66.7s');
  await expect(log.getByRole('region', { name: 'Current conversation' })).toContainText('Input 83,855 · Output 5,218');
  await expect(log.getByRole('region', { name: 'Historical usage' })).toContainText('Input 1,530,023 · Output 68,454');
  await expect(log.getByText(/1\.5M prompt tokens/)).toHaveCount(0);
  if (process.env.CHAT_USAGE_SHOTS) await page.screenshot({ path: process.env.CHAT_USAGE_SHOTS + '/quick-chat-usage.png', animations: 'disabled' });
});

test('clear drops the response and keeps history when a stale read arrives', async ({ page }) => {
  const before = { ...usage, historical_usage: counts(1446168, 63236, 0) };
  const log = await fixture(page, before);
  await expect(log.getByRole('region', { name: 'Last response' })).toBeVisible();
  // The send's final state read is in flight when the clear succeeds.
  let release!: () => void;
  const stale = new Promise<void>(resolve => { release = resolve; });
  let sent = false;
  let held = false;
  await page.route('**/api/chat/send', route => {
    sent = true;
    return route.fulfill({ contentType: 'text/event-stream', body: 'event: chat_exchange\ndata: {"messages":[],"end_cursor":2}\n\n' });
  });
  await page.route('**/api/sessions/default/state', async route => {
    if (!sent || held || route.request().resourceType() !== 'fetch') return route.fallback();
    held = true;
    await stale;
    await route.fulfill({ json: { session, chat_usage: before } });
  });
  await page.locator('#composer-input').fill('Follow up');
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect.poll(() => held).toBe(true);
  await page.getByLabel('Conversation actions').click();
  await page.getByRole('button', { name: 'Clear conversation' }).click();
  await page.getByRole('alertdialog', { name: 'Clear conversation' }).getByRole('button', { name: 'Clear everything' }).click();
  await expect(log.getByRole('region', { name: 'Last response' })).toHaveCount(0);
  await expect(log.getByRole('region', { name: 'Current conversation' })).toContainText('Input 0 · Output 0');
  await expect(log.getByRole('region', { name: 'Historical usage' })).toContainText('Input 1,446,168 · Output 63,236');
  release();
  await expect(log.getByRole('region', { name: 'Last response' })).toHaveCount(0);
  if (process.env.CHAT_USAGE_SHOTS) await page.screenshot({ path: process.env.CHAT_USAGE_SHOTS + '/quick-chat-cleared.png', animations: 'disabled' });
});

test('unavailable cache data and partial usage are explicit', async ({ page }) => {
  const partial = { ...last.usage, cached: { status: 'unavailable' as const }, uncached: { status: 'unavailable' as const } };
  const log = await fixture(page, { ...usage, last_response: { ...last, usage: partial },
    current_conversation: { ...partial, input: { status: 'partial', value: 83855 } } });
  await expect(log.getByRole('region', { name: 'Last response' })).toContainText('Cached Unavailable · Uncached Unavailable');
  await expect(log.getByRole('region', { name: 'Current conversation' })).toContainText('83,855 (partial)');
});
