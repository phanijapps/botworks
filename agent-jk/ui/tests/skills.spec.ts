import { test, expect, type Page } from './helpers';

const review = { name: 'Code review', description: 'Review a change.', directory: '/home/u/.zbot/skills/code-review' };
const imported = { name: 'My Skill', description: 'Imported package.', directory: '/home/u/.zbot/skills/my-skill' };
const body = '# Checklist\n<script>alert(1)</script><img src="https://example.invalid/image">';
const preview = {
  stagingId: 'staging-token-0123456789abcdef',
  skill: { ...imported, body, files: [{ path: 'SKILL.md', size: 22 }] },
};

async function mockLibrary(page: Page, skills: typeof review[] = [review]) {
  await page.route('**/api/skills', (route) => route.fulfill({
    json: { skills, load_errors: [{ path: '/skills/bad/SKILL.md', message: 'Missing frontmatter', kind: 'skill' }] },
  }));
  await page.route('**/api/skills/Code%20review', (route) => route.fulfill({ json: { ...review, body } }));
  await page.route('**/api/skills/My%20Skill', (route) => route.fulfill({ json: { ...imported, body } }));
}

async function selectArchive(page: Page) {
  const picker = page.waitForEvent('filechooser');
  await page.getByRole('button', { name: 'Import skill', exact: true }).click();
  await (await picker).setFiles({ name: 'archive.skill', mimeType: 'application/zip', buffer: Buffer.from('zip') });
  return page.getByRole('dialog', { name: 'Preview imported skill' });
}

test('Skills is available from the workspace menu and opens an inert, read-only view', async ({ page }) => {
  await mockLibrary(page);
  await page.goto('/agents');
  const sidebar = page.getByRole('navigation', { name: 'Workspace navigation' });
  await page.getByRole('button', {name:'Window modes',exact:true}).click();
  await page.getByRole('group', {name:'Workspace modes'}).getByRole('button', {name:'Skills',exact:true}).click();
  await expect(page).toHaveURL(/\/skills$/);
  await expect(sidebar.getByRole('button', { name: 'Skills', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByText('1 skill file failed to load')).toBeVisible();
  await page.getByRole('button', { name: /Code review/ }).click();
  await expect(page.getByRole('heading', { name: 'Code review' })).toBeFocused();
  await expect(page.getByText(review.directory, { exact: true })).toBeVisible();
  const source = page.locator('pre');
  await expect(source).toContainText(body);
  await expect(source.locator('script, img')).toHaveCount(0);
  await expect(page.locator('main').getByRole('button', { name: /^(Edit|Delete|Browse)$/ })).toHaveCount(0);
  await page.getByRole('button', { name: 'All skills' }).click();
  await expect(page.getByRole('button', { name: /Code review/ })).toBeFocused();
  await page.goBack();
  await expect(page.getByRole('heading', { name: 'Agents', exact: true, level: 1 })).toBeVisible();
  await page.goForward();
  await expect(page.getByRole('heading', { name: 'Skills', exact: true })).toBeVisible();
});

test('Skills is reachable from the narrow drawer without horizontal overflow', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 600 });
  await mockLibrary(page);
  await page.goto('/agents');
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await page.getByRole('dialog', { name: 'Workspace navigation' }).getByRole('button', { name: 'Skills', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Workspace navigation' })).toHaveCount(0);
  await page.getByRole('button', { name: /Code review/ }).click();
  await expect(page.locator('pre')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
});

test('archive import opens the exact skill even if the roster refresh fails', async ({ page }) => {
  await mockLibrary(page);
  await page.route('**/api/skills/import/preview', (route) => route.fulfill({ json: preview }));
  const commits: unknown[] = [];
  await page.route('**/api/skills/import/commit', async (route) => {
    commits.push(route.request().postDataJSON());
    await page.route('**/api/skills', (request) => request.abort());
    return route.fulfill({ json: { name: imported.name, slug: 'my-skill', status: 'created', origin: 'import' } });
  });
  await page.goto('/skills');
  const modal = await selectArchive(page);
  await expect(modal.locator('pre')).toContainText(body);
  await expect(modal.locator('script, img')).toHaveCount(0);
  await expect(modal.getByText(/untrusted/)).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(modal).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Import skill' })).toBeFocused();
  expect(commits).toEqual([]);

  await (await selectArchive(page)).getByRole('button', { name: 'Import skill' }).click();
  await expect(modal).toHaveCount(0);
  await expect(page.getByRole('heading', { name: imported.name })).toBeFocused();
  await expect(page.getByText('Imported My Skill.')).toBeVisible();
  expect(commits).toEqual([{ stagingId: preview.stagingId }]);
});

test('invalid archive and expired preview errors stay actionable', async ({ page }) => {
  await mockLibrary(page, []);
  let invalid = true;
  await page.route('**/api/skills/import/preview', (route) => invalid
    ? route.fulfill({ status: 400, json: { code: 'invalid_import', message: 'Archive contains a symlink.' } })
    : route.fulfill({ json: { ...preview, skill: { ...preview.skill, body: body.repeat(120) } } }));
  await page.route('**/api/skills/import/commit', (route) => route.fulfill({
    status: 404, json: { code: 'capability_expired', message: 'Staging expired. Preview the archive again.' },
  }));
  await page.goto('/skills');
  const modal = await selectArchive(page);
  await expect(modal.getByRole('alert')).toHaveText('Archive contains a symlink.');
  await modal.getByRole('button', { name: 'Close', exact: true }).click();
  invalid = false;
  await (await selectArchive(page)).getByRole('button', { name: 'Import skill' }).click();
  await expect(modal.getByRole('alert')).toHaveText('Staging expired. Preview the archive again.');
  await expect(modal.getByRole('alert')).toBeInViewport();
});

test('skills load errors include a retry', async ({ page }) => {
  let unavailable = true;
  await page.route('**/api/skills', (route) => unavailable ? route.abort() : route.fulfill({ json: { skills: [] } }));
  await page.goto('/skills');
  await expect(page.getByRole('alert')).toContainText('Could not load skills.');
  unavailable = false;
  await page.getByRole('button', { name: 'Retry' }).click();
  await expect(page.getByRole('heading', { name: 'No skills installed' })).toBeVisible();
});

test('shared skills appear in the library and can be disabled from Settings', async ({page})=>{
  let enabled=true;
  const shared={name:'shared-example',description:'A shared workflow',directory:'/home/u/.agents/skills/shared-example',origin:'local',shared:true};
  await page.route('**/api/skill-sources/shared',route=>{
    if(route.request().method()==='PUT') enabled=route.request().postDataJSON().enabled;
    return route.fulfill({json:{enabled,count:enabled?1:0,directory:'/home/u/.agents/skills',operator:true}});
  });
  await page.route('**/api/skills',route=>route.fulfill({json:{skills:enabled?[review,shared]:[review],load_errors:[]}}));
  await page.route('**/api/skills/shared-example',route=>route.fulfill({json:{...shared,body:'Shared instructions'}}));
  await page.goto('/skills');
  await page.getByRole('searchbox',{name:'Search skills'}).fill('shared');
  await page.getByRole('button',{name:/shared-example/}).click();
  await expect(page.getByText('Shared · Read-only in Botworks')).toBeVisible();
  await page.getByRole('button',{name:'All skills'}).click();
  await page.getByRole('button',{name:'Settings',exact:true}).click();
  const settings=page.getByRole('dialog',{name:'Settings'});
  await settings.getByRole('button',{name:'Skills',exact:true}).click();
  await expect(settings.getByText('1 shared skills available')).toBeVisible();
  await settings.getByRole('checkbox',{name:/Use shared Agent Skills/}).uncheck();
  await expect(settings.getByText('Shared skill discovery disabled')).toBeVisible();
  await settings.getByRole('button',{name:'Close Settings'}).click();
  await expect(page.getByRole('button',{name:/shared-example/})).toHaveCount(0);
  await expect(page.getByText('No matching skills.')).toBeVisible();
});

test('Skills is visible in the chat navigation rail beside the conversation list', async ({page})=>{
  await mockLibrary(page);
  await page.setViewportSize({width:1440,height:900});
  await page.goto('/');
  const navigation=page.getByRole('navigation',{name:'Workspace navigation'});
  await expect(navigation).toHaveClass(/split/);
  await expect(navigation.getByRole('button',{name:'Skills',exact:true})).toBeVisible();
  await navigation.getByRole('button',{name:'Skills',exact:true}).click();
  await expect(page).toHaveURL(/\/skills$/);
  await expect(navigation.getByRole('button',{name:'Skills',exact:true})).toHaveAttribute('aria-current','page');
  await expect(page.getByRole('button',{name:/Code review/})).toBeVisible();
});
