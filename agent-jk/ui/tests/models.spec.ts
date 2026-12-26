import { test, expect, type Page } from './helpers';

test.beforeEach(async ({page}) => {
  // Never let the operator's live last-used model influence the fixture.
  await page.route('**/api/chat/default-model', route => route.fulfill({json:{model:''}}));
});

// The chat surface loads /api/chat/messages on mount; every test stubs it.
async function mockChat(page: import('@playwright/test').Page, messages: unknown[] = []) {
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages, next_cursor: 0, truncated: false }) });
    }
    return route.fallback();
  });
}


// The header model picker is catalog-backed: route-mocked, no daemon.

async function mockCatalog(page: Page, models: Array<{provider:string;id:string;chat_capability?:string;accepted_efforts?:string[]}>, refreshed: Record<string, string> = {}) {
  await page.route('**/api/models', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: models.map(model=>({chat_capability:"chat",...model})), refreshed_at: refreshed }) }),
  );
}

test('picker groups catalog models by provider and selects in memory @scenario:models.list', async ({ page }) => {
  await mockCatalog(page, [
    { provider: 'ollama', id: 'glm-4.7' },
    { provider: 'ollama', id: 'qwen:7b' },
    { provider: 'zai', id: 'glm-5.3' },
  ]);
  await mockChat(page);
  await page.goto('/');
  const header = page.getByRole('combobox', { name: 'Chat model' });
  await header.click();
  const list = page.getByRole('listbox', { name: 'Chat model' });
  await expect(list.getByRole('group', { name: 'ollama' }).getByRole('option')).toHaveCount(2);
  await expect(list.getByRole('group', { name: 'zai' }).getByRole('option')).toHaveCount(1);
  await list.getByRole('option', { name: 'glm-5.3' }).click();
  await expect(header).toHaveAttribute('title', 'zai/glm-5.3');
  await expect(header).toBeFocused();
  await expect(list).toHaveCount(0);
});

test('empty catalog shows an explicit state, never fixture models', async ({ page }) => {
  await mockCatalog(page, []);
  await mockChat(page);
  await page.goto('/');
  await expect(page.getByRole('combobox', { name: 'Chat model' })).toBeDisabled();
  await expect(page.getByRole('combobox', { name: 'Chat model' })).toContainText('No models');
  const input = page.getByRole('textbox', { name: 'Message Botworks' });
  await input.fill('Keep this draft');
  await expect(page.getByRole('button', { name: 'Send message' })).toBeDisabled();
  await input.press('Enter');
  await expect(input).toHaveValue('Keep this draft');
  await page.getByRole('button', { name: 'Connect model' }).click();
  await expect(page.getByRole('heading', { name: 'Connect an AI model' })).toBeVisible();
});

test('daemon unreachable picker state', async ({ page }) => {
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => route.abort());
  await mockChat(page);
  await page.goto('/');
  await expect(page.getByRole('combobox', { name: 'Chat model' })).toBeDisabled();
  await expect(page.getByRole('combobox', { name: 'Chat model' })).toContainText('Models unavailable');
});

test('settings refresh action updates the catalog the picker reads', async ({ page }) => {
  let models = [{ provider: 'ollama', id: 'old-model' }];
  // Live closure so the catalog read sees the refresh's reassignment.
  await page.route('**/api/models', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models, refreshed_at: {} }) }),
  );
  await page.route('**/api/providers/ollama/models/refresh', (route) => {
    models = [{ provider: 'ollama', id: 'fresh-model' }];
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ id: 'fresh-model' }] }) });
  });
  await page.route('**/api/providers', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers: [{ name: 'ollama', type: 'openai-compatible', base_url: 'http://localhost:11434/v1', credential: 'none', credential_status: 'unset', origin: 'config', credential_configured: false }] }) }),
  );
  await mockChat(page);
  await page.goto('/');
  const picker = page.getByRole('combobox', { name: 'Chat model' });
  const choices = page.getByRole('listbox', { name: 'Chat model' });
  await picker.click();
  await expect(choices.getByRole('option', { name: 'old-model' })).toBeVisible();
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await dialog.getByRole('button', { name: 'Providers', exact: true }).click(); // Appearance is the default section
  await dialog.getByRole('button', { name: 'Refresh models for ollama' }).click();
  await dialog.getByRole('article', { name: 'ollama' }).getByText('Connection OK · 1 model returned').waitFor();
  await page.keyboard.press('Escape');
  await picker.click();
  await expect(choices.getByRole('option', { name: 'fresh-model' })).toBeVisible();
  await expect(choices.getByRole('option', { name: 'old-model' })).toHaveCount(0);
});

test('selection preserves provider identity across duplicate ids', async ({ page }) => {
  await mockCatalog(page, [
    { provider: 'ollama', id: 'shared-model' },
    { provider: 'zai', id: 'shared-model' },
  ]);
  await mockChat(page);
  await page.goto('/');
  const header = page.getByRole('combobox', { name: 'Chat model' });
  for (const provider of ['ollama', 'zai']) {
    await header.click();
    const group = page.getByRole('listbox').getByRole('group', { name: provider });
    await group.getByRole('option', { name: 'shared-model' }).click();
    await expect(header).toHaveAttribute('title', `${provider}/shared-model`);
    await expect(header).toHaveAccessibleDescription(`${provider} · shared-model`);
  }
});

test('stale selection clears when a refresh removes the model', async ({ page }) => {
  let models = [{ provider: 'ollama', id: 'old-model' }];
  await page.route('**/api/models', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models, refreshed_at: {} }) }),
  );
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers: [{ name: 'ollama', type: 'openai-compatible', base_url: 'http://localhost:11434/v1', credential: 'none', credential_status: 'unset', origin: 'config', credential_configured: false }] }) });
    }
    return route.fallback();
  });
  await page.route('**/api/providers/ollama/models/refresh', (route) => {
    models = [{ provider: 'ollama', id: 'fresh-model' }];
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ models: [{ id: 'fresh-model' }] }) });
  });
  await mockChat(page);
  await page.goto('/');
  const header = page.getByRole('combobox', { name: 'Chat model' });
  await header.click();
  await page.getByRole('listbox').getByRole('option', { name: 'old-model' }).click();
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('dialog', { name: 'Settings', exact: true }).getByRole('button', { name: 'Providers', exact: true }).click();
  await page.getByRole('dialog', { name: 'Settings', exact: true }).getByRole('button', { name: 'Refresh models for ollama' }).click();
  await page.keyboard.press('Escape');
  // The removed model's selection clears to the placeholder, not a
  // silent mismatch between displayed option and bound state.
  await expect(header).toHaveText('Select a model');
});

test('refresh typed failure renders guidance and keeps the catalog', async ({ page }) => {
  await mockCatalog(page, [{ provider: 'ollama', id: 'existing' }]);
  await page.route('**/api/providers', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ providers: [{ name: 'ollama', type: 'openai-compatible', base_url: 'http://localhost:11434/v1', credential: 'none', credential_status: 'unset', origin: 'config', credential_configured: false }] }) });
    }
    return route.fallback();
  });
  await page.route('**/api/providers/ollama/models/refresh', (route) =>
    route.fulfill({ status: 502, contentType: 'application/json', body: JSON.stringify({ code: 'provider_failure', message: 'dial refused', reason: 'unreachable' }) }),
  );
  await mockChat(page);
  await page.goto('/');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await dialog.getByRole('button', { name: 'Providers', exact: true }).click(); // Appearance is the default section
  await dialog.getByRole('button', { name: 'Refresh models for ollama' }).click();
  await expect(dialog.getByText('Connection failed. View details for recovery.')).toBeVisible();
  await dialog.getByRole('button', { name: 'View ollama' }).click();
  await expect(dialog.getByText(/Could not reach the provider/)).toBeVisible();
  await page.keyboard.press('Escape');
  await page.keyboard.press('Escape');
  await page.getByRole('combobox', { name: 'Chat model' }).click();
  await expect(page.getByRole('listbox', { name: 'Chat model' }).getByRole('option', { name: 'existing' })).toBeVisible();
});

test('model picker supports keyboard navigation, typeahead and dismissal', async ({ page }) => {
  await mockCatalog(page, [
    { provider: 'local', id: 'alpha' },
    { provider: 'local', id: 'beta' },
    { provider: 'remote', id: 'delta' },
  ]);
  await mockChat(page);
  await page.goto('/');
  const header = page.getByRole('combobox', { name: 'Chat model' });
  const list = page.getByRole('listbox', { name: 'Chat model' });
  const search = page.getByRole('combobox', {name:'Search models'});
  const activeOption = () => search.getAttribute('aria-activedescendant');

  await header.focus();
  await header.press('ArrowDown');
  await expect(list).toBeVisible();
  await expect.poll(activeOption).toBe(await list.getByRole('option', { name: 'alpha' }).getAttribute('id'));
  await search.press('End');
  await expect.poll(activeOption).toBe(await list.getByRole('option', { name: 'delta' }).getAttribute('id'));
  await search.press('Escape');
  await expect(list).toHaveCount(0);
  await expect(header).toHaveText('Select a model');
  await expect(header).toBeFocused();

  await page.getByRole('button', { name: 'Choose a model' }).click();
  await expect(search).toBeFocused();
  await search.fill('b');
  await expect.poll(activeOption).toBe(await list.getByRole('option', { name: 'beta' }).getAttribute('id'));
  await search.press('Enter');
  await expect(header).toHaveAttribute('title', 'local/beta');
  await header.click();
  await expect(list.getByRole('option', { name: 'beta' })).toHaveAttribute('aria-selected', 'true');
  await page.getByRole('textbox', { name: 'Message Botworks' }).click();
  await expect(list).toHaveCount(0);
});

test('chat title, transcript and composer stay aligned when resized', async ({ page }) => {
  await mockCatalog(page, [{ provider: 'local', id: 'a-model-with-a-long-name-to-exercise-the-header' }]);
  await mockChat(page);
  for (const width of [1440, 960, 375]) {
    await page.setViewportSize({ width, height: 640 });
    if (width === 1440) await page.goto('/');
    const picker = page.getByRole('combobox', { name: 'Chat model' });
    const toggle = page.getByRole('button', { name: 'Toggle right sidebar' });
    await picker.click();
    const list = page.getByRole('listbox', { name: 'Chat model' });
    await expect(list).toBeInViewport({ ratio: 1 });
    await list.getByRole('option').click();
    await expect(picker).toHaveAccessibleDescription('local · a-model-with-a-long-name-to-exercise-the-header');
    await expect(picker).toBeInViewport({ ratio: 1 });
    if (width >= 960) { if (await page.locator('.right-panel').isVisible()) await toggle.click(); await expect(page.locator('.right-panel')).toHaveCount(0); }
    if (width === 375) { await toggle.click(); await expect(page.getByRole('dialog', {name:'Session context'})).toBeVisible(); await page.keyboard.press('Escape'); }
    await expect.poll(() => page.getByRole('button', { name: 'Toggle left sidebar' }).evaluate((button) => {
      const container = button.closest('nav, header')!;
      return button.getBoundingClientRect().left - container.getBoundingClientRect().left;
    })).toBeGreaterThanOrEqual(0);
    await expect(page.locator('.thread-heading')).toBeInViewport({ratio:1});
    await expect.poll(() => page.locator('.composer').evaluate((composer) => {
      const transcript = document.querySelector<HTMLElement>('.transcript')!;
      const readingStart = transcript.getBoundingClientRect().left + parseFloat(getComputedStyle(transcript).paddingInlineStart);
      return Math.abs(composer.getBoundingClientRect().left - readingStart);
    })).toBeLessThanOrEqual(5);
    if (width >= 960) await expect.poll(() => page.locator('.thread-heading').evaluate(title => {
      const transcript = document.querySelector<HTMLElement>('.transcript')!;
      return Math.abs(title.getBoundingClientRect().left-transcript.getBoundingClientRect().left-parseFloat(getComputedStyle(transcript).paddingInlineStart));
    })).toBeLessThanOrEqual(3);
  }
});

test('guided model connection retains a draft and retries the same saved provider', async ({ page }) => {
  await mockChat(page);
  let models: unknown[] = [];
  let providers: unknown[] = [];
  let created = 0;
  let discovery = 0;
  let corrected: Record<string, unknown> | undefined;
  await page.route('**/api/models', route => route.fulfill({ json: { models, refreshed_at: {} } }));
  await page.route('**/api/providers', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { providers } });
    created++;
    const body = route.request().postDataJSON();
    const provider = { ...body, type: 'openai-compatible', origin: 'file', credential_status: 'unset', credential_configured: false };
    providers = [provider];
    return route.fulfill({ status: 201, json: provider });
  });
  await page.route('**/api/providers/local-models', route => {
    corrected = route.request().postDataJSON();
    const provider = { ...(providers[0] as Record<string, unknown>), ...corrected };
    providers = [provider];
    return route.fulfill({ json: provider });
  });
  await page.route('**/api/providers/local-models/models/refresh', route => {
    if (++discovery === 1) return route.fulfill({ status: 502, json: { code: 'provider_failure', reason: 'unreachable', message: 'Service unavailable' } });
    models = [{ provider: 'local-models', id: 'qwen' }];
    return route.fulfill({ json: { models: [{ id: 'qwen' }] } });
  });
  await page.goto('/');
  await page.getByRole('textbox', { name: 'Message Botworks' }).fill('Keep my first question');
  await page.getByRole('button', { name: 'Connect model' }).click();
  await page.getByRole('button', { name: 'Connect and test' }).click();
  await expect(page.getByRole('alert')).toContainText('Service unavailable');
  await page.getByLabel('Service address').fill('http://127.0.0.1:11434/v1');
  await page.getByRole('button', { name: 'Retry connection' }).click();
  expect(corrected).toMatchObject({ base_url: 'http://127.0.0.1:11434/v1', locality: 'local' });
  await expect(page.getByRole('button', { name: 'Use this model' })).toBeEnabled();
  await page.getByRole('button', { name: 'Use this model' }).click();
  await expect(page.getByRole('textbox', { name: 'Message Botworks' })).toHaveValue('Keep my first question');
  await expect(page.locator('.composer').getByRole('combobox', { name: 'Chat model' })).toHaveAttribute('title', 'local-models/qwen');
  expect(created).toBe(1);
});

test('chat model search filters specialist models and keeps unverified models separate', async ({ page }) => {
  await mockCatalog(page, [
    {provider:'ollama',id:'glm-5.3:cloud',chat_capability:'chat'},
    {provider:'ollama',id:'snowflake-arctic-embed',chat_capability:'non_chat'},
    {provider:'openrouter',id:'aion-labs/aion-3.0',chat_capability:'chat'},
    {provider:'openrouter',id:'vision-generator',chat_capability:'non_chat'},
    {provider:'custom',id:'local-finetune',chat_capability:'unknown'},
    {provider:'openrouter',id:'some-long-chat-model',chat_capability:'chat'},
  ]);
  await mockChat(page);
  await page.goto('/');
  const picker = page.getByRole('combobox',{name:'Chat model'});
  const search = page.getByRole('combobox',{name:'Search models'});
  const list = page.getByRole('listbox',{name:'Chat model'});
  await picker.click();
  await expect(search).toBeFocused();
  await expect(list.getByRole('option',{name:/embed|vision-generator/})).toHaveCount(0);
  await expect(list.getByRole('option',{name:/local-finetune/})).toHaveCount(0);
  await page.getByRole('button',{name:/Unverified models/}).click();
  await expect(list.getByRole('group',{name:'Unverified models'}).getByRole('option',{name:/local-finetune/})).toBeVisible();
  await search.fill('openrouter aion');
  await expect(list.getByRole('option')).toHaveCount(1);
  await search.press('Enter');
  await expect(picker).toHaveAttribute('title','openrouter/aion-labs/aion-3.0');
  await picker.click();
  await search.fill('glm');
  await search.press('Enter');
  await picker.click();
  await expect(list.getByRole('group',{name:'Current model'}).getByRole('option',{name:/glm/})).toBeVisible();
  await expect(list.getByRole('group',{name:'Recent models'}).getByRole('option',{name:/aion/})).toBeVisible();
  await search.fill('embed');
  await expect(list.getByRole('option')).toHaveCount(0);
  await expect(list.getByText('No models match your search.')).toBeVisible();
  await search.press('Escape');
  await page.setViewportSize({width:390,height:844});
  await picker.click();
  await expect(search).toBeVisible();
  const panel = page.locator('.picker-panel');
  await expect(panel).toBeInViewport({ratio:1});
  expect((await panel.boundingBox())?.width).toBe(390);
  await search.fill('finetune');
  await expect(list.getByRole('group',{name:'Unverified models'}).getByRole('option',{name:/local-finetune/})).toBeVisible();
  await page.getByRole('button',{name:'Cancel, close model picker'}).click();
  await page.setViewportSize({width:844,height:390});
  await picker.click();
  await expect(panel).toBeInViewport({ratio:1});
  expect((await panel.boundingBox())?.width).toBe(844);
});

test('recent chat model selection restores and persists through daemon layout preferences', async ({ page, preferencesDaemon }) => {
  preferencesDaemon.stored={epoch:1,layout:{recent_chat_models:['local/beta','local/gamma','local/delta']}};
  await mockCatalog(page,[{provider:'local',id:'alpha'},{provider:'local',id:'beta'},{provider:'local',id:'gamma'},{provider:'local',id:'delta'}]);
  await mockChat(page);
  await page.goto('/');
  const picker=page.getByRole('combobox',{name:'Chat model'});
  const list=page.getByRole('listbox',{name:'Chat model'});
  await picker.click();
  await expect(list.getByRole('group',{name:'Current model'}).getByRole('option',{name:/beta/})).toBeVisible();
  await expect(list.getByRole('group',{name:'Recent models'}).getByRole('option',{name:/gamma/})).toBeVisible();
  await list.getByRole('option',{name:'alpha'}).click();
  await expect.poll(()=>page.evaluate(()=>{
    const bodies=Reflect.get(window,'__prefBodies') as Array<{body:{layout?:{recent_chat_models?:string[]}}}>;
    return bodies.filter(item=>item.body.layout?.recent_chat_models?.length).at(-1)?.body.layout?.recent_chat_models;
  })).toEqual(['local/alpha','local/beta','local/gamma','local/delta']);
  await picker.click();
  await expect(list.getByRole('group',{name:'Recent models'}).getByRole('option')).toHaveCount(3);
});

test('an unavailable account model remains selected until the user explicitly chooses another provider', async ({ page }) => {
  let models=[{provider:'chatgpt',id:'gpt-test',display_name:'GPT Test',chat_capability:'chat'},{provider:'paid',id:'paid-model',chat_capability:'chat'}];
  await page.route('**/api/models',route=>route.fulfill({json:{models,account_providers:['chatgpt']}}));
  await mockChat(page);
  await page.goto('/');
  const picker=page.getByRole('combobox',{name:'Chat model'});
  await picker.click();
  await page.getByRole('option',{name:'GPT Test'}).click();
  await expect(picker).toHaveAttribute('title','chatgpt/gpt-test');
  models=[{provider:'paid',id:'paid-model',chat_capability:'chat'}];
  await page.evaluate(()=>window.dispatchEvent(new Event('karta:models-refreshed')));
  await expect(picker).toContainText('chatgpt/gpt-test · unavailable');
  await picker.click();
  await page.getByRole('option',{name:'paid-model'}).click();
  await expect(picker).toHaveAttribute('title','paid/paid-model');
});

test('model reasoning effort follows capabilities and is sent in Quick Chat', async ({page, preferencesDaemon}) => {
  preferencesDaemon.stored = {epoch:1, layout:{}};
  await mockCatalog(page, [
    {provider:'ollama', id:'gpt-oss', accepted_efforts:['low','medium','high']},
    {provider:'zai', id:'glm-5.3', accepted_efforts:['low','high','max']},
    {provider:'ollama', id:'plain'},
  ]);
  await mockChat(page);
  const sent: Array<Record<string,unknown>> = [];
  await page.route('**/api/chat/send', route => {
    sent.push(route.request().postDataJSON());
    return route.fulfill({status:200, contentType:'text/event-stream', body:'event: chat_exchange\ndata: {"messages":[],"end_cursor":0}\n\n'});
  });
  await page.goto('/');
  const picker = page.getByRole('combobox', {name:'Chat model'});
  await picker.click();
  await page.getByRole('option', {name:'gpt-oss'}).click();
  const effort = page.getByRole('group', {name:'Reasoning effort'});
  await expect(effort.getByRole('button', {name:'Low', exact:true})).toBeVisible();
  await expect(effort.getByRole('button', {name:'Max', exact:true})).toHaveCount(0);
  await effort.getByRole('button', {name:'Low', exact:true}).click();
  await expect(picker).toHaveAttribute('title','ollama/gpt-oss · Low');
  await expect.poll(() => page.evaluate(() => {
    const bodies = Reflect.get(window, '__prefBodies') as Array<{body:{layout?:{chat_reasoning_preferences?:unknown}}}>;
    return bodies.filter(item => item.body.layout?.chat_reasoning_preferences).at(-1)?.body.layout?.chat_reasoning_preferences;
  })).toEqual([
    {session_id:'default', model:'ollama/gpt-oss', effort:'low'},
  ]);
  await page.getByRole('textbox',{name:'Message Botworks'}).fill('Test effort');
  await page.getByRole('button',{name:'Send message'}).click();
  await expect.poll(() => sent[0]?.reasoning_effort).toBe('low');
  await picker.click();
  await page.getByRole('option',{name:'glm-5.3'}).click();
  await expect(effort.getByRole('button',{name:'Medium',exact:true})).toHaveCount(0);
  await expect(effort.getByRole('button',{name:'Max',exact:true})).toBeVisible();
  await effort.getByRole('button',{name:'Max',exact:true}).click();
  await expect(picker).toHaveAttribute('title','zai/glm-5.3 · Max');
  await page.setViewportSize({width:390,height:844});
  await picker.click();
  await page.getByRole('option',{name:'gpt-oss'}).click();
  await expect(effort.getByRole('button',{name:'Low',exact:true})).toHaveAttribute('aria-pressed','true');
  await page.keyboard.press('Escape');
  await picker.click();
  await page.getByRole('option',{name:'plain'}).click();
  await expect(effort).toHaveCount(0);
});

test('saved effort reaches admission even before catalog discovery completes', async ({page, preferencesDaemon}) => {
  preferencesDaemon.stored = {epoch:1, layout:{chat_reasoning_preferences:[{session_id:'default', model:'ollama/gpt-oss', effort:'low'}]}};
  await page.route('**/api/chat/default-model', route => route.fulfill({json:{model:'ollama/gpt-oss'}}));
  await mockChat(page);
  let unblock!: () => void;
  const gate = new Promise<void>(resolve => unblock = resolve);
  await page.route('**/api/models', async route => {
    await gate;
    await route.fulfill({json:{models:[{provider:'ollama',id:'gpt-oss',chat_capability:'chat',accepted_efforts:['low','high']}]}});
  });
  let sent: Record<string,unknown> | undefined;
  await page.route('**/api/chat/send', route => {
    sent = route.request().postDataJSON();
    return route.fulfill({status:200,contentType:'text/event-stream',body:'event: chat_exchange\ndata: {"messages":[],"end_cursor":0}\n\n'});
  });
  try {
    await page.goto('/');
    await page.getByRole('textbox',{name:'Message Botworks'}).fill('Test saved effort');
    const send = page.getByRole('button',{name:'Send message'});
    await expect(send).toBeEnabled();
    await send.click();
    await expect.poll(() => sent?.reasoning_effort).toBe('low');
  } finally { unblock(); }
});

test('reasoning choices wait for preference hydration and preserve other conversations', async ({page}) => {
  await mockCatalog(page,[{provider:'ollama',id:'gpt-oss',accepted_efforts:['low','high']}]);
  await mockChat(page);
  let unblock!: () => void;
  const gate = new Promise<void>(resolve => unblock = resolve);
  const previous = {session_id:'other',model:'ollama/gpt-oss',effort:'high'};
  await page.route('**/api/ui/preferences', async route => {
    await gate;
    await route.fulfill({json:{epoch:1,layout:{chat_reasoning_preferences:[previous]}}});
  });
  try {
    await page.goto('/');
    await page.getByRole('combobox',{name:'Chat model'}).click();
    await page.getByRole('option',{name:'gpt-oss'}).click();
    const low = page.getByRole('group',{name:'Reasoning effort'}).getByRole('button',{name:'Low',exact:true});
    await expect(low).toBeDisabled();
    unblock();
    await expect(low).toBeEnabled();
    await low.click();
    await expect.poll(() => page.evaluate(() => {
      const bodies = Reflect.get(window,'__prefBodies') as Array<{body:{layout?:{chat_reasoning_preferences?:unknown}}}>;
      return bodies.filter(item => item.body.layout?.chat_reasoning_preferences).at(-1)?.body.layout?.chat_reasoning_preferences;
    })).toEqual([{session_id:'default',model:'ollama/gpt-oss',effort:'low'},previous]);
  } finally { unblock(); }
});

test('explicit model choice survives a reload when daemon last-used model differs', async ({page, preferencesDaemon}) => {
  preferencesDaemon.stored = {epoch:1, layout:{recent_chat_models:['zai/glm-5.3']}};
  await page.route('**/api/chat/default-model', route => route.fulfill({json:{model:'openrouter/z-ai/glm-5.4'}}));
  await mockCatalog(page, [
    {provider:'zai',id:'glm-5.3',accepted_efforts:['low','high','max']},
    {provider:'ollama',id:'gpt-oss',accepted_efforts:['low','high']},
    {provider:'openrouter',id:'z-ai/glm-5.4',accepted_efforts:['low','high','max']},
  ]);
  await mockChat(page);
  let sent: Record<string,unknown> | undefined;
  await page.route('**/api/chat/send', route => {
    sent=route.request().postDataJSON();
    return route.fulfill({status:200,contentType:'text/event-stream',body:'event: chat_exchange\ndata: {"messages":[],"end_cursor":0}\n\n'});
  });
  await page.goto('/');
  const picker=page.getByRole('combobox',{name:'Chat model'});
  await expect(picker).toHaveAttribute('title','zai/glm-5.3');
  await picker.click();
  await page.getByRole('option',{name:'gpt-oss'}).click();
  await page.getByRole('group',{name:'Reasoning effort'}).getByRole('button',{name:'Low',exact:true}).click();
  const saved = () => page.evaluate(() => {
    const bodies = Reflect.get(window,'__prefBodies') as Array<{body:{layout?: {chat_model_preferences?: unknown}}}>;
    return bodies.filter(item=>item.body.layout?.chat_model_preferences).at(-1)?.body.layout;
  });
  await expect.poll(async () => (await saved())?.chat_model_preferences).toEqual([{session_id:'default',model:'ollama/gpt-oss'}]);
  preferencesDaemon.stored = {epoch:2,layout:await saved()};
  await page.reload();
  await expect(picker).toHaveAttribute('title','ollama/gpt-oss · Low');
  await page.getByRole('textbox',{name:'Message Botworks'}).fill('Check selection');
  await page.getByRole('button',{name:'Send message'}).click();
  await expect.poll(()=>sent?.model).toBe('ollama/gpt-oss');
  expect(sent?.reasoning_effort).toBe('low');
});

test('unavailable saved model requires a new selection rather than inheriting OpenRouter', async ({page, preferencesDaemon}) => {
  preferencesDaemon.stored = {epoch:1,layout:{chat_model_preferences:[{session_id:'default',model:'zai/old'}]}};
  await page.route('**/api/chat/default-model', route=>route.fulfill({json:{model:'openrouter/z-ai/glm-5.4'}}));
  await mockCatalog(page,[{provider:'openrouter',id:'z-ai/glm-5.4'}]);
  await mockChat(page);
  await page.goto('/');
  await expect(page.getByRole('combobox',{name:'Chat model'})).toHaveText('Select a model');
  await page.getByRole('textbox',{name:'Message Botworks'}).fill('Keep this draft');
  await expect(page.getByRole('button',{name:'Send message'})).toBeDisabled();
});
