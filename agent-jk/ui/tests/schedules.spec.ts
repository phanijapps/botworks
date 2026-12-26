import { test, expect, type Page } from './helpers';

// The Schedules main-area surface: sidebar row beside
// Configuration; CRUD with daemon-validated expressions.

async function mockChat(page: Page) {
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages: [], next_cursor: 0, truncated: false }) });
    }
    return route.fallback();
  });
  await page.route((url) => url.pathname === '/api/chat/default-model', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ model: 'zai/glm-5.3' }) }),
  );
}

test('schedules page lists the roster with cadence and next fire', async ({ page }) => {
  await mockChat(page);
  await page.route('**/api/schedules', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    return route.fulfill({
      status: 200, contentType: 'application/json',
      body: JSON.stringify({
        schedules: [
          { name: 'digest', schedule: '@daily', goal: 'Summarize the day.', agent: 'research-agent', next_fire: new Date(Date.now() + 3600_000).toISOString(), last_outcome: 'fired' },
        ],
      }),
    });
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Schedules' }).click();
  const list = page.getByRole('list', { name: 'Schedules' });
  await expect(list).toBeVisible();
  await expect(list).toContainText('digest');
  await expect(list).toContainText('Every day');
  await expect(list).toContainText('Summarize the day.');
  await expect(list).toContainText(/research.agent/i);
  await expect(list).toContainText('Next run');
  await expect(list).toContainText('Ran');
});

test('create rejects an invalid expression inline (daemon parse error)', async ({ page }) => {
  await mockChat(page);
  let created = false;
  await page.route('**/api/schedules', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ schedules: [] }) });
    }
    if (route.request().method() === 'POST') {
      const body = route.request().postDataJSON() as { schedule: string };
      if (body.schedule.includes('bad')) {
        return route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ code: 'invalid_schedule', message: 'scheduler: invalid expression "bad": expected 5 to 6 fields' }) });
      }
      created = true;
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ name: 'ok' }) });
    }
    return route.fallback();
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Schedules' }).click();
  await page.getByRole('button', { name: 'New schedule' }).click();
  await page.getByLabel('Name').fill('test-sched');
  await page.getByLabel('Repeat').selectOption('custom');
  await page.getByLabel(/Schedule \(cron\)/).fill('bad expr');
  await page.getByLabel('Goal').fill('Do things.');
  await page.getByRole('button', { name: 'Create' }).click();
  await expect(page.getByRole('alert')).toContainText('invalid expression');
  expect(created).toBe(false);
  // Fix the expression → creates.
  await page.getByLabel(/Schedule \(cron\)/).fill('@daily');
  await page.getByRole('button', { name: 'Create' }).click();
  await expect(page.getByRole('dialog', { name: 'New schedule' })).toHaveCount(0, { timeout: 3000 });
  expect(created).toBe(true);
});

test('empty state teaches the concept', async ({ page }) => {
  await mockChat(page);
  await page.route('**/api/schedules', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ schedules: [] }) }),
  );
  await page.goto('/');
  await page.getByRole('button', { name: 'Schedules' }).click();
  await expect(page.getByText('No schedules')).toBeVisible();
  await expect(page.getByText(/Schedule a goal for an agent/i)).toBeVisible();
});

test('schedule assignments persist and History opens the named schedule session', async ({ page }) => {
  const schedule = { name: 'digest', goal: 'Summarize the day.', schedule: '@daily', agent: 'research-agent', model: 'local/fast' };
  let draft: Record<string, unknown> | undefined;
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [{ name: 'research-agent', type: 'ward', ward: 'markets', display_name: 'Research Agent' }] } }));
  await page.route('**/api/models', (route) => route.fulfill({ json: { models: [{ provider: 'local', id: 'fast' }] } }));
  await page.route('**/api/schedules', (route) => {
    if (route.request().method() === 'POST') {
      draft = route.request().postDataJSON();
      return route.fulfill({ status: 201, json: schedule });
    }
    return route.fulfill({ json: { schedules: draft ? [schedule] : [] } });
  });
  await page.route('**/api/sessions?*', (route) => route.fulfill({ json: { sessions: [
    { id: 'default', type: 'chat', status: 'completed' },
    { id: 'sched-digest', title: 'Daily digest', type: 'research', status: 'completed' },
  ] } }));
  await page.route('**/api/sessions/sched-digest/state', (route) =>
    route.fulfill({ json: { session: { id: 'sched-digest', title: 'Daily digest', type: 'research', status: 'completed' }, executions: [] } }));
  await mockChat(page);
  await page.goto('/schedules');
  const launcher = page.getByRole('button', { name: 'New schedule' });
  await launcher.click();
  const form = page.getByRole('dialog', { name: 'New schedule' });
  await expect(form.getByLabel('Name')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(launcher).toBeFocused();
  await launcher.click();
  await form.getByLabel('Name').fill(schedule.name);
  await form.getByLabel('Goal').fill(schedule.goal);
  await form.getByLabel('Agent (optional)').selectOption(schedule.agent);
  await form.getByLabel('Model (optional)').selectOption(schedule.model);
  await form.getByRole('button', { name: 'Create' }).click();
  await expect.poll(() => draft).toMatchObject(schedule);
  await page.getByRole('button', { name: 'History for digest' }).click();
  await expect(page).toHaveURL(/\/research\/sched-digest$/);
});

test('schedule list and deletion failures preserve the roster and show recovery', async ({ page }) => {
  const schedule = { name: 'digest', goal: 'Summarize.', schedule: '@daily' };
  let online = false;
  await page.route('**/api/schedules', (route) => online
    ? route.fulfill({ json: { schedules: [schedule] } })
    : route.fulfill({ status: 503, json: {} }));
  await page.route('**/api/schedules/digest', (route) => route.fulfill({ status: 503, json: {} }));
  await page.goto('/schedules');
  await expect(page.getByRole('alert')).toHaveText('Could not load schedules.');
  await expect(page.getByText('No schedules', { exact: true })).toHaveCount(0);
  online = true;
  await page.getByRole('button', { name: 'Retry' }).click();
  const list = page.getByRole('list', { name: 'Schedules' });
  await expect(list).toContainText('digest');
  await page.getByRole('button', { name: 'Delete digest' }).click();
  const confirm = page.getByRole('dialog', { name: 'Delete schedule' });
  await confirm.getByRole('button', { name: 'Delete schedule' }).click();
  await expect(confirm.getByRole('alert')).toHaveText('Could not delete this schedule. Try again.');
  await page.keyboard.press('Escape');
  await expect(list).toContainText('digest');
});

test('an existing companion schedule can be reassigned to a ward agent', async ({ page }) => {
  let schedule = { name: 'digest', goal: 'Summarize.', schedule: '@daily', agent: 'reviewer' };
  await page.route('**/api/agents', (route) => route.fulfill({ json: { agents: [
    { name: 'reviewer', type: 'companion' },
    { name: 'lead', type: 'ward', ward: 'release', display_name: 'Release Lead' },
  ] } }));
  await page.route('**/api/models', (route) => route.fulfill({ json: { models: [] } }));
  await page.route('**/api/schedules', (route) => route.fulfill({ json: { schedules: [schedule] } }));
  await page.route('**/api/schedules/digest', (route) => {
    schedule = route.request().postDataJSON();
    return route.fulfill({ json: schedule });
  });
  await page.goto('/schedules');
  await expect(page.getByText('This schedule needs a ward agent.', { exact: false })).toBeVisible();
  await page.getByRole('button', { name: 'Edit digest' }).click();
  const form = page.getByRole('dialog', { name: 'Edit schedule' });
  await form.getByLabel('Agent (optional)').selectOption('lead');
  await form.getByRole('button', { name: 'Save changes' }).click();
  await expect.poll(() => schedule.agent).toBe('lead');
  await expect(page.getByText('This schedule needs a ward agent.', { exact: false })).toHaveCount(0);
});
