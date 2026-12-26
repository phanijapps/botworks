import { test, expect } from './helpers';

// The chat surface loads /api/chat/messages on mount; every test stubs it.
async function mockChat(page: import('@playwright/test').Page, messages: unknown[] = []) {
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages, next_cursor: 0, truncated: false }) });
    }
    return route.fallback();
  });
}


test('Botworks identity is consistent without changing compatibility paths', async ({ page }) => {
  await mockChat(page);
  await page.goto('/');
  await expect(page).toHaveTitle('Botworks');
  await expect(page.locator('meta[name="description"]')).toHaveAttribute('content', 'A local-first agent workspace');
  const wordmark = page.locator('.wordmark');
  await expect(page.locator('.workspace-brand .word')).toHaveText('botworks.');
  const railIcon = page.locator('.rail-brand-icon');
  const topIcon = page.locator('.workspace-brand .mark img');
  await expect(railIcon).toHaveCount(0);
  await expect(topIcon).toBeVisible();
  await expect(topIcon).toHaveAttribute('src', '/icon-192.png');
  expect(await topIcon.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth === 192)).toBe(true);
  await expect(page.getByRole('button', {name:'Contract window',exact:true})).toHaveCount(0);
  await expect(page.getByRole('button', {name:'Expand window',exact:true})).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Toggle right sidebar · Outputs' })).toContainText('Outputs');
  await expect(wordmark.locator('.brand-text')).toHaveText('Botworks');
  await expect(page.getByRole('textbox', { name: 'Message Botworks' })).toBeVisible();
  await page.getByRole('button', { name: 'Toggle left sidebar' }).click();
  await expect(wordmark.locator('.brand-text')).toBeHidden();
  await expect(railIcon).toHaveCount(0);
  await expect(topIcon).toBeVisible();
  await expect(page.locator('.workspace-brand')).toBeVisible();
  await expect(wordmark.locator('.brand-mark')).toHaveText('BW');
  await expect(page.getByRole('navigation', { name: 'Workspace navigation' }).getByText('Botworks', { exact: true }).last()).toBeAttached();
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => route.abort());
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
  await expect(dialog.getByRole('heading', { name: 'Settings', exact: true })).toBeVisible();
  // Compatibility-path labeling: config-origin providers name their source file.
  await dialog.getByRole('button', { name: 'Advanced', exact: true }).click();
  await expect(dialog.getByText('~/.zbot/config.yaml', { exact: false }).first()).toBeVisible();
  await expect(page.getByText('z-Bot', { exact: true })).toHaveCount(0);
});

test('native contract control toggles Focus and Workbench without entering Pocket', async ({ page }) => {
  await page.route(url => url.pathname.startsWith('/api/'), route=>route.abort());
  await mockChat(page);
  await page.route(url => url.pathname==='/api/models',route=>route.fulfill({json:{models:[{provider:'local',id:'fixture'}],refreshed_at:{}}}));
  await page.addInitScript(()=>{
    const sent:string[]=[];
    Object.defineProperty(window,'webkit',{value:{messageHandlers:{external:{postMessage:(message:string)=>sent.push(message)}}}});
    Object.defineProperty(window,'__nativeWindowMessages',{value:sent});
  });
  await page.goto('/#botworks-window=test-window');
  const shell=page.locator('.botworks-shell');
  await expect(shell).toHaveAttribute('data-window-mode','workbench');
  const contract=page.getByRole('button',{name:'Contract window',exact:true});
  const expand=page.getByRole('button',{name:'Expand window',exact:true});
  await expect(contract).toBeVisible();
  await page.getByRole('combobox',{name:'Chat model'}).waitFor();
  await contract.click();
  await expect(shell).toHaveAttribute('data-window-mode','focus');
  await expect(contract).toHaveCount(0);
  await expand.click();
  await expect(shell).toHaveAttribute('data-window-mode','workbench');
  await expect(expand).toHaveCount(0);
  await contract.click();
  await expect(shell).toHaveAttribute('data-window-mode','focus');
  await expand.click();
  await expect(shell).toHaveAttribute('data-window-mode','workbench');
  const messages=await page.evaluate(()=>Reflect.get(window,'__nativeWindowMessages') as string[]);
  expect(messages.filter(message=>/:(focus|workbench|pocket|monitor)$/.test(message))).toEqual([
    'wails:event:emit:botworks:test-window:focus','wails:event:emit:botworks:test-window:workbench',
    'wails:event:emit:botworks:test-window:focus','wails:event:emit:botworks:test-window:workbench',
  ]);
});

test('chat title and conversation column use quiet dividers', async ({page})=>{
  await page.route(url=>url.pathname.startsWith('/api/'),route=>route.abort());
  await mockChat(page);
  await page.setViewportSize({width:1440,height:900});
  await page.goto('/');
  await page.getByRole('button',{name:'Settings',exact:true}).click();
  const settings=page.getByRole('dialog',{name:'Settings'});
  await settings.getByRole('radio',{name:/Violet/}).click();
  await settings.getByRole('radio',{name:'Dark',exact:true}).click();
  await settings.getByRole('button',{name:'Close Settings'}).click();
  await expect(page.locator('.sidebar.split .conversation-sidebar')).toBeVisible();
  // Every colour as RENDERED (sRGB bytes through a 1×1 canvas): the divider is a token
  // (oklch) and the reference a color-mix — the same colour in two syntaxes, which a
  // string comparison would call different.
  const dividers=await page.evaluate(()=>{
    const header=document.querySelector('.workspace-header.thread-header')!;
    const index=document.querySelector('.split .conversation-sidebar')!;
    const probe=document.createElement('span'); document.body.append(probe);
    const canvas=document.createElement('canvas'); canvas.width=canvas.height=1;
    const ctx=canvas.getContext('2d')!;
    const rendered=(color:string)=>{ctx.fillStyle=color;ctx.fillRect(0,0,1,1);const [r,g,b,a]=ctx.getImageData(0,0,1,1).data;return [r,g,b,a];};
    probe.style.color='var(--ds-color-border-subtle)'; const subtle=rendered(getComputedStyle(probe).color);
    probe.style.color='var(--ds-color-index-border)'; const original=rendered(getComputedStyle(probe).color);
    probe.style.color='color-mix(in oklab, var(--ds-color-index-border) 24%, var(--ds-color-index-background))'; const blended=rendered(getComputedStyle(probe).color);
    const result={title:rendered(getComputedStyle(header).borderBottomColor),index:rendered(getComputedStyle(index).borderInlineEndColor),subtle,original,blended};
    probe.remove();return result;
  });
  const same=(a:number[],b:number[])=>a.every((v,i)=>Math.abs(v-b[i])<=1); // the token's lightness is rounded to 3 places
  expect(same(dividers.title,dividers.subtle)).toBe(true);
  expect(same(dividers.index,dividers.blended)).toBe(true);
  expect(same(dividers.index,dividers.original)).toBe(false);
});
