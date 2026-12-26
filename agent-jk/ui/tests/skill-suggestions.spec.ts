import { test, expect, type Page } from './helpers';

// U2 — the suggestions card (`@scenario:skills.suggestions`): two switches in
// Settings → Skills, each saving at once like the card above it; only models
// served on this device are offered as the ranker, because it reads people's
// messages; and the status line is the daemon's probe, naming a problem and
// the way back.

const PROVIDERS = [
  { name: 'ollama', type: 'openai-compatible', base_url: 'http://127.0.0.1:11434', origin: 'file', credential_status: 'none' },
  { name: 'cloud', type: 'openai-compatible', base_url: 'https://api.example.com/v1', origin: 'file', credential_status: 'none' },
  { name: 'sneaky', type: 'openai-compatible', base_url: 'http://127.evil.com:11434', origin: 'file', credential_status: 'none' },
];
const MODELS = [
  { provider: 'ollama', id: 'decision:latest' },
  { provider: 'ollama', id: 'gone' },
  { provider: 'ollama', id: 'missing' },
  { provider: 'ollama', id: 'remote' },
  { provider: 'cloud', id: 'big-model' },
  { provider: 'sneaky', id: 'trap' },
];

async function mockSettings(page: Page) {
  let settings = { enabled: true, decision_model: '' };
  const puts: { enabled: boolean; decision_model: string }[] = [];
  const status = (): string => {
    if (!settings.enabled) return 'off';
    if (settings.decision_model === '') return 'no_model';
    if (settings.decision_model === 'ollama/decision:latest') return 'ready';
    if (settings.decision_model === 'ollama/gone') return 'not_reachable';
    if (settings.decision_model === 'ollama/remote') return 'not_local';
    return 'not_installed';
  };
  await page.route('**/api/models', (route) => route.fulfill({ json: { models: MODELS, refreshed_at: {} } }));
  await page.route('**/api/chat/default-model', (route) => route.fulfill({ json: { model: 'ollama/decision:latest' } }));
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [], load_errors: [] } }));
  await page.route('**/api/providers', (route) => route.fulfill({ json: { providers: PROVIDERS } }));
  await page.route('**/api/skills', (route) => route.fulfill({ json: { skills: [], load_errors: [] } }));
  await page.route('**/api/skill-sources/shared', (route) => route.fulfill({ json: { enabled: true, count: 3, directory: '/home/u/.agents/skills', operator: true } }));
  await page.route('**/api/skills/suggestions', (route) => {
    if (route.request().method() === 'PUT') {
      settings = route.request().postDataJSON();
      puts.push(settings);
    }
    return route.fulfill({ json: { ...settings, decision_model_status: status() } });
  });
  return { puts, current: () => settings };
}

async function openCard(page: Page) {
  await page.goto('/skills');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const settings = page.getByRole('dialog', { name: 'Settings' });
  await settings.getByRole('button', { name: 'Skills', exact: true }).click();
  const card = settings.getByTestId('skill-suggestions');
  await expect(card).toBeVisible();
  return card;
}

test('@scenario:skills.suggestions two switches, each saving at once: off says what still works', async ({ page }) => {
  const mock = await mockSettings(page);
  const card = await openCard(page);
  const suggest = card.getByRole('checkbox', { name: /Suggest skills to the model/ });
  const rank = card.getByRole('checkbox', { name: /Rank suggestions with a local decision model/ });
  await expect(suggest).toBeChecked();
  await expect(rank).not.toBeChecked();
  await expect(card.getByRole('status')).toContainText('Suggestions use the built-in ranker.');

  await suggest.uncheck();
  await expect.poll(() => mock.puts.at(-1)).toEqual({ enabled: false, decision_model: '' });
  await expect(card.getByRole('status')).toContainText('Off. The model can still search for and load a skill on its own');
  await expect(rank).toBeDisabled();

  await suggest.check();
  await expect.poll(() => mock.puts.at(-1)).toEqual({ enabled: true, decision_model: '' });
  await expect(rank).toBeEnabled();
});

test('@scenario:skills.suggestions only models served on this device are offered, and the status is the daemon\'s', async ({ page }) => {
  const mock = await mockSettings(page);
  const card = await openCard(page);
  const rank = card.getByRole('checkbox', { name: /Rank suggestions with a local decision model/ });

  await rank.check();
  const select = card.getByRole('combobox', { name: 'Decision model' });
  await expect(select).toBeVisible();
  await expect(card.getByRole('status')).toContainText('Choose a model to rank with.');
  await expect.poll(() => mock.puts.length).toBe(0); // nothing is saved until a model is chosen
  const options = await select.locator('option').allTextContents();
  expect(options).not.toContain('cloud/big-model'); // off the box: never a choice
  expect(options).not.toContain('sneaky/trap'); // nor a name that merely starts with the loopback prefix
  expect(options).toContain('ollama/decision:latest');

  await select.selectOption('ollama/decision:latest');
  await expect.poll(() => mock.puts.at(-1)).toEqual({ enabled: true, decision_model: 'ollama/decision:latest' });
  await expect(card.getByRole('status')).toContainText('Ready. Suggestions are ranked by ollama/decision:latest from your next message.');

  await select.selectOption('ollama/gone');
  await expect(card.getByRole('status')).toContainText("Can't reach ollama/gone right now. Suggestions use the built-in ranker until it answers.");

  await select.selectOption('ollama/missing');
  await expect(card.getByRole('status')).toContainText("isn't installed. Install it, or choose another model");

  await select.selectOption('ollama/remote');
  await expect(card.getByRole('status')).toContainText('ollama/remote is no longer served on this device. Choose a model served here');

  await rank.uncheck();
  await expect.poll(() => mock.puts.at(-1)).toEqual({ enabled: true, decision_model: '' });
  await expect(select).toHaveCount(0);
  await expect(card.getByRole('status')).toContainText('Suggestions use the built-in ranker.');

  // ticking and un-ticking with no model chosen saves nothing: there was nothing to save
  const saved = mock.puts.length;
  await rank.check();
  await expect(select).toBeVisible();
  await rank.uncheck();
  await expect(select).toHaveCount(0);
  await page.waitForTimeout(200);
  expect(mock.puts.length).toBe(saved);
});

test('@scenario:skills.suggestions with no model on this device, ranking says so and saves nothing', async ({ page }) => {
  const mock = await mockSettings(page);
  await page.route('**/api/models', (route) => route.fulfill({ json: { models: MODELS.filter((m) => m.provider === 'cloud'), refreshed_at: {} } }));
  const card = await openCard(page);
  await card.getByRole('checkbox', { name: /Rank suggestions with a local decision model/ }).check();
  await expect(card.getByRole('status')).toContainText('No decision model is served on this device.');
  await expect(card.getByRole('combobox', { name: 'Decision model' })).toBeDisabled();
  expect(mock.puts.length).toBe(0);
});
