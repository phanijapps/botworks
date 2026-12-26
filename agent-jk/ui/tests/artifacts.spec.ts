import { test, expect } from './helpers';

test('static HTML preserves document styles and embedded raster images within its sandbox', async ({ page, context }) => {
  const png = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=';
  const html = `<!doctype html><html lang="en"><head>
    <style>h1 { color: rgb(20, 40, 60); } body { min-height: 2000px; background-image: url('/preview-probe-css'); }</style>
    <meta http-equiv="refresh" content="0;url=/preview-probe-navigation">
    </head><body><h1>Fixture magazine</h1>
    <img alt="Embedded image" src="${png}">
    <img alt="External image" src="/preview-probe-image">
    <a href="/preview-probe-link">Blocked link</a>
    <script>document.body.dataset.executed="true";fetch('/preview-probe-script')</script>
    </body></html>`;
  const unexpected: string[] = [];
  await context.route(url => url.pathname.startsWith('/preview-probe-'), route => {
    unexpected.push(route.request().url());
    return route.abort();
  });
  await context.route(url => url.pathname.startsWith('/api/'), route => route.abort());
  await context.route(url => url.pathname === '/api/artifacts/settings', route => route.fulfill({ json: {
    enabled: true, rich_previews: true, interactive_html: false, external_sharing: false,
  } }));
  await context.route(url => url.pathname === '/api/artifacts', route => route.fulfill({ json: [{
    id: 'fixture', title: 'Fixture magazine', session_id: '', execution_id: '', agent: '', ward: '',
    current_revision: 'v1', published: true, revisions: [{
      id: 'v1', filename: 'magazine.html', mime: 'text/html; charset=utf-8',
      size: html.length, digest: 'fixture', created_at: '2026-12-19T00:00:00Z',
    }],
  }] }));
  await context.route(url => url.pathname === '/api/artifacts/fixture/revisions/v1/content', route =>
    route.fulfill({ contentType: 'application/octet-stream', body: html }));
  await page.goto('/artifacts');
  const open = page.getByRole('link', { name: 'Open Fixture magazine' });
  await expect(open).toHaveAttribute('target','_blank');
  const popup = page.waitForEvent('popup');
  await open.click();
  const viewer = await popup;
  await expect(viewer).toHaveURL(/\/a\/fixture$/);
  await expect(page).toHaveURL(/\/artifacts$/);
  await expect(viewer.getByRole('navigation', { name: 'Workspace navigation' })).toHaveCount(0);
  await expect(viewer.getByRole('button',{name:'Artifact options'})).toBeVisible();
  await viewer.setViewportSize({width:390,height:844});
  const iframe = viewer.locator('iframe[title="Fixture magazine"]');
  await expect(iframe).toHaveAttribute('sandbox', '');
  const preview = iframe.contentFrame();
  await expect(preview.getByRole('heading', { name: 'Fixture magazine' })).toHaveCSS('color', 'rgb(20, 40, 60)');
  const image = preview.getByRole('img', { name: 'Embedded image' });
  await expect.poll(() => image.evaluate((node: HTMLImageElement) => node.naturalWidth)).toBe(1);
  await expect(preview.getByAltText('External image')).not.toHaveAttribute('src');
  await expect(preview.locator('a')).not.toHaveAttribute('href');
  await expect(preview.locator('script')).toHaveCount(0);
  await expect(preview.locator('body')).not.toHaveAttribute('data-executed');
  const bounds=await iframe.boundingBox();
  expect(bounds?.height).toBeGreaterThan(750);
  expect(unexpected).toEqual([]);
  const originalFrame = viewer.frames().find(frame=>frame.parentFrame()===viewer.mainFrame())!;
  await originalFrame.evaluate(()=>scrollTo(0,500));
  await expect.poll(()=>originalFrame.evaluate(()=>scrollY)).toBe(500);
  await viewer.waitForResponse(response=>new URL(response.url()).pathname==='/api/artifacts',{timeout:15000});
  await viewer.waitForTimeout(250);
  await expect.poll(()=>viewer.frames().includes(originalFrame)).toBe(true);
  await expect.poll(()=>originalFrame.evaluate(()=>scrollY)).toBe(500);
});

test('Markdown and rich cards show immutable document previews on desktop and mobile', async ({page, context}) => {
  const markdown = '# Analyst report\n\nA readable summary. [Reference](https://example.invalid/report)\n\n| Metric | Value |\n|---|---|\n| Revenue | 42 |\n\n```text\nexample\n```\n\n<script>fetch("/preview-probe-script")</script>\n\n![remote](/preview-probe-image)';
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=', 'base64');
  const files = [
    {id:'md', title:'Analyst report', filename:'report.md', mime:'text/markdown; charset=utf-8', content:markdown},
    {id:'csv', title:'Metrics', filename:'metrics.csv', mime:'text/csv; charset=utf-8', content:'Metric,Value\n"Revenue, net",42'},
    {id:'pdf', title:'PDF report', filename:'report.pdf', mime:'application/pdf', content:''},
  ];
  let rich = true;
  const unexpected: string[] = [];
  await context.route(url => url.pathname.startsWith('/preview-probe-'), route => {
    unexpected.push(route.request().url()); return route.abort();
  });
  await context.route(url => url.pathname.startsWith('/api/'), route => route.abort());
  await context.route('**/api/artifacts/settings', route => route.fulfill({json:{enabled:true,rich_previews:rich,interactive_html:false,external_sharing:false,office_available:true}}));
  await context.route('**/api/artifacts', route => route.fulfill({json:files.map(file=>({
    id:file.id,title:file.title,session_id:'',execution_id:'',agent:'',ward:'',current_revision:'v1',published:true,
    revisions:[{id:'v1',filename:file.filename,mime:file.mime,size:file.content.length,digest:'fixture',created_at:'2026-12-19T00:00:00Z'}, ...(file.id==='md'?[{id:'v2',filename:file.filename,mime:file.mime,size:20,digest:'other',created_at:'2026-12-19T01:00:00Z'}]:[])],
  }))}));
  await context.route('**/api/artifacts/*/revisions/v1/content', route => route.fulfill({
    contentType:'application/octet-stream',body:files.find(f=>route.request().url().includes('/'+f.id+'/'))?.content||'',
  }));
  await context.route('**/api/artifacts/md/revisions/v2/content', route => route.fulfill({contentType:'application/octet-stream',body:'# Alternate revision'}));
  await context.route('**/api/artifacts/pdf/revisions/v1/thumbnail', route => route.fulfill({contentType:'image/png',body:png}));
  await page.goto('/artifacts');
  const mdCard = page.getByRole('link', {name:'Open Analyst report'});
  await expect(mdCard.locator('.excerpt h1')).toHaveText('Analyst report');
  await expect(page.getByRole('link', {name:'Open Metrics'}).locator('td').first()).toHaveText('Revenue, net');
  await expect(page.getByRole('link', {name:'Open PDF report'}).locator('img')).toHaveAttribute('src','/api/artifacts/pdf/revisions/v1/thumbnail');
  const popup = page.waitForEvent('popup');
  await mdCard.click();
  const viewer = await popup;
  await expect(viewer.getByRole('article',{name:'Rendered Markdown'}).getByRole('heading',{name:'Analyst report'})).toBeVisible();
  await expect(viewer.getByRole('cell',{name:'42'})).toBeVisible();
  const reference = viewer.getByRole('link',{name:'Reference'});
  await expect(reference).toHaveAttribute('target','_blank');
  await expect(reference).toHaveAttribute('rel','noopener noreferrer');
  await expect(viewer.getByRole('button',{name:'Copy code'})).toBeVisible();
  await viewer.getByRole('button',{name:'Source',exact:true}).click();
  await expect(viewer.getByRole('article',{name:'Markdown source'})).toContainText('# Analyst report');
  await viewer.getByRole('button',{name:'Rendered',exact:true}).click();
  await viewer.setViewportSize({width:320,height:680});
  await expect(viewer.getByRole('button',{name:'Source',exact:true})).toBeVisible();
  expect(await viewer.evaluate(()=>document.documentElement.scrollWidth)).toBe(320);
  expect(unexpected).toEqual([]);
  await viewer.getByRole('button',{name:'Artifact options'}).click();
  await viewer.getByRole('combobox',{name:'Revision'}).selectOption('v2');
  await expect(viewer.getByRole('article',{name:'Rendered Markdown'}).getByRole('heading',{name:'Alternate revision'})).toBeVisible();
  rich = false;
  await page.reload();
  await expect(page.getByRole('link',{name:'Open Analyst report'}).locator('.excerpt')).toHaveCount(0);
  await viewer.reload();
  await expect(viewer.getByRole('article',{name:'Rendered Markdown'})).toBeVisible();
});
