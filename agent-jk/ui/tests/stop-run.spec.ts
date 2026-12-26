import { test, expect, type Page } from './helpers';

const stamp = '2026-12-14T12:00:00Z';
const personal = {
  id: 'personal', type: 'research', agent: 'project-notes', title: 'Project Notes',
  status: 'created', created_at: stamp, updated_at: stamp, is_warden: false,
};
const other = { ...personal, id: 'other', agent: undefined, title: 'Other chat' };

async function fixture(page: Page) {
  const runtime = { id: undefined as string | undefined, status: '', staleRoster: false, busy: false, unavailable: false };
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => {
    if (new URL(route.request().url()).pathname.startsWith('/api/ui/preferences')) return route.fallback();
    return route.fulfill({ status: 404, json: {} });
  });
  await page.route('**/api/models', route => route.fulfill({json:{models:[{provider:'local',id:'fixture',chat_capability:'chat'}]}}));
  await page.route('**/api/chat/default-model', route => route.fulfill({json:{model:'local/fixture'}}));
  await page.route('**/api/agents', (route) => route.fulfill({
    json: { agents: [{ name: 'project-notes', display_name: 'Project Notes', type: 'ward', ward: 'notes' }] },
  }));
  await page.route((url) => url.pathname === '/api/sessions', (route) => route.fulfill({
    json: { sessions: [{ ...personal, run: runtime.staleRoster ? 'running' : undefined }, other], truncated: false },
  }));
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'POST') return route.fallback();
    return route.fulfill({ json: { messages: [], next_cursor: 0, truncated: false } });
  });
  await page.route('**/api/sessions/*/state', (route) => {
    const selected = route.request().url().endsWith('/personal/state') ? personal : other;
    if (selected === personal && runtime.unavailable) return route.abort();
    return route.fulfill({ json: {
      session: selected,
      run_busy: selected === personal && (runtime.busy || !!runtime.id),
      cancellable_run_id: selected === personal ? runtime.id : undefined,
      executions: selected === personal && runtime.status ? [{
        id: 'exec-root-personal', role: 'root', agent: personal.agent, status: runtime.status,
        tokens_in: 0, tokens_out: 0, started_at: stamp,
      }] : [],
    } });
  });
  return runtime;
}

for (const quick of [false, true]) {
test(`${quick ? 'Quick Chat command' : 'Research'} agent preview arrives before release and reconciles once`, async ({ page }) => {
  const runtime = await fixture(page);
  const session = quick ? 'default' : personal.id;
  const execution_id = `exec-root-${session}`;
  const user = { id: 'goal-1', role: 'user', content: 'Organize the notes', seq: 1, execution_id, created_at: stamp };
  const final = { ...user, id: 'reply-1', role: 'assistant', seq: 2, content: 'First fragment, confirmed.' };
  let rows: (typeof user)[] = [];
  let release!: () => void;
  const gate = new Promise<void>(resolve => { release = resolve; });
  let requests = 0;
  await page.addInitScript(() => {
    class Stream extends EventTarget {
      onopen?: () => void;
      onerror?: () => void;
      constructor() {
        super();
        Object.assign(window, { answerStream: this });
        queueMicrotask(() => {
          this.onopen?.();
          this.dispatchEvent(new Event('replay_done'));
        });
      }
      close() {}
    }
    Object.assign(window, { EventSource: Stream });
  });
  const emit = (kind: string, data: object = {}) => page.evaluate(({ kind, data }) => {
    const source = (window as unknown as { answerStream: EventTarget & { onerror: () => void; onopen: () => void } }).answerStream;
    if (kind === 'disconnect') source.onerror();
    else if (kind === 'reconnect') source.onopen();
    else source.dispatchEvent(new MessageEvent(kind, { data: JSON.stringify(data) }));
  }, { kind, data });
  const frame = { session_id: session, execution_id, timestamp: '2026-12-14T12:00:00.000000002Z' };
  const start = { ...frame, kind: 'session', text: 'goal: Organize the notes', id: 'start' };
  const delta = { ...frame, kind: 'chat_delta', id: 'delta', agent_answer: { goal_message_id: user.id, content: 'First fragment' } };
  await page.route((url) => url.pathname === '/api/chat/messages' || url.pathname === '/api/chat/send', async (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ json: { messages: rows, next_cursor: rows.length, truncated: false } });
    }
    requests++;
    rows = [user];
    runtime.status = 'running';
    await emit('session', start);
    await emit('agent_step', { ...frame, id: 'step', kind: 'agent_step', text: 'engine: final synthesis' });
    await emit('chat_delta', { ...delta, timestamp: '2026-12-14T12:00:00.000000001Z', agent_answer: { goal_message_id: 'old-goal', content: 'Stale answer' } });
    await emit('chat_delta', delta);
    await gate;
    rows = [user, final];
    runtime.status = 'completed';
    await emit('session', { ...start, id: 'end', text: 'run completed' });
    if (quick) {
      return route.fulfill({ contentType: 'text/event-stream', body: 'event: chat_exchange\ndata: ' + JSON.stringify({ messages: rows, end_cursor: 2 }) + '\n\n' });
    }
    return route.fulfill({ json: { messages: rows, end_cursor: 2 } });
  });
  await page.goto(quick ? '/' : '/research/personal');
  await page.locator('#composer-input').fill(quick ? '$fixture ' + user.content : user.content);
  await page.getByRole('button', { name: 'Send message' }).click();
  const preview = page.getByRole('article', { name: 'Assistant is responding' });
  try {
    await expect(preview).toHaveText('First fragment');
    await expect(page.locator('[data-message-id="reply-1"]')).toHaveCount(0);
    await emit('chat_delta', { ...delta, session_id: 'other', agent_answer: { ...delta.agent_answer, content: 'First fragment from elsewhere' } });
    await expect(preview).toHaveText('First fragment');
    await emit('disconnect');
    await expect(preview).toHaveCount(0);
    await emit('reconnect');
    await emit('session', start);
    await emit('chat_delta', delta);
    await emit('replay_done');
    await expect(preview).toHaveCount(0);
    await emit('chat_delta', delta);
    await expect(preview).toHaveText('First fragment');
  } finally {
    release();
  }
  await expect(page.locator('[data-message-id="reply-1"]')).toHaveCount(1);
  await emit('chat_delta', delta);
  await expect(preview).toHaveCount(0);
  await expect(page.getByText(final.content, { exact: true })).toHaveCount(1);
  expect(requests).toBe(1);
});
}

test('a legacy running row cannot show Stop in a fresh agent chat', async ({ page }) => {
  const runtime = await fixture(page);
  runtime.staleRoster = true;
  runtime.status = 'running';
  await page.goto('/research/personal');
  await expect(page.locator('#composer-input')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Stop run', exact: true })).toHaveCount(0);
  await expect(page.locator('.composer-run-border')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Send message' })).toBeVisible();
});

test('a busy session without a cancellable attempt keeps the draft until admission is idle', async ({ page }) => {
  const runtime = await fixture(page);
  runtime.busy = true;
  runtime.status = 'running';
  await page.goto('/research/personal');
  await page.locator('#composer-input').fill('A new message');
  await expect(page.getByRole('button', { name: 'Run in progress' })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Send message' })).toHaveCount(0);
  await page.locator('#composer-input').press('Enter');
  await expect(page.locator('#composer-input')).toHaveValue('A new message');
  runtime.busy = false;
  runtime.status = 'completed';
  await expect(page.getByRole('button', { name: 'Send message' })).toBeEnabled();
});

test('Stop follows engine admission and termination while the submit response is still pending', async ({ page }) => {
  const runtime = await fixture(page);
  let releaseSend!: () => void;
  const response = new Promise<void>((resolve) => { releaseSend = resolve; });
  let sent = false;
  await page.route((url) => url.pathname === '/api/chat/messages', async (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    sent = true;
    await response;
    return route.fulfill({ json: { messages: [], end_cursor: 0 } });
  });
  await page.goto('/research/personal');
  await page.locator('#composer-input').fill('Organize the notes');
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect.poll(() => sent).toBe(true);
  const stop = page.getByRole('button', { name: 'Stop run', exact: true });
  const ray = page.locator('.composer-run-ray');
  await expect(ray).toBeVisible();
  const originalLap = await ray.elementHandle();
  await expect(stop).toHaveCount(0);
  await expect(page.getByRole("button", {name:"Starting run"})).toBeDisabled();
  await expect(page.getByRole("button", {name:"Send message"})).toHaveCount(0);
  runtime.id = 'first';
  runtime.status = 'running';
  await expect(stop).toBeEnabled();
  await expect(page.getByRole('button', {name:'Send message'})).toHaveCount(0);
  await expect(page.getByRole('button', {name:'Send update'})).toHaveCount(0);
  let updates = 0;
  await page.route('**/api/sessions/personal/steer', route => {
    updates++;
    expect(route.request().postDataJSON()).toEqual({text:'Include the summary',run_id:'first'});
    return route.fulfill({json:{queued:true}});
  });
  await page.locator('#composer-input').fill('Include the summary');
  const update = page.getByRole('button', {name:'Send update'});
  await expect(update).toBeEnabled();
  await update.click();
  await expect.poll(() => updates).toBe(1);
  await expect(update).toHaveCount(0);
  expect(await originalLap?.evaluate((node) => node.isConnected)).toBe(true);
  await page.getByRole('button', { name: 'Working display options' }).click();
  await expect(page.getByRole('button', { name: 'Pause composer animation' })).toBeFocused();
  runtime.id = undefined;
  runtime.status = 'interrupted';
  await expect(stop).toHaveCount(0);
  await expect(page.locator('.composer-run-border')).toHaveCount(0);
  await expect(page.locator('#composer-input')).toBeFocused();
  await expect(page.getByRole('button', { name: 'Send message' })).toBeDisabled();
  releaseSend();
});

test('an external start keeps moving, supports pause, and reopens with a static border', async ({ page }) => {
  const runtime = await fixture(page);
  const firstSnapshot = page.waitForResponse('**/api/sessions/personal/state');
  await page.goto('/research/personal');
  await firstSnapshot;
  await expect(page.locator('#composer-input')).toBeVisible();
  runtime.id = 'scheduled';
  runtime.status = 'running';
  const border = page.locator('.composer-run-border');
  const ray = page.locator('.composer-run-ray');
  await expect(ray).toBeVisible();
  await expect(ray).toHaveCSS('animation-duration', '4.6s');
  await expect(ray).toHaveCSS('animation-iteration-count', 'infinite');
  await expect(border).toHaveCSS('pointer-events', 'none');
  await expect.poll(() => ray.evaluate((node) => node.getAnimations()[0]?.effect?.getComputedTiming().currentIteration),
    { timeout: 7_000 }).toBeGreaterThanOrEqual(1);
  await page.getByRole('button', { name: 'Working display options' }).click();
  await page.getByRole('button', { name: 'Pause composer animation' }).press('Space');
  await expect(ray).toHaveCSS('animation-play-state', 'paused');
  await expect(ray).toBeHidden();
  await expect(border).toBeVisible();
  await page.getByRole('button', { name: 'Working display options' }).click();
  await page.getByRole('button', { name: 'Resume composer animation' }).press('Space');
  await expect(ray).toHaveCSS('animation-play-state', 'running');
  await expect(ray).toBeVisible();
  await page.goto('/research/other');
  await expect(border).toHaveCount(0);
  await page.goto('/research/personal');
  await expect(border).toBeVisible();
  await expect(ray).toHaveCount(0);
});

test('reduced motion keeps a static border when a run starts', async ({ page, preferencesDaemon }) => {
  preferencesDaemon.stored = {epoch:1,layout:{},appearance:{}};
  const runtime = await fixture(page);
  await page.emulateMedia({ reducedMotion: 'reduce' });
  const firstSnapshot = page.waitForResponse('**/api/sessions/personal/state');
  await page.goto('/research/personal');
  await firstSnapshot;
  await expect(page.getByRole('button', {name:'Send message'})).toBeVisible();
  runtime.id = 'reduced';
  runtime.status = 'running';
  await expect(page.locator('.composer-run-border')).toBeVisible();
  await expect(page.locator('.composer-run-ray')).toBeHidden();
  await expect(page.getByRole('button', { name: 'Pause composer animation' })).toHaveCount(0);
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await expect.poll(() => page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)).toBe(false);
  await expect(page.locator('.composer-run-ray')).toHaveCount(0);
  runtime.id = 'next-attempt';
  await page.getByRole('button', { name: 'Working display options' }).click();
  const pause = page.getByRole('button', { name: 'Pause composer animation' });
  await expect(pause).toBeFocused();
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await expect(pause).toHaveCount(0);
  await expect(page.locator('#composer-input')).toBeFocused();
});

test('steering and reconnecting to the same active run leave the border static', async ({ page }) => {
  const runtime = await fixture(page);
  runtime.id = 'already-active';
  runtime.status = 'running';
  runtime.staleRoster = true;
  let steered = 0;
  await page.route('**/api/sessions/personal/steer', (route) => {
    steered++;
    return route.fulfill({ json: { queued: true } });
  });
  await page.goto('/research/personal');
  const border = page.locator('.composer-run-border');
  const ray = page.locator('.composer-run-ray');
  await expect(border).toBeVisible();
  await expect(ray).toHaveCount(0);
  await page.locator('#composer-input').fill('Include the newest notes');
  await page.getByRole('button', { name: 'Send update' }).click();
  await expect.poll(() => steered).toBe(1);
  await expect(ray).toHaveCount(0);
  runtime.unavailable = true;
  await page.evaluate(() => window.dispatchEvent(new Event('offline')));
  await expect(border).toHaveCount(0);
  runtime.unavailable = false;
  await page.evaluate(() => window.dispatchEvent(new Event('online')));
  await expect(border).toBeVisible();
  await expect(ray).toHaveCount(0);
});

test('guarded Stop avoids duplicate requests and waits for fresh state after disconnect', async ({ page }) => {
  const runtime = await fixture(page);
  runtime.id = 'first';
  runtime.status = 'running';
  const attempts: string[] = [];
  await page.route((url) => url.pathname.endsWith('/cancel'), (route) => {
    attempts.push(new URL(route.request().url()).searchParams.get('run_id') ?? '');
    runtime.unavailable = true;
    return route.abort();
  });
  await page.goto('/research/personal');
  const stop = page.getByRole('button', { name: 'Stop run', exact: true });
  await expect(stop).toBeEnabled();
  await stop.click();
  await expect(stop).toHaveCount(0);
  expect(attempts).toEqual(['first']);
  runtime.unavailable = false;
  await expect(stop).toBeEnabled();
  await page.goto('/research/other');
  await expect(page.locator('#composer-input')).toBeVisible();
  await expect(stop).toHaveCount(0);
  expect(attempts).toEqual(['first']);
});

test('a newer attempt can be stopped while the previous response is delayed', async ({ page }) => {
  const runtime = await fixture(page);
  runtime.id = 'first';
  runtime.status = 'running';
  const attempts: (string | null)[] = [];
  let releaseFirst!: () => void;
  const firstResponse = new Promise<void>((resolve) => { releaseFirst = resolve; });
  await page.route((url) => url.pathname.endsWith('/cancel'), async (route) => {
    const id = new URL(route.request().url()).searchParams.get('run_id');
    attempts.push(id);
    if (id === 'first') {
      await firstResponse;
      return route.fulfill({ status: 409, json: {} });
    }
    runtime.id = undefined;
    return route.fulfill({ status: 200, json: {} });
  });
  await page.goto('/research/personal');
  const stop = page.getByRole('button', { name: 'Stop run', exact: true });
  try {
    await stop.click();
    await expect(page.getByRole('button', { name: 'Stopping run' })).toBeDisabled();
    await expect.poll(() => attempts).toEqual(['first']);
    runtime.id = 'second';
    await expect(stop).toBeEnabled();
    await stop.click();
    await expect.poll(() => attempts).toEqual(['first', 'second']);
    runtime.status = 'cancelled';
    await expect(stop).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Stopping run' })).toHaveCount(0);
  } finally {
    releaseFirst();
  }
});

test('mobile action slot stays anchored and reveals an update only for a draft', async ({page,preferencesDaemon}, info) => {
  preferencesDaemon.stored={epoch:1,layout:{},appearance:{}};
  const runtime = await fixture(page);
  await page.setViewportSize({width:390,height:844});
  await page.goto('/research/personal');
  const send = page.getByRole('button',{name:'Send message',exact:true});
  await expect(send).toBeVisible();
  const idle = (await send.boundingBox())!;
  runtime.id = 'mobile-run';
  runtime.status = 'running';
  const stop = page.getByRole('button',{name:'Stop run',exact:true});
  await expect(stop).toBeEnabled();
  await expect(send).toHaveCount(0);
  const active = (await stop.boundingBox())!;
  expect(Math.abs((idle.x+idle.width)-(active.x+active.width))).toBeLessThan(2);
  expect(active.width).toBeGreaterThanOrEqual(44);
  expect(active.height).toBeGreaterThanOrEqual(44);
  await expect(page.getByRole('button',{name:'Send update'})).toHaveCount(0);
  await page.locator('#composer-input').fill('Compare the alternatives');
  await expect(page.getByRole('button',{name:'Send update'})).toBeEnabled();
  const steering = (await stop.boundingBox())!;
  expect(Math.abs((active.x+active.width)-(steering.x+steering.width))).toBeLessThan(2);
  const overflow = await page.locator('form.composer').evaluate(el => el.scrollWidth - el.clientWidth);
  expect(overflow).toBeLessThanOrEqual(1);
  await page.locator('.composer-region').screenshot({path:info.outputPath('composer-working-mobile.png')});
  await page.setViewportSize({width:1440,height:900});
  await page.locator('.composer-region').screenshot({path:info.outputPath('composer-working-desktop.png')});
});

test('disabled composer animation is restored from Appearance preferences', async ({page, preferencesDaemon}) => {
  preferencesDaemon.stored = {epoch:1,appearance:{composer_animation:false}};
  const runtime = await fixture(page);
  await page.goto('/research/personal');
  await expect(page.getByRole('button',{name:'Send message'})).toBeVisible();
  runtime.id = 'static-run';
  runtime.status = 'running';
  await expect(page.getByRole('button',{name:'Stop run',exact:true})).toBeEnabled();
  await expect(page.locator('.composer-run-border')).toBeVisible();
  await expect(page.locator('.composer-run-ray')).toHaveCount(0);
  await expect(page.getByRole('button',{name:'Working display options'})).toHaveCount(0);
});

test('a stale guarded update retains its draft and never dispatches a new run', async ({page}) => {
  const runtime = await fixture(page);
  runtime.id='first';
  runtime.status='running';
  let sent=0;
  await page.route('**/api/sessions/personal/steer', route => {
    expect(route.request().postDataJSON()).toEqual({text:'Keep this update',run_id:'first'});
    runtime.id='second';
    return route.fulfill({status:409,json:{code:'no_live_run',message:'No live run to steer'}});
  });
  await page.route('**/api/chat/messages', route => {
    if (route.request().method()!=='POST') return route.fallback();
    sent++;
    return route.fulfill({json:{messages:[]}});
  });
  await page.goto('/research/personal');
  await expect(page.getByRole('button',{name:'Stop run',exact:true})).toBeEnabled();
  const box=page.locator('#composer-input');
  await box.fill('Keep this update');
  await page.getByRole('button',{name:'Send update'}).click();
  await expect(page.getByRole('alert')).toContainText('The run ended before your update was sent');
  await expect(box).toHaveValue('Keep this update');
  expect(sent).toBe(0);
});
