import { test, expect, type Page } from './helpers';

type Sent = { text: string; attachment_ids: string[]; submission_id: string; session_id: string };

async function mockAttachments(page: Page, failName?: string) {
  const staged: { id: string; name: string; size: number }[] = [];
  const sent: Sent[] = [];
  const messages: unknown[] = [];
  const uploads: string[] = [];
  let failure = failName;
  await page.route('**/api/models', (route) => route.fulfill({ json: { models: [{ provider: 'local', id: 'fixture' }] } }));
  await page.route('**/api/chat/default-model', (route) => route.fulfill({ json: { model: 'local/fixture' } }));
  await page.route('**/api/chat/attachment-limits', (route) => route.fulfill({
    json: { max_file_bytes: 2 << 20, max_message_bytes: 3 << 20, max_files: 8 },
  }));
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => route.fulfill({
    json: { messages, next_cursor: messages.length, truncated: false },
  }));
  await page.route((url) => url.pathname === '/api/sessions/default/attachments', (route) => {
    const name = new URL(route.request().url()).searchParams.get('name')!;
    uploads.push(name);
    if (failure === name) {
      failure = undefined;
      return route.fulfill({ status: 500, json: { message: 'Upload interrupted.' } });
    }
    const file = { id: `att-${String(staged.length + 1).padStart(32, '0')}`, name, size: route.request().postDataBuffer()?.length ?? 0 };
    staged.push(file);
    return route.fulfill({ status: 201, json: file });
  });
  await page.route('**/api/chat/send', (route) => {
    const body = route.request().postDataJSON() as Sent;
    sent.push(body);
    messages.push({
      id: 'msg-user', seq: 1, role: 'user', content: body.text, created_at: '2026-12-15T18:00:00Z',
      submission_id: body.submission_id, attachments: body.attachment_ids.map((id) => staged.find((file) => file.id === id)),
    });
    return route.fulfill({ contentType: 'text/event-stream',
      body: `event: chat_exchange\ndata: ${JSON.stringify({ messages, end_cursor: 1 })}\n\n`,
    });
  });
  return { sent, uploads };
}

test('picks, drops, and sends file references with persistent filename pills', async ({ page }) => {
  const { sent, uploads } = await mockAttachments(page);
  await page.setViewportSize({ width: 390, height: 740 });
  await page.goto('/');
  const chooser = page.waitForEvent('filechooser');
  await page.getByRole('button', { name: 'Attach files' }).click();
  await (await chooser).setFiles([
    { name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('picked') },
    { name: 'remove.txt', mimeType: 'text/plain', buffer: Buffer.from('discard') },
  ]);
  await page.getByRole('button', { name: 'Remove remove.txt' }).click();
  const transfer = await page.evaluateHandle(() => {
    const data = new DataTransfer();
    data.items.add(new File(['dropped'], 'notes.txt', { type: 'text/plain' }));
    return data;
  });
  await page.getByRole('region', { name: 'Conversation transcript' }).dispatchEvent('dragenter', { dataTransfer: transfer });
  await expect(page.getByText('Drop files to attach')).toBeVisible();
  await page.getByRole('region', { name: 'Conversation transcript' }).dispatchEvent('drop', { dataTransfer: transfer });
  await expect(page.getByRole('list', { name: 'Draft attachments' }).getByText('notes.txt')).toHaveCount(2);
  await page.getByRole('button', { name: 'Send message' }).click();
  const files = page.getByRole('article', { name: 'Your message' }).getByRole('list', { name: 'Message attachments' });
  await expect(files.getByRole('link', { name: 'notes.txt' })).toHaveCount(2);
  expect(uploads).toEqual(['notes.txt', 'notes.txt']);
  expect(sent).toHaveLength(1);
  expect(sent[0].text).toBe('');
  expect(new Set(sent[0].attachment_ids).size).toBe(2);
  await page.reload();
  await expect(files.getByRole('link', { name: 'notes.txt' })).toHaveCount(2);
});

test('holds the full draft on an upload error and retries only the failed file', async ({ page }) => {
  const { sent, uploads } = await mockAttachments(page, 'second.txt');
  await page.goto('/');
  await page.locator('input[type=file]').setInputFiles([
    { name: 'first.txt', mimeType: 'text/plain', buffer: Buffer.from('first') },
    { name: 'second.txt', mimeType: 'text/plain', buffer: Buffer.from('second') },
  ]);
  const composer = page.getByRole('textbox', { name: 'Message Botworks' });
  await composer.fill('Use both files');
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect(page.getByText('second.txt: Upload interrupted.')).toBeVisible();
  expect(sent).toEqual([]);
  await expect(composer).toHaveValue('Use both files');
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect(page.getByRole('list', { name: 'Message attachments' }).getByRole('link')).toHaveCount(2);
  expect(uploads).toEqual(['first.txt', 'second.txt', 'second.txt']);
  expect(sent[0].text).toBe('Use both files');
});

test('honors daemon limits and lets the user reselect a local file after reload', async ({ page }) => {
  const { sent } = await mockAttachments(page);
  await page.goto('/');
  const file = { name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('selected') };
  await page.locator('input[type=file]').setInputFiles([
    file, { name: 'large.txt', mimeType: 'text/plain', buffer: Buffer.alloc((2 << 20) + 1) },
  ]);
  await expect(page.getByText('large.txt exceeds 2 MiB per file.')).toBeVisible();
  await page.getByRole('textbox', { name: 'Message Botworks' }).fill('Keep this draft');
  await page.reload();
  await expect(page.getByRole('textbox', { name: 'Message Botworks' })).toHaveValue('Keep this draft');
  await expect(page.getByText('Select again')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Send message' })).toBeDisabled();
  await page.locator('input[type=file]').setInputFiles(file);
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect(page.getByRole('list', { name: 'Message attachments' }).getByRole('link')).toHaveCount(1);
  expect(sent[0].text).toBe('Keep this draft');
});

test('keeps an in-flight upload scoped to its chat when leaving and returning', async ({ page }) => {
  const { sent } = await mockAttachments(page);
  let release!: () => void;
  const pending = new Promise<void>((resolve) => { release = resolve; });
  await page.route((url) => url.pathname === '/api/sessions/default/attachments', async (route) => {
    await pending;
    await route.fallback();
  });
  await page.goto('/');
  await page.locator('input[type=file]').setInputFiles({
    name: 'scope.txt', mimeType: 'text/plain', buffer: Buffer.from('original conversation'),
  });
  const composer = page.getByRole('textbox', { name: 'Message Botworks' });
  await composer.fill('Keep this in Quick Chat');
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect(page.getByRole('button', { name: 'Cancel upload' })).toBeVisible();
  await expect(page.locator('.composer-run-border')).toHaveCount(0);
  try {
    await page.getByRole('button', { name: 'Agents', exact: true }).click();
    await expect(page).toHaveURL(/\/agents$/);
    await page.getByRole('button', { name: 'Chats', exact: true }).click();
    await expect(page.getByRole('list', { name: 'Draft attachments' })).toContainText('scope.txt');
    await expect(composer).toHaveValue('Keep this in Quick Chat');
  } finally {
    release();
  }
  await expect(page.getByRole('list', { name: 'Message attachments' })).toContainText('scope.txt');
  await expect(composer).toHaveValue('');
  expect(sent).toHaveLength(1);
  expect(sent[0].session_id).toBe('default');
});

test('an interrupted attachment send recovers on return to the originating session', async ({ page }) => {
  await mockAttachments(page);
  const now = '2026-12-15T18:00:00Z';
  const other = { id: 'other', type: 'research', title: 'Other conversation', status: 'completed', updated_at: now };
  await page.route('**/api/sessions/other/state', route => route.fulfill({ json: { session: other, executions: [] } }));
  const quick = { id: 'default', type: 'chat', status: 'completed', updated_at: now };
  await page.route(url => url.pathname === '/api/sessions', route => route.fulfill({ json: { sessions: [quick, other], truncated: false } }));
  let release!: () => void;
  const staged = new Promise<void>(resolve => { release = resolve; });
  await page.route('**/api/sessions/default/attachments*', async route => {
    await staged;
    await route.fallback();
  });
  let posts = 0;
  let reads = 0;
  let finished = false;
  await page.route('**/api/chat/send', route => {
    posts++;
    expect(route.request().postDataJSON().session_id).toBe('default');
    return route.abort();
  });
  await page.route(url => url.pathname === '/api/chat/messages', route => {
    if (route.request().method() === 'POST') posts++;
    const id = new URL(route.request().url()).searchParams.get('session_id');
    const messages = [];
    if (id === 'default' && posts) {
      reads++;
      messages.push({ id: 'u1', seq: 1, role: 'user', content: 'Read the file', created_at: now });
      if (finished) messages.push({ id: 'a1', seq: 2, role: 'assistant', content: 'File summary', created_at: now });
    }
    return route.fulfill({ json: { messages, next_cursor: messages.length, truncated: false } });
  });
  await page.goto('/');
  await page.locator('input[type=file]').setInputFiles({ name: 'file.txt', mimeType: 'text/plain', buffer: Buffer.from('fixture') });
  await page.locator('#composer-input').fill('Read the file');
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect(page.getByRole('button', { name: 'Cancel upload' })).toBeVisible();
  const nav = page.getByRole('navigation', { name: 'Workspace navigation' });
  await nav.getByRole('button', { name: /Other conversation/ }).click();
  await expect(page).toHaveURL(/\/research\/other$/);
  release();
  await expect.poll(() => reads).toBeGreaterThanOrEqual(4);
  finished = true;
  await expect(page.getByText('Read the file')).toHaveCount(0);
  await nav.getByRole('button', { name: 'New chat', exact: true }).click();
  await nav.getByRole('button', { name: 'Quick Chat' }).click();
  await expect(page.getByLabel('Assistant message')).toContainText('File summary');
  expect(posts).toBe(1);
});

test('cancelling an upload keeps the draft and sends no message', async ({ page }) => {
  const { sent } = await mockAttachments(page);
  let release!: () => void;
  const pending = new Promise<void>((resolve) => { release = resolve; });
  await page.route((url) => url.pathname === '/api/sessions/default/attachments', async (route) => {
    await pending;
    await route.abort();
  });
  await page.goto('/');
  await page.locator('input[type=file]').setInputFiles({
    name: 'cancel.txt', mimeType: 'text/plain', buffer: Buffer.from('still in the draft'),
  });
  const composer = page.getByRole('textbox', { name: 'Message Botworks' });
  await composer.fill('Keep my text');
  await page.getByRole('button', { name: 'Send message' }).click();
  try {
    await page.getByRole('button', { name: 'Cancel upload' }).click();
    await expect(page.getByText('cancel.txt: Upload cancelled')).toBeVisible();
    await expect(page.locator('.composer-run-border')).toHaveCount(0);
    await expect(page.getByRole('list', { name: 'Draft attachments' })).toContainText('cancel.txt');
    await expect(composer).toHaveValue('Keep my text');
    expect(sent).toEqual([]);
  } finally {
    release();
  }
});

test('keeps a native drop delivered while the originating chat is closed', async ({ page }) => {
  const { sent, uploads } = await mockAttachments(page);
  await page.goto('/');
  const composer = page.getByRole('textbox', { name: 'Message Botworks' });
  await composer.fill('Read this file');
  await page.getByRole('button', { name: 'Agents', exact: true }).click();
  await expect(page).toHaveURL(/\/agents$/);
  await page.evaluate(async () => {
    const response = await fetch('/api/sessions/default/attachments?name=desktop.txt', {
      method: 'POST', body: new Blob(['from the file manager']),
    });
    const file = await response.json();
    window.dispatchEvent(new CustomEvent('karta:native-attachment-drop', {
      detail: { session: 'default', files: [file], failed: null, errors: null },
    }));
  });
  await page.getByRole('button', { name: 'Chats', exact: true }).click();
  await expect(page.getByRole('list', { name: 'Draft attachments' })).toContainText('desktop.txt');
  await expect(composer).toHaveValue('Read this file');
  await page.getByRole('button', { name: 'Send message' }).click();
  await expect(page.getByRole('list', { name: 'Message attachments' })).toContainText('desktop.txt');
  expect(uploads).toEqual(['desktop.txt']);
  expect(sent[0].session_id).toBe('default');
});
