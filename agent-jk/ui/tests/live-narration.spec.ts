// The live rail (research experience, live-narration slice): the model's
// reasoning and tool calls render from FRAMES, before any transcript row
// exists, with staggered compositor-only entry that is static under
// reduced motion. Screenshots are evidence.
import { test, expect, type Page } from './helpers' // the hermetic preferences daemon: a spec that skips the helpers reaches the LIVE daemon through the dev proxy;

// Mounted on the fixture harness (the app's styles, no app) — never on the
// live app with its DOM wiped (17).
async function mountRail(page: Page) {
  await page.goto('/tests/fixtures/harness.html');
  await page.evaluate(async (path) => {
    const host = document.createElement('div'); host.id = 'rail-host';
    host.style.cssText = 'padding:20px 24px;width:520px;background:var(--ds-color-background);color:var(--ds-color-text);font:14px/1.4 system-ui';
    document.body.appendChild(host);
    const fx = await import(path);
    fx.resetLive();
    fx.mountLiveNarrationFixture(host);
    Object.assign(window, { rail: fx });
  }, '/tests/fixtures/live-narration.svelte.ts');
}

async function push(page: Page, ev: Record<string, unknown>) {
  await page.evaluate((e) => { (window as any).rail.push(e); }, ev);
}

test.describe('live narration rail', () => {
  test('renders nothing before the run has spoken, then the plan the moment its frame lands', async ({ page }, info) => {
    await mountRail(page);
    await expect(page.locator('#rail-host .live')).toHaveCount(0);
    // The engine's context line is bookkeeping — not shown.
    await push(page, { id: 'c1', kind: 'agent_step', text: 'engine: thinking · context 24068 est · budget 984576', executionId: 'exec-a' });
    await expect(page.locator('#rail-host .live')).toHaveCount(0);
    // The FIRST narration frame: visible immediately, before any row exists.
    await push(page, { id: 'n1', kind: 'agent_step', text: "I'll run this as a multi-step fact-check in the existing ward: verify the three claims from primary sources, pull official macro data, then write the report.", executionId: 'exec-a', receivedAt: 1 });
    await expect(page.locator('#rail-host .line')).toHaveCount(1);
    await expect(page.locator('#rail-host .line').first()).toContainText('multi-step fact-check');
    await expect(page.locator('#rail-host .who')).toHaveText('root');
    await info.attach('rail-first-line', { body: await page.locator('#rail-host').screenshot(), contentType: 'image/png' });
  });

  test('keeps the last few lines newest-last and previews long ones at a sentence', async ({ page }, info) => {
    await mountRail(page);
    for (let i = 1; i <= 6; i++) {
      await push(page, { id: `n${i}`, kind: 'agent_step', text: `Step ${i}. ${'detail '.repeat(40)}`, executionId: 'exec-a', receivedAt: i });
    }
    const lines = page.locator('#rail-host .line');
    await expect(lines).toHaveCount(4); // bounded
    await expect(lines.first()).toContainText('Step 6.'); // newest first
    await expect(lines.first()).toHaveClass(/latest/);
    const text = await lines.first().textContent();
    expect(text!.length).toBeLessThan(240);
    expect(text).toMatch(/…$/);
    await info.attach('rail-bounded', { body: await page.locator('#rail-host').screenshot(), contentType: 'image/png' });
  });

  test('lists tool calls as they land, with the friendly verb, newest first', async ({ page }, info) => {
    await mountRail(page);
    await push(page, { id: 'n1', kind: 'agent_step', text: 'Ward active. Reading the spec.', executionId: 'exec-a' });
    await push(page, { id: 't1', kind: 'tool_call', tool: 'shell', executionId: 'exec-a', receivedAt: 2 });
    await push(page, { id: 't2', kind: 'tool_call', tool: 'read', executionId: 'exec-a', receivedAt: 3 });
    await push(page, { id: 't3', kind: 'tool_call', tool: 'delegate_research-agent', executionId: 'exec-a', receivedAt: 4 });
    const tools = page.locator('#rail-host .tool');
    await expect(tools).toHaveCount(3);
    await expect(tools.first().locator('.verb')).toHaveText('Delegated');
    await expect(tools.first().locator('.name')).toHaveText('delegate_research-agent');
    await expect(tools.nth(1).locator('.verb')).toHaveText('Read');
    await expect(tools.nth(2).locator('.verb')).toHaveText('Ran');
    await expect(tools.nth(2).locator('.name')).toHaveText('shell');
    await info.attach('rail-tools', { body: await page.locator('#rail-host').screenshot(), contentType: 'image/png' });
  });

  test('closes when the live execution completes', async ({ page }) => {
    await mountRail(page);
    await push(page, { id: 'n1', kind: 'agent_step', text: 'working', executionId: 'exec-a' });
    await expect(page.locator('#rail-host .live')).toHaveCount(1);
    await push(page, { id: 's1', kind: 'session', text: 'run completed', executionId: 'exec-a' });
    await expect(page.locator('#rail-host .live')).toHaveCount(0);
  });

  test('is a polite live region and is static under reduced motion', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await mountRail(page);
    await push(page, { id: 'n1', kind: 'agent_step', text: 'A plan that should appear without movement.', executionId: 'exec-a' });
    const lines = page.locator('#rail-host .lines');
    await expect(lines).toHaveAttribute('aria-live', 'polite');
    const line = page.locator('#rail-host .line').first();
    await expect(line).toBeVisible();
    const anim = await line.evaluate((el) => getComputedStyle(el).animationName);
    expect(anim).toBe('none');
    const dot = await page.locator('#rail-host .dot').evaluate((el) => getComputedStyle(el).animationName);
    expect(dot).toBe('none');
    await expect(line).toHaveCSS('opacity', '1'); // final state kept, nothing hidden
  });

  test('animates entry under motion and keeps transform/opacity only', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await mountRail(page);
    await push(page, { id: 'n1', kind: 'agent_step', text: 'Animates in.', executionId: 'exec-a' });
    const line = page.locator('#rail-host .line').first();
    await expect(line).toBeVisible();
    const anim = await line.evaluate((el) => getComputedStyle(el).animationName);
    expect(anim).toMatch(/line-in$/); // Svelte scopes keyframe names with the component hash
    // The keyframes animate transform and opacity only (compositor-friendly).
    const props = await line.evaluate((el) => {
      const effects: KeyframeEffect[] = [];
      for (const a of el.getAnimations()) {
        const eff = (a as unknown as { effect?: KeyframeEffect | null }).effect;
        if (eff && typeof eff.getKeyframes === 'function') effects.push(eff);
      }
      return effects.flatMap((e) => e.getKeyframes().flatMap((k) => Object.keys(k).filter((p) => !['offset', 'computedOffset', 'easing', 'composite'].includes(p))));
    });
    expect(props.length).toBeGreaterThan(0);
    expect(props.every((p) => ['opacity', 'translate', 'transform', 'clipPath'].includes(p))).toBe(true);
  });
});
