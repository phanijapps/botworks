// The context meter (recover-research-synthesis, UI slice): the real
// WorkSteps component renders one <progress> per live execution from the
// usage map the timeline derivation produces, in every state the engine
// can report — ok, filling (past the reclaim target), near (about to be
// reclaimed), indeterminate (thinking, nothing measurable yet), and a
// reclaim that visibly shrinks the bar. Screenshots are evidence.
import { test, expect, type Page } from './helpers' // the hermetic preferences daemon: a spec that skips the helpers reaches the LIVE daemon through the dev proxy;
import { deriveContextUsage, type ContextUsage } from '../src/features/chat-stream/context-meter';

// Mounted on the fixture harness (the app's styles, no app) — never on the
// live app with its DOM wiped (17).
async function mountMeter(page: Page) {
  await page.goto('/tests/fixtures/harness.html');
  await page.evaluate(async (path) => {
    const host = document.createElement('div');
    host.id = 'meter-host';
    host.style.cssText = 'padding:24px;max-width:560px;background:var(--ds-color-background);color:var(--ds-color-text);font:14px system-ui';
    document.body.appendChild(host);
    const { mountWorkStepsFixture } = await import(path);
    const fixture = mountWorkStepsFixture(host);
    Object.assign(window, { meter: fixture });
  }, '/tests/fixtures/work-steps.svelte.ts');
  // The meter renders only once usage data exists for a LIVE step (it is a
  // now-indicator), so wait for the host itself rather than a <progress>.
  await expect(page.locator('#meter-host .step')).toHaveCount(2); // live delegation + its nested child
}

const root = (ctx: number, budget = 984576, thinking = true): [string, ContextUsage] => ['exec-root', { context: ctx, budget, thinking }];
const child = (ctx: number, budget = 984576, thinking = true): [string, ContextUsage] => ['exec-c1', { context: ctx, budget, thinking }];

async function setUsage(page: Page, entries: [string, ContextUsage][]) {
  await page.evaluate((list) => {
    (window as unknown as { meter: { setUsage(u: unknown): void } }).meter.setUsage(new Map(list as never));
  }, entries);
}

async function waitFrames(page: Page, n = 6) {
  // Let the fill transition settle so screenshots show the final width.
  await page.evaluate(async (frames) => { for (let i = 0; i < frames; i++) await new Promise(requestAnimationFrame); }, n);
  await page.waitForTimeout(500);
}

test.describe('context meter', () => {
  test('renders one native progress per live execution and reads ok at low usage', async ({ page }, testInfo) => {
    await mountMeter(page);
    await setUsage(page, [root(11000), child(12000)]);
    const bars = page.locator('#meter-host progress');
    // The meter is a NOW indicator: it renders on the LIVE step (the root's
    // delegation turn) and on the children of that live delegation — the
    // running unit of work — never on finished steps.
    await expect(bars).toHaveCount(2);
    for (const b of await bars.all()) {
      await expect(b).toHaveAttribute('max', '100');
      await expect(b).not.toHaveClass(/indeterminate/);
    }
    // value = context / budget, rounded: 11000/984576 → 1
    await expect(bars.nth(0)).toHaveAttribute('value', '1');
    await expect(page.locator('#meter-host .figure').first()).toHaveText('11K / 985K');
    // Accessible name carries the numbers, not just "working".
    await expect(bars.first()).toHaveAttribute('aria-label', /orchestrator: context 11K of 985K tokens/);
    await waitFrames(page);
    await testInfo.attach('meter-ok', { body: await page.locator('#meter-host').screenshot(), contentType: 'image/png' });
  });

  test('turns warning past the reclaim target and danger near the limit', async ({ page }, testInfo) => {
    await mountMeter(page);
    // Delegation live → its children are live too: root filling, child near.
    await setUsage(page, [root(820000), child(940000)]);
    await expect(page.locator('#meter-host .meter')).toHaveCount(2);
    await expect(page.locator('#meter-host .meter').nth(0)).toHaveClass(/filling/);
    await expect(page.locator('#meter-host .meter').nth(1)).toHaveClass(/near/);
    // The fill resolves THROUGH the warning / danger role — so it equals the
    // role's own resolved value on <html>, whatever the scheme. No literal.
    const [fill, warningRole] = await page.evaluate(() => {
      const meters = document.querySelectorAll<HTMLElement>('#meter-host .meter');
      return [getComputedStyle(meters[0]).getPropertyValue('--progress-bar-fill').trim(), getComputedStyle(document.documentElement).getPropertyValue('--ds-color-warning').trim()];
    });
    expect(fill).toBe(warningRole);
    expect(fill).not.toBe('var(--ds-color-warning)'); // resolved, not the raw reference
    const [fillNear, dangerRole] = await page.evaluate(() => {
      const meters = document.querySelectorAll<HTMLElement>('#meter-host .meter');
      return [getComputedStyle(meters[1]).getPropertyValue('--progress-bar-fill').trim(), getComputedStyle(document.documentElement).getPropertyValue('--ds-color-danger').trim()];
    });
    expect(fillNear).toBe(dangerRole);
    await waitFrames(page);
    await testInfo.attach('meter-filling-near', { body: await page.locator('#meter-host').screenshot(), contentType: 'image/png' });
  });

  test('a reclaim visibly shrinks the bar and reports before → after', async ({ page }, testInfo) => {
    await mountMeter(page);
    await setUsage(page, [root(2400000, 2600000)]);
    await waitFrames(page);
    await expect(page.locator('#meter-host progress').first()).toHaveAttribute('value', '92');
    await testInfo.attach('reclaim-before', { body: await page.locator('#meter-host').screenshot(), contentType: 'image/png' });
    await setUsage(page, [root(1071, 2600)]);
    await expect(page.locator('#meter-host .figure').first()).toHaveText('1K / 3K');
    await expect(page.locator('#meter-host progress').first()).toHaveAttribute('value', '41');
    await waitFrames(page);
    await testInfo.attach('reclaim-after', { body: await page.locator('#meter-host').screenshot(), contentType: 'image/png' });
  });

  test('is indeterminate while thinking with no budget, and absent for an idle execution with no data', async ({ page }, testInfo) => {
    await mountMeter(page);
    // Root: thinking, no budget (none configured) → indeterminate. Child: idle, no data → no meter.
    await setUsage(page, [['exec-root', { context: 0, thinking: true }]]);
    await expect(page.locator('#meter-host progress')).toHaveCount(1);
    await expect(page.locator('#meter-host progress').first()).toHaveClass(/indeterminate/);
    await expect(page.locator('#meter-host progress').first()).not.toHaveAttribute('value', /.*/);
    await waitFrames(page);
    await testInfo.attach('meter-indeterminate', { body: await page.locator('#meter-host').screenshot(), contentType: 'image/png' });
  });

  test('the derivation folds a replayed run into the same map the meter renders', async ({ page }) => {
    await mountMeter(page);
    const events = [
      { kind: 'agent_step', text: 'engine: thinking · context 11000 est · budget 984576', execution_id: 'exec-root', agent: 'root' },
      { kind: 'tool_call', execution_id: 'exec-root', agent: 'root' },
      { kind: 'agent_step', text: 'engine: thinking · context 30000 est · budget 984576', execution_id: 'exec-c1', agent: 'research-agent' },
      { kind: 'agent_step', text: 'engine: reclaim 2600 -> 1071 est (target 1950, limit 2600)', execution_id: 'exec-c1', agent: 'research-agent' },
    ];
    const map = await page.evaluate(async ({ list, path }) => {
      const m = await import(path);
      return [...m.deriveContextUsage(list).entries()];
    }, { list: events, path: '/src/features/chat-stream/context-meter.ts' });
    expect(map.find(([k]) => k === 'exec-c1')?.[1]).toMatchObject({ context: 1071, beforeReclaim: 2600, budget: 984576, thinking: true });
    await setUsage(page, map as [string, ContextUsage][]);
    // exec-c1 is the LIVE child (its delegation is live) and exec-root its
    // live parent: both render; exec-root's row is the delegation step.
    await expect(page.locator('#meter-host .meter')).toHaveCount(2);
    await expect(page.locator('#meter-host .figure').nth(1)).toHaveText('1K / 985K');
  });

  test('slows the indeterminate segment under prefers-reduced-motion and never disables it', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await mountMeter(page);
    await setUsage(page, [['exec-root', { context: 0, thinking: true }]]);
    const dur = await page.locator('#meter-host .meter').first().evaluate((el) => getComputedStyle(el).getPropertyValue('--progress-bar-indeterminate-animation-duration').trim());
    expect(dur).toBe('10s');
    // The pseudo-element rules consume `animation: var(--progress-bar-animation)`;
    // the <progress> resolves that var to the slowed keyframes — "slowed,
    // never disabled" (a `none` would be the bug the guide warns about).
    // (Chromium's getComputedStyle does not expose the pseudo directly, so
    // the var the rule consumes is the thing to assert on.)
    const anim = await page.locator('#meter-host progress').first().evaluate((el) => getComputedStyle(el).getPropertyValue('--progress-bar-animation').trim());
    expect(anim).toContain('progress-bar-indeterminate');
    expect(anim).toContain('10s');
    expect(anim).not.toContain('none');
  });

  test('mirrors the indeterminate motion under :dir(rtl)', async ({ page }) => {
    await mountMeter(page);
    await page.evaluate(() => { (document.getElementById('meter-host') as HTMLElement).dir = 'rtl'; });
    await setUsage(page, [['exec-root', { context: 0, thinking: true }]]);
    const dir = await page.locator('#meter-host .meter').first().evaluate((el) => getComputedStyle(el).direction);
    expect(dir).toBe('rtl');
    await expect(page.locator('#meter-host progress').first()).toHaveClass(/indeterminate/);
  });
});
