import AxeBuilder from '@axe-core/playwright';
import { test, expect, type Page } from './helpers';

const operator = 'test-operator-only';
const root = '/api/admin/connectors';
const future = '2031-01-01T00:00:00Z';
const routePolicy = {
  id: 'records-inbox', enabled: true, agent: 'research-lead', event_type: 'message.received',
  match: { conversation_id: 'room-a' }, session_policy: 'per_origin', reply_mode: 'same_origin',
};
const actionPolicy = { operation: { name: 'records.lookup', version: 1 }, agent: 'research-lead', scope: 'collection-a', effective: true };
const impact = {
  connection_id: 'account-a', app_id: 'fixture-app', launch_id: 'fixture-worker',
  generation: 1, routes: ['records-inbox'], events: 1, pending_events: 0,
  pending_jobs: 1, begun_jobs: 0, unknown_jobs: [], unknown_attempts: [],
};

async function mockConnectors(page: Page, withEcho = false) {
  let echoEnabled = false;
  let disconnected = false;
  let pendingOAuth = false;
  let linked = false;
  let configured = false;
  let ordinary = { client_id: 'initial-client', subscribe: false, retry_count: 2 };
  let appRevision = 'app-1';
  let previews = 0;
  let operation: { operation_id: string; preview: unknown; affected: typeof impact[]; local_status: string; applied_at: string; cleanup: unknown[] } | undefined;
  const operations: { id: string; body: { input: { scope: string; target_id: string; action: string }; revision: string } }[] = [];
  const sentSecrets: unknown[] = [];
  let inventoryRequests = 0;
  const desktopSession = "desktop-session-fixture";
  let reviewed = 0;
  let installed = 0;
  let selectedArchive = false;
  const commit = 'a'.repeat(40);
  const packageReview = {
    id: 'smtp-example', label: 'SMTP Mail', version: '1.0.0', review_id: 'reviewed-smtp',
    git_url: 'https://github.example.test/team/smtp', commit, runtime: 'python', entrypoint: 'worker.py',
    event_types: [], job_kinds: [], fields: [{ key: 'server', label: 'Mail server', scope: 'connection', kind: 'text', required: true }],
  };

  const { git_url: _source, ...archiveManifest } = packageReview;
  const archiveReview = { ...archiveManifest, commit: 'b'.repeat(64) };

  await page.route((url) => url.pathname.startsWith('/api/'), async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/agents' && withEcho) return route.fulfill({ json: { agents: [{ name: 'lead', display_name: 'Lead', type: 'ward' }] } });
    if (path === '/api/chat/messages') return route.fulfill({ json: { messages: [], next_cursor: 0, truncated: false } });
    if (path.startsWith('/api/ui/preferences')) return route.fallback();
    if (!path.startsWith(root)) return route.fulfill({ status: 404, json: {} });
    if (path === root + '/desktop-session') {
      expect(route.request().postDataJSON()).toEqual({ ticket: 'desktop-fixture-ticket' });
      return route.fulfill({ json: { session: desktopSession } });
    }
    if (route.request().headers()['x-karta-connector-session'] !== desktopSession && route.request().headers().authorization !== `Bearer ${operator}`) {
      return route.fulfill({ status: 401, json: { code: 'unauthorized' } });
    }
    const method = route.request().method();
    if (path === root + '/packages/review') {
      expect(route.request().postDataJSON()).toEqual({ git_url: packageReview.git_url });
      reviewed++;
      return route.fulfill({ json: packageReview });
    }
    if (path === root + '/packages/review-zip') {
      expect(route.request().headers()['content-type']).toBe('application/zip');
      expect(route.request().postDataBuffer()).toEqual(Buffer.from('fixture archive bytes'));
      selectedArchive = true;
      reviewed++;
      return route.fulfill({ json: archiveReview });
    }
    if (path === root + '/packages/reviewed-smtp') {
      const pinned = selectedArchive ? archiveReview : packageReview;
      expect(route.request().postDataJSON()).toEqual({ commit: pinned.commit });
      installed++;
      return route.fulfill({ json: pinned });
    }
    if (path === root + '/connections/echo/activate' && withEcho) {
      expect(route.request().postDataJSON()).toEqual({ agent: 'lead', scope: 'local', automatic_start: true });
      echoEnabled = true;
      return route.fulfill({ status: 204 });
    }
    if (path === root) {
      inventoryRequests++;
      return route.fulfill({ json: {
        apps: [{ id: 'fixture-app', label: 'Record catalog', connections: [
          {
            id: 'account-a', enabled: !disconnected, retired: disconnected, app_paused: false,
            oauth_supported: true, worker_status: disconnected ? 'disabled' : 'manifest_received',
            routes: [routePolicy], action_grants: [actionPolicy], latest_operation_id: operation?.operation_id,
          },
          {
            id: 'account-b', enabled: true, retired: false, app_paused: false, oauth_supported: true,
            worker_status: 'awaiting_announcement', routes: [], action_grants: [],
          },
          {
            id: 'account-c', enabled: false, retired: false, app_paused: false, oauth_supported: false,
            worker_status: 'disabled', routes: [], action_grants: [],
          },
        ] }, ...(installed ? [{ id: 'smtp-example', label: 'SMTP Mail', connections: [
          { id: 'smtp-example', enabled: false, retired: false, app_paused: false, routes: [], action_grants: [],
            oauth_supported: false, worker_status: 'disabled' },
        ] }] : []), ...(withEcho ? [{ id: 'echo', label: 'Echo', connections: [{
          id: 'echo', enabled: echoEnabled, retired: false, app_paused: false, routes: [],
          oauth_supported: false, worker_status: echoEnabled ? 'manifest_received' : 'disabled',
          action_grants: echoEnabled ? [{ operation: { name: 'echo.text', version: 1 }, agent: 'lead', scope: 'local', effective: true }] : [],
          ...(echoEnabled ? {} : { activation: { runtime: 'python', actions: [{ name: 'echo.text', version: 1 }], integrity_recorded: false } }),
        }] }] : [])],
      } });
    }
    const baseView = {
      definition_id: 'fixture', setup_version: 1, label: 'Record catalog', steps: [], secrets: {}, values: {},
      authorization: linked ? 'linked' : 'unlinked', event_source: 'unconfigured', granted_scopes: linked ? ['records.read'] : [],
      requested_scopes: ['records.read', 'records.write'], event_types: [], job_kinds: [],
      event_scope_requirements: {}, job_scope_requirements: {},
    };
    if (path === root + '/setup/app/fixture-app' || path === root + '/setup/app/fixture-app/secrets/client_secret') {
      if (method === 'PUT') {
        const body = route.request().postDataJSON();
        expect(body.revision).toBe(appRevision);
        if (path.endsWith('/client_secret')) {
          sentSecrets.push(body);
          configured = body.value !== '';
        } else ordinary = body.values;
        appRevision += '-changed';
      }
      return route.fulfill({ json: {
        ...baseView, id: 'fixture-app', scope: 'app', revision: appRevision, values: ordinary,
        secrets: { client_secret: configured ? 'configured' : 'missing' },
        fields: [
          { key: 'client_id', label: 'Client ID', scope: 'app', kind: 'text', required: true },
          { key: 'subscribe', label: 'Subscribe', scope: 'app', kind: 'boolean', required: false },
          { key: 'retry_count', label: 'Retry count', scope: 'app', kind: 'integer', required: false },
          { key: 'client_secret', label: 'Client secret', scope: 'app', kind: 'secret_reference', required: true },
        ],
      } });
    }
    if (path.endsWith('/oauth/start')) {
      pendingOAuth = true;
      return route.fulfill({ json: { authorization_url: 'http://127.0.0.1:9999/authorize?state=oauth-fixture', expires_at: future } });
    }
    if (path.endsWith('/oauth/complete')) {
      expect(route.request().postDataJSON()).toEqual({ redirect_url: 'http://127.0.0.1:9998/callback?code=fixture-code&state=oauth-fixture' });
      pendingOAuth = false;
      linked = true;
    }
    if (path.includes('/setup/connection/')) {
      return route.fulfill({ json: {
        ...baseView, id: path.split('/')[6], scope: 'connection', revision: 'connection-1', fields: [],
        authorization: disconnected ? 'revoked' : linked ? 'linked' : 'unlinked',
        granted_scopes: linked && !disconnected ? ['records.read'] : [],
        oauth_pending_until: pendingOAuth ? future : undefined,
      } });
    }
    if (path.endsWith('/lifecycle/preview')) {
      const input = route.request().postDataJSON();
      expect(input).toEqual({ action: 'disconnect', scope: 'connection', target_id: 'account-a' });
      return route.fulfill({ json: { input, revision: String(++previews).repeat(64), affected: [impact], blockers: [], cleanup: [], managed_files: [] } });
    }
    if (path.includes('/lifecycle/operations/')) {
      const id = path.split('/').at(-1)!;
      if (method === 'GET') {
        return operation?.operation_id === id ? route.fulfill({ json: operation }) : route.fulfill({ status: 404, json: { code: 'not_found' } });
      }
      const body = route.request().postDataJSON();
      operations.push({ id, body });
      if (operations.length === 1) return route.fulfill({ status: 409, json: { code: 'stale_preview' } });
      disconnected = true;
      operation = {
        operation_id: id, preview: { ...body, affected: [impact], cleanup: [], blockers: [], managed_files: [] },
        affected: [impact], local_status: 'applied', applied_at: '2026-12-17T12:00:00Z', cleanup: [],
      };
      return route.abort('failed');
    }
    return route.fulfill({ status: 404, json: { code: 'not_found' } });
  });

  return { operations, sentSecrets, ordinary: () => ordinary, inventoryRequests: () => inventoryRequests, reviewed: () => reviewed, installed: () => installed };
}

async function openConnectorWorkspace(page: Page) {
  const destination = page.getByRole('button', { name: 'Connectors', exact: true });
  if (!(await destination.isVisible())) await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await destination.click();
  await expect(page).toHaveURL(/\/connectors$/);
  return page.getByRole('region', { name: 'Connectors', exact: true });
}

async function openConnectors(page: Page, token = operator) {
  const workspace = await openConnectorWorkspace(page);
  await workspace.getByLabel('Operator token').fill(token);
  await workspace.getByRole('button', { name: 'Unlock connectors' }).click();
  return workspace;
}

test('connector settings uses operator authority and typed descriptor fields', async ({ page }) => {
  const fixture = await mockConnectors(page);
  await page.goto('/');
  expect(fixture.inventoryRequests()).toBe(0);
  const dialog = await openConnectors(page, 'wrong-token');
  await expect(dialog.getByRole('alert')).toHaveText('Enter the current operator token.');
  await dialog.getByLabel('Operator token').fill(operator);
  await dialog.getByRole('button', { name: 'Unlock connectors' }).click();
  await expect(dialog.getByText('Manifest received')).toBeVisible();
  await expect(dialog.getByText('Not linked', { exact: true })).toBeVisible();
  await expect(dialog.getByText('Unconfigured', { exact: true })).toBeVisible();
  await expect(dialog.getByText(/research-lead/).first()).toBeVisible();
  await expect(dialog.getByText('records.lookup v1')).toBeVisible();
  await dialog.getByRole('button', { name: /fixture-app app settings/ }).click();
  await dialog.getByLabel('Client ID').fill('changed-client');
  await dialog.getByRole('combobox', { name: 'Subscribe', exact: true }).selectOption('true');
  const count = dialog.getByRole('spinbutton', { name: 'Retry count' });
  await count.fill('9007199254740992');
  await dialog.getByRole('button', { name: 'Save settings' }).click();
  expect(fixture.ordinary().retry_count).toBe(2);
  await expect(count).toHaveValue('9007199254740992');
  await count.fill('4');
  await dialog.getByRole('button', { name: 'Save settings' }).click();
  await expect(dialog.getByRole('status')).toHaveText('Settings saved.');
  expect(fixture.ordinary()).toEqual({ client_id: 'changed-client', subscribe: true, retry_count: 4 });
  await dialog.getByLabel('Client secret', { exact: true }).fill('temporary-write-only-secret');
  await dialog.getByRole('button', { name: 'Save Client secret' }).click();
  await expect(dialog.getByLabel('Client secret', { exact: true })).toHaveValue('');
  await expect(dialog.getByRole('status')).toHaveText('Secret saved.');
  expect(fixture.sentSecrets).toEqual([{ revision: 'app-1-changed', value: 'temporary-write-only-secret' }]);
  expect(await page.evaluate(() => JSON.stringify({ localStorage, sessionStorage }))).not.toMatch(/temporary-write-only-secret|test-operator-only/);
  await dialog.getByRole('button', { name: 'account-c Disabled' }).click();
  await expect(dialog.getByText('Reactivation requires an approved newer registration generation and worker credential.')).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Enable…' })).toHaveCount(0);
});

test('connector settings resumes authorization and preserves scope across stale preview and lost apply', async ({ page }) => {
  const fixture = await mockConnectors(page);
  await page.setViewportSize({ width: 375, height: 700 });
  await page.goto('/');
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  let dialog = await openConnectors(page);
  await dialog.getByRole('button', { name: 'Link account' }).click();
  await expect(dialog.getByRole('link', { name: 'Open provider authorization' })).toHaveAttribute('href', /oauth-fixture/);
  await page.goto('/');
  dialog = await openConnectors(page);
  await expect(dialog.getByRole('link', { name: 'Open provider authorization' })).toHaveCount(0);
  await dialog.getByLabel('Callback URL').fill('http://127.0.0.1:9998/callback?code=fixture-code&state=oauth-fixture');
  await dialog.getByRole('button', { name: 'Complete authorization' }).click();
  await expect(dialog.getByText('Linked', { exact: true })).toBeVisible();
  await expect(dialog.getByText('Granted scopes: records.read.')).toBeVisible();

  await dialog.getByRole('button', { name: 'Disconnect…' }).click();
  await expect(dialog.getByRole('heading', { name: 'Review disconnect for account-a' })).toBeFocused();
  expect(fixture.operations).toHaveLength(0);
  await dialog.getByRole('button', { name: 'Confirm disconnect' }).click();
  await expect(dialog.getByRole('alert')).toHaveText('Connector state changed. Review a new preview before applying.');
  await expect(dialog.getByRole('button', { name: 'Confirm disconnect' })).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Disconnect…' }).click();
  await dialog.getByRole('button', { name: 'Confirm disconnect' }).click();
  await dialog.getByRole('button', { name: 'Check operation' }).click();
  await expect(dialog.getByRole('heading', { name: 'Latest operation' })).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'account-a Disconnected' })).toBeVisible();
  await expect(dialog.getByText('Authorization revoked', { exact: true })).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'account-b Enabled' })).toBeVisible();
  expect(fixture.operations).toHaveLength(2);
  expect(fixture.operations.map(({ body }) => body.revision)).toEqual(['1'.repeat(64), '2'.repeat(64)]);
  await page.goto('/');
  dialog = await openConnectors(page);
  await expect(dialog.getByRole('heading', { name: 'Latest operation' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  const violations = await new AxeBuilder({ page }).include('section[aria-label="Connectors"]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
  expect(violations.violations).toEqual([]);
});

test('mobile Connectors displays read-only summaries without operator authority', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  let operatorRequests = 0;
  let summaryRequests = 0;
  await page.route('http://workspace.test/**', async (route) => {
    const requested = new URL(route.request().url());
    if (requested.pathname.startsWith('/api/ui/preferences')) return route.fallback();
    if (requested.pathname === '/api/connectors') {
      summaryRequests++;
      expect(route.request().headers()['authorization']).toBeUndefined();
      return route.fulfill({ json: { apps: [{ id: 'echo', label: 'Echo', enabled: false }, { id: 'smtp', label: 'SMTP', enabled: true }] } });
    }
    if (requested.pathname.startsWith('/api/admin/connectors')) {
      operatorRequests++;
      return route.fulfill({ status: 403, json: { code: 'loopback_required' } });
    }
    if (requested.pathname.startsWith('/api/')) return route.fulfill({ status: 404, json: {} });
    const response = await route.fetch({ url: `http://127.0.0.1:9245${requested.pathname}${requested.search}` });
    return route.fulfill({ response });
  });
  await page.goto('http://workspace.test/');
  const dialog = await openConnectorWorkspace(page);
  await expect(dialog.getByRole('button', { name: 'Request mobile access' })).toBeVisible();
  const list = dialog.getByRole('list', { name: 'Registered connectors' });
  await expect(list.getByRole('listitem').filter({ hasText: 'Echo' })).toHaveText('EchoDisabled');
  await expect(list.getByRole('listitem').filter({ hasText: 'SMTP' })).toHaveText('SMTPEnabled');
  await expect(dialog.getByRole('button', { name: 'Add connector' })).toHaveCount(0);
  await expect(dialog.getByRole('button', { name: 'Enable connector' })).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Refresh connectors' }).click();
  await expect.poll(() => summaryRequests).toBe(2);
  await expect(dialog.getByLabel('Operator token')).toHaveCount(0);
  const blocked = await page.evaluate(async (clientPath) => {
    const { connectorOperator } = await import(clientPath);
    try {
      await connectorOperator.inventory('operator-must-not-leave-host', new AbortController().signal);
      return '';
    } catch (error) {
      return (error as { code?: string }).code;
    }
  }, '/src/shared/api/client.ts');
  expect(blocked).toBe('loopback_required');
  expect(operatorRequests).toBe(0);
});

test('mobile requests approval and enables an installed connector', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  let approved = false;
  let enabled = false;
  const credential = 'fixture-mobile-credential';
  const code = 'MATCHCODE';
  let starts = 0;
  await page.route('http://workspace.test/**', async (route) => {
    const requested = new URL(route.request().url());
    if (requested.pathname.startsWith('/api/ui/preferences')) return route.fallback();
    if (requested.pathname === '/api/agents') return route.fulfill({ json: { agents: [{ name: 'lead', type: 'ward' }] } });
    if (requested.pathname === '/api/connectors') return route.fulfill({ json: { apps: [{ id: 'echo', label: 'Echo', enabled }] } });
    if (requested.pathname === '/api/connectors/mobile-access' && route.request().method() === 'POST') return route.fulfill({ json: { code, credential } });
    if (requested.pathname.startsWith('/api/connectors/mobile-access')) {
      expect(route.request().headers()['x-karta-connector-mobile-session']).toBe(credential);
      if (requested.pathname.endsWith('/activate')) {
        expect(approved).toBe(true);
        expect(route.request().postDataJSON()).toEqual({ agent: 'lead', scope: 'local' });
        enabled = true; starts++;
        return route.fulfill({ status: 204 });
      }
      return route.fulfill({ json: { approval: { state: approved ? 'approved' : 'pending', code }, offers: approved && !enabled ? [{ id: 'echo', app_id: 'echo', enabled, activation: { runtime: 'python', integrity_recorded: true, actions: [{ name: 'echo.text', version: 1 }] } }] : [] } });
    }
    if (requested.pathname.startsWith('/api/admin/connectors')) throw new Error('Mobile must not call the operator API');
    if (requested.pathname.startsWith('/api/')) return route.fulfill({ status: 404, json: {} });
    const response = await route.fetch({ url: `http://127.0.0.1:9245${requested.pathname}${requested.search}` });
    return route.fulfill({ response });
  });
  await page.goto('http://workspace.test/');
  const workspace = await openConnectorWorkspace(page);
  await workspace.getByRole('button', { name: 'Request mobile access' }).click();
  await expect(workspace.getByText(code)).toBeVisible();
  await expect(workspace.getByRole('button', { name: 'Enable connector' })).toHaveCount(0);
  approved = true;
  await workspace.getByRole('button', { name: 'Refresh connectors' }).click();
  await workspace.getByRole('button', { name: 'Enable connector' }).click();
  await expect(workspace.getByLabel('Agent', { exact: true })).toHaveValue('lead');
  await workspace.getByRole('button', { name: 'Enable and start' }).click();
  await expect(workspace.getByRole('list', { name: 'Registered connectors' }).getByText('Enabled', { exact: true })).toBeVisible();
  await expect(workspace.getByRole('button', { name: 'Enable connector' })).toHaveCount(0);
  expect(starts).toBe(1);
  await expect(workspace.getByRole('button', { name: 'Add connector' })).toHaveCount(0);
});

test('desktop approves and revokes matching mobile access', async ({ page }) => {
  await mockConnectors(page, true);
  let state = 'pending';
  await page.route('**/api/admin/connectors/mobile-access', async (route) => {
    if (route.request().method() === 'PUT') {
      const decision = route.request().postDataJSON();
      expect(decision.code).toBe('MATCHCODE');
      state = decision.approve ? 'approved' : 'none';
    }
    return route.fulfill({ json: { state, ...(state !== 'none' ? { code: 'MATCHCODE' } : {}) } });
  });
  await page.goto('/#karta-connector=desktop-fixture-ticket');
  const workspace = await openConnectorWorkspace(page);
  await expect(workspace.getByRole('button', { name: 'Mobile access', exact: true })).toHaveCount(0);
  await expect(workspace.getByText('MATCHCODE', { exact: true })).toBeVisible();
  await workspace.getByRole('button', { name: 'Approve mobile access' }).click();
  await expect(workspace.getByRole('button', { name: 'Revoke mobile access' })).toBeVisible();
  await workspace.getByRole('button', { name: 'Revoke mobile access' }).click();
  await expect(workspace.getByRole('region', { name: 'Mobile access' })).toHaveCount(0);
});

test('desktop adds a pinned Git connector from the main sidebar without a token prompt', async ({ page }) => {
  const fixture = await mockConnectors(page);
  await page.goto('/#karta-connector=desktop-fixture-ticket');
  const workspace = await openConnectorWorkspace(page);
  const add = workspace.getByRole('button', { name: 'Add connector', exact: true });
  const refresh = workspace.getByRole('button', { name: 'Refresh connectors' });
  await expect(add).toBeVisible();
  await expect(workspace.getByLabel('Operator token')).toHaveCount(0);
  const beforeRefresh = fixture.inventoryRequests();
  await refresh.click();
  await expect.poll(fixture.inventoryRequests).toBe(beforeRefresh + 1);
  await add.click();
  await workspace.getByRole('menuitem', { name: /Git repository/ }).click();
  await workspace.getByLabel('Git URL').fill('https://github.example.test/team/smtp');
  await workspace.getByRole('button', { name: 'Review connector' }).click();
  await expect(workspace.getByRole('heading', { name: 'SMTP Mail' })).toBeFocused();
  await expect(workspace.getByText('a'.repeat(40))).toBeVisible();
  expect(fixture.reviewed()).toBe(1);
  expect(fixture.installed()).toBe(0);
  await workspace.getByRole('button', { name: 'Add reviewed connector' }).click();
  await expect(workspace.getByRole('button', { name: 'SMTP Mail Disabled' })).toBeVisible();
  expect(fixture.installed()).toBe(1);
});

test('desktop reviews a selected local ZIP before importing it', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 });
  const fixture = await mockConnectors(page);
  await page.goto('/#karta-connector=desktop-fixture-ticket');
  const workspace = await openConnectorWorkspace(page);
  await workspace.getByRole('button', { name: 'Add connector', exact: true }).click();
  const menu = workspace.getByRole('menu', { name: 'Add connector' });
  const bounds = await menu.boundingBox();
  expect(bounds!.x).toBeGreaterThanOrEqual(0);
  expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(390);
  expect(bounds!.y).toBeGreaterThanOrEqual(0);
  expect(bounds!.y + bounds!.height).toBeLessThanOrEqual(800);
  await menu.getByRole('menuitem', { name: /Local ZIP file/ }).click();
  const file = workspace.getByLabel('Connector ZIP');
  await file.setInputFiles({ name: 'smtp.zip', mimeType: 'application/zip', buffer: Buffer.from('fixture archive bytes') });
  expect(fixture.reviewed()).toBe(0);
  await workspace.getByRole('button', { name: 'Review connector' }).click();
  await expect(workspace.getByText('ZIP SHA-256')).toBeVisible();
  await expect(workspace.getByText('b'.repeat(64))).toBeVisible();
  expect(fixture.installed()).toBe(0);
  await workspace.getByRole('button', { name: 'Edit source' }).click();
  await expect(file).toBeFocused();
  expect(await file.evaluate((input: HTMLInputElement) => input.files?.[0]?.name)).toBe('smtp.zip');
  await workspace.getByRole('button', { name: 'Review connector' }).click();
  await expect(workspace.getByText('ZIP SHA-256')).toBeVisible();
  expect(fixture.reviewed()).toBe(2);
  await workspace.getByRole('button', { name: 'Add reviewed connector' }).click();
  await expect(workspace.getByRole('button', { name: 'SMTP Mail Disabled' })).toBeVisible();
  expect(fixture.installed()).toBe(1);
});

test('connector source menu supports keyboard selection and dismissal', async ({ page }) => {
  const fixture = await mockConnectors(page);
  await page.goto('/#karta-connector=desktop-fixture-ticket');
  const workspace = await openConnectorWorkspace(page);
  const add = workspace.getByRole('button', { name: 'Add connector', exact: true });
  const menu = workspace.getByRole('menu', { name: 'Add connector' });
  await add.focus();
  await add.press('ArrowDown');
  await expect(menu.getByRole('menuitem', { name: /Git repository/ })).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await expect(menu.getByRole('menuitem', { name: /Local ZIP file/ })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(menu).toBeHidden();
  await expect(add).toBeFocused();
  await add.press('Enter');
  await expect(menu).toBeVisible();
  await add.click();
  await expect(menu).toBeHidden();
  await add.click();
  await expect(menu).toBeVisible();
  await workspace.getByRole('heading', { name: 'Connectors', exact: true }).click();
  await expect(menu).toBeHidden();
  await add.click();
  await menu.getByRole('menuitem', { name: /Git repository/ }).click();
  await expect(workspace.getByLabel('Git URL')).toBeFocused();
  await workspace.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(add).toBeFocused();
  expect(fixture.reviewed()).toBe(0);
  expect(fixture.installed()).toBe(0);
});

test('eligible package installs enabled by default and displays its usage guide', async ({ page }) => {
  await mockConnectors(page, true);
  let installed = false;
  const review = { id: 'echo', label: 'Echo', version: '1.0.0', review_id: 'reviewed-echo', commit: 'b'.repeat(64), runtime: 'python', entrypoint: 'worker.py', event_types: [], job_kinds: ['action'], fields: [], activation: { runtime: 'python', integrity_recorded: true, actions: [{ name: 'echo.text', version: 1 }] } };
  await page.route('**/api/admin/connectors', route => route.fulfill({ json: { apps: installed ? [{ id: 'echo', label: 'Echo', version: '1.0.0', documentation: '# Echo guide\nUse `echo.text` to return your text.\n<img src="https://example.test/tracker" />', connections: [{ id: 'echo', enabled: true, retired: false, app_paused: false, worker_status: 'manifest_received', oauth_supported: false, routes: [], action_grants: [{ operation: { name: 'echo.text', version: 1 }, agent: 'lead', scope: 'local', effective: true }] }] }] : [] } }));
  await page.route('**/api/admin/connectors/packages/review-zip', route => route.fulfill({ json: review }));
  await page.route('**/api/admin/connectors/packages/reviewed-echo', route => {
    expect(route.request().postDataJSON()).toEqual({ commit: review.commit, activation: { agent: 'lead', scope: 'local', automatic_start: true } });
    installed = true;
    return route.fulfill({ json: { ...review, activation_result: 'enabled' } });
  });
  await page.goto('/#karta-connector=desktop-fixture-ticket');
  const workspace = await openConnectorWorkspace(page);
  await workspace.getByRole('button', { name: 'Add connector', exact: true }).click();
  await workspace.getByRole('menuitem', { name: /Local ZIP/ }).click();
  await workspace.getByLabel('Connector ZIP').setInputFiles({ name: 'echo.zip', mimeType: 'application/zip', buffer: Buffer.from('fixture') });
  await workspace.getByRole('button', { name: 'Review connector' }).click();
  await expect(workspace.getByLabel('Enable after installation')).toBeChecked();
  await expect(workspace.getByLabel('Start automatically when Botworks opens')).toBeChecked();
  await expect(workspace.getByLabel('Agent', { exact: true })).toHaveValue('lead');
  await workspace.getByRole('button', { name: 'Install and enable' }).click();
  await expect(workspace.getByRole('button', { name: 'echo Enabled' })).toBeVisible();
  await expect(workspace.getByRole('navigation', { name: 'Registered connectors' }).getByRole('button', { name: /echo/i })).toHaveCount(1);
  await expect(workspace.getByText('Connector installed and enabled.')).toBeVisible();
  const tabs = workspace.getByRole('tablist', { name: 'Connector sections' });
  const manage = tabs.getByRole('tab', { name: 'Manage' });
  const usage = tabs.getByRole('tab', { name: 'Usage guide' });
  await expect(manage).toHaveAttribute('aria-selected', 'true');
  await manage.focus();
  await manage.press('End');
  await expect(usage).toBeFocused();
  await expect(usage).toHaveAttribute('aria-selected', 'true');
  await expect(workspace.getByRole('tabpanel', { name: 'Manage' })).toBeHidden();
  const guide = workspace.getByRole('region', { name: 'Usage guide' });
  await expect(guide.getByRole('heading', { name: 'Echo guide' })).toBeVisible();
  await expect(guide.getByText('to return your text.', { exact: false })).toBeVisible();
  await expect(guide.locator('img')).toHaveCount(0);
});

test('an imported Echo can be enabled with an explicit agent grant', async ({ page }) => {
  await mockConnectors(page, true);
  await page.goto('/#karta-connector=desktop-fixture-ticket');
  const workspace = await openConnectorWorkspace(page);
  await workspace.getByRole('button', { name: 'echo Disabled' }).click();
  await workspace.getByRole('button', { name: 'Enable connector', exact: true }).click();
  await expect(workspace.getByLabel('Agent', { exact: true })).toHaveValue('lead');
  await expect(workspace.getByText('echo.text v1')).toBeVisible();
  await workspace.getByRole('button', { name: 'Enable and start' }).click();
  await expect(workspace.getByRole('button', { name: 'echo Enabled' })).toBeVisible();
  await expect(workspace.getByText('Manifest received')).toBeVisible();
  await expect(workspace.getByText('echo.text v1')).toBeVisible();
});

test('app account creation pins identity and uses the current revision', async ({ page }) => {
  await mockConnectors(page);
  const data = { revision: 'app-revision', editable: true, oauth_supported: true, blockers: [], launches: [{ id: 'fixture-worker', approved: false, detached: false }], connection_ids: ['account-a'] };
  let submitted = false;
  await page.route('**/api/admin/connectors/apps/fixture-app/association', async route => {
    if (route.request().method() === 'POST') {
      expect(route.request().postDataJSON()).toEqual({ revision: data.revision, connection_id: 'account-new', launch_id: 'fixture-worker', provider_account_id: 'provider-new' });
      submitted = true;
    }
    return route.fulfill({ json: data });
  });
  await page.goto('/#karta-connector=desktop-fixture-ticket');
  const workspace = await openConnectorWorkspace(page);
  await workspace.getByRole('button', { name: /fixture-app app settings/ }).click();
  await workspace.getByRole('button', { name: 'Manage accounts and launches' }).click();
  await workspace.getByLabel('Connection ID').fill('account-new');
  await workspace.getByLabel('Expected provider account ID').fill('provider-new');
  await workspace.getByRole('button', { name: 'Add account', exact: true }).click();
  await expect(workspace.getByText('Account registered.', { exact: false })).toBeVisible();
  expect(submitted).toBe(true);
});

test('package version removal requires explicit confirmation', async ({ page }) => {
  await mockConnectors(page, true);
  const revision = 'b'.repeat(64);
  const data = { revision: 'version-revision', current_revision: 'a'.repeat(64), can_replace: true, blockers: [], retained: [{ source: { kind: 'zip', revision }, available: true }] };
  let removed = false;
  await page.route('**/api/admin/connectors/apps/echo/versions', route => route.fulfill({ json: data }));
  await page.route('**/api/admin/connectors/apps/echo/versions/' + revision + '/remove', route => {
    expect(route.request().postDataJSON()).toEqual({ revision: data.revision });
    removed = true;
    return route.fulfill({ json: { ...data, retained: [] } });
  });
  await page.goto('/#karta-connector=desktop-fixture-ticket');
  const workspace = await openConnectorWorkspace(page);
  await workspace.getByRole('button', { name: 'echo Disabled' }).click();
  await workspace.getByRole('tab', { name: 'App settings' }).click();
  await workspace.getByRole('button', { name: 'Manage versions' }).click();
  await workspace.getByRole('button', { name: 'Remove copy…' }).click();
  expect(removed).toBe(false);
  await workspace.getByRole('button', { name: 'Confirm removal' }).click();
  await expect(workspace.getByText('Inactive package copy removed.')).toBeVisible();
  expect(removed).toBe(true);
});

test('startup preference is distinct from worker readiness and can be disabled while stopped', async ({ page }) => {
  await mockConnectors(page, true);
  let automatic = true;
  let revision = 'intent-a';
  const account = () => ({
    id: 'echo', enabled: false, retired: false, app_paused: false, worker_status: 'disabled',
    oauth_supported: false, routes: [], action_grants: [],
    resume: { revision, desired_enabled: true, automatic_start: automatic, state: 'attention_required', reason: 'worker_start_failed', agent: 'lead', scope: 'local' },
    activation: { runtime: 'python', integrity_recorded: true, automatic_start_supported: true, actions: [{ name: 'echo.text', version: 1 }] },
  });
  await page.route('**/api/admin/connectors', route => route.fulfill({ json: { apps: [{ id: 'echo', label: 'Echo', connections: [account()] }] } }));
  await page.route('**/api/admin/connectors/connections/echo/startup-policy', route => {
    expect(route.request().postDataJSON()).toEqual({ revision: 'intent-a', automatic_start: false });
    automatic = false;
    revision = 'intent-b';
    return route.fulfill({ status: 204 });
  });
  let retried = false;
  await page.route('**/api/admin/connectors/connections/echo/retry', route => {
    expect(route.request().postDataJSON()).toEqual({ revision: 'intent-b' });
    retried = true;
    return route.fulfill({ status: 204 });
  });
  await page.goto('/#karta-connector=desktop-fixture-ticket');
  const workspace = await openConnectorWorkspace(page);
  await expect(workspace.getByText('Attention required · Enabled preference')).toBeVisible();
  const policy = workspace.getByLabel('Start automatically when Botworks opens');
  await expect(policy).toBeChecked();
  await policy.uncheck();
  await expect(policy).not.toBeChecked();
  await workspace.getByRole('button', { name: 'Retry startup' }).click();
  await expect.poll(() => retried).toBe(true);
  await expect(workspace.getByRole('button', { name: 'Disable…', exact: true })).toBeVisible();
});
