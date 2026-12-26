import { test, expect, type Page } from './helpers';

// Streamed chat (POST /api/chat/send → SSE). Route-mocked: the full SSE
// body arrives in one fulfill — progressive per-event flushing is proven
// at the backend (per-event flush tests) and the parser handles chunked
// arrival by construction; this suite pins the UI contract: deltas render
// live, the Thinking block behaves, the terminal exchange reconciles the
// transcript to persisted truth, and the a11y contract holds.

async function mockChat(page: Page, messages: unknown[] = []) {
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages, next_cursor: 0, truncated: false }) });
    }
    return route.fallback();
  });
  await page.route('**/api/sessions/default/state', route => route.fulfill({ status: 404, json: {} }));
  await page.route((url) => url.pathname === '/api/sessions', route => route.fulfill({ json: { sessions: [], truncated: false } }));
  // Catalog + default-model: the header picker needs both offline.
  await page.route('**/api/models', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ provider: 'zai', id: 'glm-5.3' }], refreshed_at: { zai: '2026-11-20T10:00:00Z' } }) }),
  );
  await page.route((url) => url.pathname === '/api/chat/default-model', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ model: 'zai/glm-5.3' }) }),
  );
}

function sse(events: string[]): string {
  return events.join('\n\n') + '\n\n';
}

// Stateful stream+transcript mock: the transcript is empty until the
// stream's terminal exchange fires, then it holds the persisted rows —
// mirroring the daemon's truth timeline.
async function mockStream(page: Page, exchangeMessages: unknown[], error?: unknown) {
  let delivered = false;
  await page.route('**/api/chat/send', (route) => {
    delivered = true;
    const events = [
      'event: chat_delta\ndata: {"kind":"reasoning","text":"secret thoughts"}',
      'event: chat_delta\ndata: {"kind":"content","text":"the answer"}',
      'event: chat_exchange\ndata: ' +
        JSON.stringify({ messages: exchangeMessages, end_cursor: exchangeMessages.length, error }),
    ];
    const body = events.join('\n\n') + '\n\n';
    return route.fulfill({ status: 200, contentType: 'text/event-stream', body });
  });
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const messages = delivered ? exchangeMessages : [];
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages, next_cursor: 0, truncated: false }) });
  });
}

for (const phase of ['before acceptance', 'during generation', 'after persistence', 'malformed terminal', 'failed reconciliation']) {
  test(`one submission with ${phase}`, async ({ page }) => {
    const rows = [
      { id: 'u1', seq: 1, role: 'user', content: 'question', created_at: '2026-01-01T00:00:00Z' },
      { id: 'i1', seq: 2, role: 'assistant', content: '', tool_calls: '[{"id":"c1"}]', created_at: '2026-01-01T00:00:01Z' },
      { id: 'a1', seq: 3, role: 'assistant', content: 'persisted answer', created_at: '2026-01-01T00:00:02Z' },
    ];
    let posts = 0;
    let reads = 0;
    await mockChat(page);
    await page.route('**/api/chat/send', (route) => {
      posts++;
      if (phase === 'before acceptance' || phase === 'after persistence') return route.abort();
      const events = ['event: chat_delta\ndata: {"kind":"content","text":"partial"}'];
      if (phase === 'malformed terminal') events.push('event: chat_exchange\ndata: {}');
      if (phase === 'failed reconciliation') {
        events.push('event: chat_exchange\ndata: ' + JSON.stringify({ messages: rows, end_cursor: 3 }));
      }
      return route.fulfill({ contentType: 'text/event-stream', body: sse(events) });
    });
    await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
      if (route.request().method() === 'POST') {
        posts++;
        return route.fulfill({ status: 500, json: { code: 'duplicate' } });
      }
      const after = Number(new URL(route.request().url()).searchParams.get('after_seq'));
      if (posts) reads++;
      if (phase === 'failed reconciliation' && reads === 1) return route.abort();
      const end = !posts || phase === 'before acceptance' ? 0 : phase === 'during generation' && reads === 1 ? 2 : 3;
      // Replay the same user row on both pages to exercise cursor deduplication.
      return route.fulfill({ json: { messages: rows.slice(0, end), next_cursor: Math.max(after, end), truncated: false } });
    });
    await page.goto('/');
    const input = page.getByRole('textbox', { name: 'Message Botworks' });
    await input.fill('question');
    await input.press('Enter');
    if (phase !== 'failed reconciliation') await expect(page.getByText(/Check the transcript before sending again/)).toBeVisible();
    if (phase !== 'before acceptance') {
      await expect(page.getByLabel('Assistant message').last()).toContainText('persisted answer');
      await expect(page.getByRole('button', { name: 'Copy message' })).toHaveCount(2);
    }
    await expect(page.getByLabel('Assistant is responding')).toHaveCount(0);
    expect(posts).toBe(1);
    expect(reads).toBeGreaterThanOrEqual(phase === 'during generation' || phase === 'failed reconciliation' ? 2 : 1);
  });
}

test('a late durable answer wakes a disconnected Quick Chat after the recovery reads', async ({ page }) => {
  await mockChat(page);
  await page.addInitScript(() => {
    const Source = window.EventSource;
    window.EventSource = class extends Source {
      constructor(url: string | URL, options?: EventSourceInit) {
        super(url, options);
        if (String(url).endsWith('/api/sessions/default/events')) {
          window.addEventListener('fixture:answer', () => {
            this.dispatchEvent(new MessageEvent('session', { data: JSON.stringify({ id: 'late', kind: 'session', execution_id: 'exec-root-default' }) }));
          });
        }
      }
    };
  });
  let posts = 0;
  let finished = false;
  const rows = [
    { id: 'u1', seq: 1, role: 'user', content: 'slow question', created_at: '2026-01-01T00:00:00Z' },
    { id: 'a1', seq: 2, role: 'assistant', content: 'late reply', created_at: '2026-01-01T00:00:01Z' },
  ];
  await page.route('**/api/chat/send', route => {
    posts++;
    return route.abort();
  });
  await page.route((url) => url.pathname === '/api/chat/messages', route => {
    if (route.request().method() === 'POST') posts++;
    const end = finished ? 2 : posts ? 1 : 0;
    return route.fulfill({ json: { messages: rows.slice(0, end), next_cursor: end, truncated: false } });
  });
  await page.goto('/');
  const input = page.getByRole('textbox', { name: 'Message Botworks' });
  await input.fill('slow question');
  await input.press('Enter');
  await expect(page.getByText(/Check the transcript before sending again/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Copy message' })).toHaveCount(1);
  finished = true;
  await page.evaluate(() => window.dispatchEvent(new Event('fixture:answer')));
  await expect(page.getByLabel('Assistant message')).toContainText('late reply');
  await expect(page.getByRole('button', { name: 'Copy message' })).toHaveCount(2);
  expect(posts).toBe(1);
});

test('streamed reply reconciles to the persisted transcript', async ({ page }) => {
  const rows = [
    { id: 'u1', seq: 1, role: 'user', content: 'hi', created_at: '2026-01-01T00:00:00Z' },
    { id: 'a1', seq: 2, role: 'assistant', content: 'the answer', reasoning: 'secret thoughts', created_at: '2026-01-01T00:00:01Z' },
  ];
  await mockChat(page);
  await mockStream(page, rows);
  await page.goto('/');
  await page.getByRole('textbox', { name: 'Message Botworks' }).fill('hi');
  await page.getByRole('textbox', { name: 'Message Botworks' }).press('Enter');

  // The terminal exchange reconciles to the PERSISTED transcript.
  await expect(page.getByLabel('Assistant message').last()).toContainText('the answer', { timeout: 5000 });
  await expect(page.getByRole('button', { name: 'Copy message' })).toHaveCount(2);
  // The optimistic stream view is gone (no duplicate bubbles).
  await expect(page.getByLabel('Assistant is responding')).toHaveCount(0);
});

test('reasoning is persisted and viewable as an expandable thinking block', async ({ page }) => {
  const rows = [
    { id: 'u1', seq: 1, role: 'user', content: 'q', created_at: '2026-01-01T00:00:00Z' },
    { id: 'a1', seq: 2, role: 'assistant', content: 'the answer', reasoning: 'secret thoughts', created_at: '2026-01-01T00:00:01Z' },
  ];
  await mockChat(page);
  await mockStream(page, rows);
  await page.goto('/');
  await page.getByRole('textbox', { name: 'Message Botworks' }).fill('q');
  await page.getByRole('textbox', { name: 'Message Botworks' }).press('Enter');
  const bubble = page.getByLabel('Assistant message').last();
  await expect(bubble).toContainText('the answer', { timeout: 5000 });
  // Expandable after: the Thinking block exists, collapsed by default.
  const thinking = bubble.locator('details.thinking');
  await expect(thinking).toHaveCount(1);
  await expect(thinking.getByText('secret thoughts')).not.toBeVisible();
  await thinking.locator('summary').click();
  await expect(thinking.getByText('secret thoughts')).toBeVisible();
});

test('the composer ray continues from reasoning through the end of the streamed reply', async ({ page }) => {
  await mockChat(page);
  await page.addInitScript(() => {
    const fetchOriginal = window.fetch.bind(window);
    window.fetch = (input, init) => {
      const url = new URL(input instanceof Request ? input.url : String(input), location.href);
      if (url.pathname !== '/api/chat/send') return fetchOriginal(input, init);
      performance.mark('dispatch');
      const encoder = new TextEncoder();
      const stream = new ReadableStream({
        start(controller) {
          const push = (event: Event) => {
            const { kind, payload } = (event as CustomEvent).detail;
            controller.enqueue(encoder.encode(`event: ${kind}\ndata: ${JSON.stringify(payload)}\n\n`));
            if (kind === 'chat_exchange') {
              window.removeEventListener('fixture:chat', push);
              controller.close();
            }
          };
          window.addEventListener('fixture:chat', push);
        },
      });
      return Promise.resolve(new Response(stream, { headers: { 'Content-Type': 'text/event-stream' } }));
    };
  });

  await page.goto('/');
  await page.locator('#composer-input').fill('Verify a slow reply');
  const send = page.getByRole('button', { name: 'Send message' });
  await send.evaluate(button => button.addEventListener('click', () => performance.mark('submit'), { once: true, capture: true }));
  await send.click();
  const ray = page.locator('.composer-run-ray');
  const reply = page.getByLabel('Assistant is responding');
  const emit = (kind: string, payload: object) => page.evaluate((detail) => {
    window.dispatchEvent(new CustomEvent('fixture:chat', { detail }));
  }, { kind, payload });
  await expect(ray).toBeVisible();
  await emit('chat_delta', { kind: 'reasoning', text: 'Thinking sample.' });
  await expect(reply).toContainText('Thinking sample.');
  await ray.evaluate((node) => { node.getAnimations()[0].currentTime = 5_000; });
  await emit('chat_delta', { kind: 'content', text: 'The reply keeps streaming.' });
  await expect(reply).toContainText('The reply keeps streaming.');
  const submitMs = await page.evaluate(() => performance.measure('submit to dispatch', 'submit', 'dispatch').duration);
  expect(submitMs).toBeGreaterThanOrEqual(0);
  console.log('UI submit to dispatch (ms)', submitMs);
  await expect(ray).toBeVisible();
  await emit('chat_exchange', { messages: [], end_cursor: 0 });
  await expect(page.locator('.composer-run-border')).toHaveCount(0);
});

test('copies individual prompts and Markdown replies, and keeps code-only copy', async ({ page, context }) => {
  const prompt = 'Compare the two options.\nKeep it short.';
  const answer = 'Use **A**. See [the notes](https://example.com/notes).\n\n```text\nproof\n```';
  const reasoning = 'This text stays in Thinking.';
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await mockChat(page, [
    { id: 'u1', seq: 1, role: 'user', content: prompt, created_at: '2026-01-01T00:00:00Z' },
    { id: 'a1', seq: 2, role: 'assistant', content: answer, reasoning, created_at: '2026-01-01T00:00:01Z' },
  ]);
  await page.setViewportSize({ width: 390, height: 720 });
  await page.goto('/');
  const user = page.getByRole('article', { name: 'Your message' });
  const reply = page.getByRole('article', { name: 'Assistant message' });
  const clipboard = () => page.evaluate(() => navigator.clipboard.readText());

  await user.getByRole('button', { name: 'Copy message' }).click();
  await expect(user.getByRole('status')).toHaveText('Message copied');
  expect(await clipboard()).toBe(prompt);

  await reply.getByText('Thinking', { exact: true }).click();
  const copy = reply.getByRole('button', { name: 'Copy message' });
  await copy.focus();
  await page.keyboard.press('Enter');
  await expect(copy).toBeFocused();
  await expect(reply.getByRole('status')).toHaveText('Message copied');
  expect(await clipboard()).toBe(answer);

  await reply.getByRole('button', { name: 'Copy code' }).click();
  await expect(reply.getByRole('button', { name: 'Copy code' })).toHaveText('Copied');
  expect(await clipboard()).toBe('proof\n');
});

test('reports a blocked message copy and supports copying when the Clipboard API is absent', async ({ page, context }) => {
  const prompt = 'Keep this text on the clipboard.';
  await mockChat(page, [{ id: 'u1', seq: 1, role: 'user', content: prompt, created_at: '2026-01-01T00:00:00Z' }]);
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.goto('/');
  const user = page.getByRole('article', { name: 'Your message' });
  const copy = user.getByRole('button', { name: 'Copy message' });
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { configurable: true, value: {
    writeText: async () => { throw new DOMException('Denied', 'NotAllowedError'); },
  } }));
  await copy.click();
  await expect(user.getByRole('status')).toHaveText('Could not copy message');

  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined }));
  await copy.focus();
  await page.keyboard.press('Enter');
  await expect(copy).toBeFocused();
  await expect(user.getByRole('status')).toHaveText('Message copied');
  const copied = await page.evaluate(() => {
    Reflect.deleteProperty(navigator, 'clipboard');
    return navigator.clipboard.readText();
  });
  expect(copied).toBe(prompt);
});

test('a11y: working and streaming regions are aria-busy', async ({ page }) => {
  await mockChat(page);
  // A send that never answers: the pending bubble is aria-busy.
  // A handler that never resolves (and never fulfills) leaves the fetch
  // pending — documented Playwright behavior for hanging handlers.
  await page.route('**/api/chat/send', async () => {
    await new Promise(() => {});
  });
  await page.goto('/');
  await page.getByRole('textbox', { name: 'Message Botworks' }).fill('x');
  await page.getByRole('textbox', { name: 'Message Botworks' }).press('Enter');
  const working = page.getByLabel('Assistant is working');
  await expect(working).toBeVisible({ timeout: 5000 });
  await expect(working).toHaveAttribute('aria-busy', 'true');
  await expect(working.getByRole('button', { name: 'Copy message' })).toHaveCount(0);
  await expect(page.getByRole('article', { name: 'Your message, sending' }).getByRole('button', { name: 'Copy message' })).toHaveCount(0);
});

test('typed failure rides the terminal exchange and surfaces the error banner @scenario:chat.stream.provider-failure', async ({ page }) => {
  const rows = [{ id: 'u1', seq: 1, role: 'user', content: 'hi', created_at: '2026-01-01T00:00:00Z' }];
  await mockChat(page);
  await mockStream(page, rows, { reason: 'unreachable', message: 'provider unreachable' });
  await page.goto('/');
  await page.getByRole('textbox', { name: 'Message Botworks' }).fill('hi');
  await page.getByRole('textbox', { name: 'Message Botworks' }).press('Enter');
  await expect(page.getByRole('alert')).toContainText('provider unreachable', { timeout: 5000 });
  // The user row reconciled; no assistant row exists.
  await expect(page.getByLabel('Your message').last()).toContainText('hi');
  await expect(page.getByLabel('Assistant message')).toHaveCount(0);
});
