// Every theme is measured (workspace-themes D-T4): each semantic pair in
// each theme × scheme must meet its WCAG 2.2 threshold, and a theme's
// accent must stay ≥ 15° OKLCH hue from the status colours.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { contrast, hueDistance, luminance, oklchToSrgbBytes, parseColor, sameColor } from '../../src/shared/styles/palette.ts';
import { THEMES, accentHueDistances, resolved, themeById, type ThemeId } from '../../src/shared/styles/themes.ts';

const TEXT = 4.5;
const TEXT_HC = 7;
const UI = 3;

function pairs(theme: ThemeId, scheme: 'light' | 'dark') {
  const v = resolved(theme, scheme);
  const c = (role: string) => v[`--ds-color-${role}`];
  const textThreshold = theme === 'high-contrast' ? TEXT_HC : TEXT;
  return [
    // Text roles against every surface text sits on.
    ...['background', 'sidebar', 'surface', 'surface-raised', 'field'].flatMap((bg) => [
      { name: `text on ${bg}`, ratio: contrast(c('text'), c(bg)), min: textThreshold },
      { name: `muted on ${bg}`, ratio: contrast(c('muted'), c(bg)), min: textThreshold },
    ]),
    ...['rail-background', 'navigation-popover'].flatMap((bg) => [
      { name: `navigation text on ${bg}`, ratio: contrast(c('navigation-text'), c(bg)), min: textThreshold },
      { name: `navigation muted on ${bg}`, ratio: contrast(c('navigation-muted'), c(bg)), min: textThreshold },
      { name: `navigation focus on ${bg}`, ratio: contrast(c('navigation-focus'), c(bg)), min: UI },
    ]),
    ...['index-background','index-selected'].flatMap(bg => [
      {name:'index text on '+bg,ratio:contrast(c('index-text'),c(bg)),min:textThreshold},
      {name:'index muted on '+bg,ratio:contrast(c('index-muted'),c(bg)),min:textThreshold},
      {name:'index focus on '+bg,ratio:contrast(c('index-focus'),c(bg)),min:UI},
    ]),
    { name: 'navigation status on index', ratio: contrast(c('index-success'), c('index-background')), min: UI },
    { name:'brand action label',ratio:contrast(c('on-brand-action'),c('brand-action')),min:textThreshold },
    { name: 'selected rail label', ratio: contrast(c('rail-selected-text'), c('rail-selected')), min: textThreshold },
    { name: 'navigation badge label', ratio: contrast(c('navigation-badge-text'), c('navigation-badge')), min: textThreshold },
    { name: 'result header label', ratio: contrast(c('result-header-text'), c('result-header')), min: textThreshold },
    ...['work-background', 'work-surface', 'result-body'].flatMap((bg) => [
      { name: `work and result text on ${bg}`, ratio: contrast(c('text'), c(bg)), min: textThreshold },
      { name: `work and result muted on ${bg}`, ratio: contrast(c('muted'), c(bg)), min: textThreshold },
    ]),
    { name: 'agent-badge-text on agent-badge', ratio: contrast(c('agent-badge-text'), c('agent-badge')), min: textThreshold },
    { name: 'agent-badge-text on surface-raised', ratio: contrast(c('agent-badge-text'), c('surface-raised')), min: textThreshold },
    { name: 'text on bubble', ratio: contrast(c('text'), c('bubble')), min: textThreshold },
    { name: 'text on accent-soft', ratio: contrast(c('text'), c('accent-soft')), min: textThreshold },
    { name: 'text on hover', ratio: contrast(c('text'), c('hover')), min: textThreshold },
    // Filled emphasis: the label on the primary / accent fill.
    { name: 'on-primary on primary', ratio: contrast(c('on-primary'), c('primary')), min: textThreshold },
    { name: 'on-primary on primary-hover', ratio: contrast(c('on-primary'), c('primary-hover')), min: textThreshold },
    { name: 'on-accent on accent', ratio: contrast(c('on-accent'), c('accent')), min: textThreshold },
    { name: 'on-accent on accent-hover', ratio: contrast(c('on-accent'), c('accent-hover')), min: textThreshold },
    { name: 'on-primary on accent', ratio: contrast(c('on-primary'), c('accent')), min: textThreshold },
    // The destructive button: its label on its fill (the danger TEXT step, so High Contrast holds 7:1).
    { name: 'on-danger on danger-text', ratio: contrast(c('on-danger'), c('danger-text')), min: textThreshold },
    // Copy on tinted surfaces: the danger banner's body text, muted text on a bubble, accent text on hovered rows.
    { name: 'text on danger-soft', ratio: contrast(c('text'), c('danger-soft')), min: textThreshold },
    { name: 'muted on bubble', ratio: contrast(c('muted'), c('bubble')), min: textThreshold },
    { name: 'muted on hover', ratio: contrast(c('muted'), c('hover')), min: textThreshold },
    { name: 'accent-text on hover', ratio: contrast(c('accent-text'), c('hover')), min: textThreshold },
    { name: 'accent-text on field', ratio: contrast(c('accent-text'), c('field')), min: textThreshold },
    // Accent-coloured text (chips, links) on the surfaces it renders on.
    ...['background', 'surface', 'sidebar', 'accent-soft', 'bubble'].map((bg) => ({ name: `accent-text on ${bg}`, ratio: contrast(c('accent-text'), c(bg)), min: textThreshold })),
    // Status text (the ward name, the danger copy) on its surfaces.
    ...['background', 'surface', 'sidebar', 'hover'].map((bg) => ({ name: `success-text on ${bg}`, ratio: contrast(c('success-text'), c(bg)), min: textThreshold })),
    ...['background', 'surface', 'danger-soft'].map((bg) => ({ name: `danger-text on ${bg}`, ratio: contrast(c('danger-text'), c(bg)), min: textThreshold })),
    // The context meter's label on the surfaces the work panel renders on.
    ...['background', 'surface', 'sidebar'].map((bg) => ({ name: `warning-text on ${bg}`, ratio: contrast(c('warning-text'), c(bg)), min: textThreshold })),
    // UI boundaries and indicators: 3:1.
    ...['background', 'surface', 'sidebar'].map((bg) => ({ name: `focus on ${bg}`, ratio: contrast(c('focus'), c(bg)), min: UI })),
    // The context meter's FILL is a graphic (the bar), held to 3:1 against its
    // track surface — the three steps of the same intent, measured.
    ...['background', 'surface', 'sidebar'].flatMap((bg) => (['success', 'warning', 'danger'] as const).map((role) => ({ name: `${role} fill on ${bg}`, ratio: contrast(c(role), c(bg)), min: UI }))),
    ...['background', 'field', 'surface'].map((bg) => ({ name: `border-strong on ${bg}`, ratio: contrast(c('border-strong'), c(bg)), min: UI })),
    ...['background', 'field'].map((bg) => ({ name: `composer boundary on ${bg}`, ratio: contrast(c('composer-border'), c(bg)), min: UI })),
    // --ds-color-border-subtle is a DECORATIVE hairline (the rail edge, the
    // quiet separators, card outlines), like --ds-color-border: it separates
    // content without identifying a component or a state, so WCAG 1.4.11's
    // 3:1 does not apply to it (the same reason `border` is not measured).
    // Any boundary that must be PERCEIVED as a control uses border-strong
    // (measured above) — never this role.
    ...['background', 'surface'].flatMap((bg) => [
      { name: `success (graphic) on ${bg}`, ratio: contrast(c('success'), c(bg)), min: UI },
      { name: `danger (graphic) on ${bg}`, ratio: contrast(c('danger'), c(bg)), min: UI },
      { name: `accent (graphic) on ${bg}`, ratio: contrast(c('accent'), c(bg)), min: UI },
    ]),
  ];
}

for (const theme of THEMES) {
  for (const scheme of ['light', 'dark'] as const) {
    test(`${theme.label} / ${scheme}: every semantic pair meets its threshold`, () => {
      const failing = pairs(theme.id, scheme).filter((p) => p.ratio < p.min);
      assert.deepEqual(failing.map((p) => `${p.name}: ${p.ratio.toFixed(2)} < ${p.min}`), []);
    });
  }
  test(`${theme.label}: the accent stays ≥ 15° from the status hues`, () => {
    const d = accentHueDistances(theme.id);
    assert.ok(d.success >= 15 && d.danger >= 15 && d.focus >= 15, JSON.stringify(d));
  });
  test(`${theme.label}: the primary family follows D-T6 (ink themes: primary = text; coloured themes: primary = accent)`, () => {
    for (const scheme of ['light', 'dark'] as const) {
      const v = resolved(theme.id, scheme);
      const t = themeById(theme.id);
      if (t.accent === 'ink') {
        assert.ok(sameColor(v['--ds-color-primary'], v['--ds-color-text']), `${scheme} primary = text`);
        assert.ok(sameColor(v['--ds-color-accent'], v['--ds-color-primary']), `${scheme} accent = primary`);
      } else {
        assert.ok(sameColor(v['--ds-color-primary'], v['--ds-color-accent']), `${scheme} primary = accent`);
        assert.ok(sameColor(v['--ds-color-primary-hover'], v['--ds-color-accent-hover']), `${scheme} hover`);
        assert.ok(sameColor(v['--ds-color-on-primary'], v['--ds-color-on-accent']), `${scheme} on-primary = on-accent`);
      }
    }
  });
  test(`${theme.label}: High Contrast really is (7:1 text, 3:1+ boundaries)`, () => {
    if (!theme.highContrast) return;
    for (const scheme of ['light', 'dark'] as const) {
      const v = resolved(theme.id, scheme);
      for (const bg of ['background', 'sidebar', 'surface', 'field']) {
        assert.ok(contrast(v['--ds-color-text'], v[`--ds-color-${bg}`]) >= TEXT_HC, `${scheme} text on ${bg}`);
      }
      assert.ok(contrast(v['--ds-color-border-strong'], v['--ds-color-field']) >= UI);
    }
  });
}

test('the colour math is the standard one (WCAG ratios for known pairs)', () => {
  assert.ok(Math.abs(contrast('#000000', '#ffffff') - 21) < 0.01);
  assert.ok(Math.abs(contrast('#767676', '#ffffff') - 4.54) < 0.02, 'the AA grey');
  assert.ok(Math.abs(luminance('#ffffff') - 1) < 1e-9);
  assert.equal(hueDistance(350, 10), 20);
  assert.equal(hueDistance(152, 152), 0);
});

test('the OKLCH path converts known colours (independent reference vectors)', () => {
  // Red in OKLCH (Ottosson's reference) → sRGB (255, 0, 0); the violet accent as Chromium's canvas renders it.
  const red = oklchToSrgbBytes({ L: 0.6279553606, C: 0.2576833077, H: 29.2338851923 });
  assert.ok(Math.abs(red[0] - 255) <= 2 && red[1] <= 2 && red[2] <= 2, JSON.stringify(red));
  const violet = oklchToSrgbBytes({ L: 0.5, C: 0.17, H: 295 });
  assert.ok(violet.every((v, i) => Math.abs(v - [109, 71, 184][i]) <= 3), JSON.stringify(violet));
  // Identity keeps alpha: the overlay is black at 0.5 light / 0.7 dark, and those differ.
  assert.equal(parseColor('rgb(0 0 0 / 0.5)').a, 0.5);
  assert.ok(!sameColor('rgb(0 0 0 / 0.5)', 'rgb(0 0 0 / 0.7)'));
  assert.ok(sameColor('oklch(1 0 0)', '#ffffff'));
  assert.ok(!sameColor('oklch(0.6 0.14 152)', 'oklch(0.6 0.14 27)'), 'equal luminance, different hue');
});

test('Graphite is today: its light/dark values are the neutral ramp at hue 0, chroma 0', () => {
  const light = resolved('graphite', 'light');
  assert.equal(light['--ds-color-background'], 'oklch(1 0 0)');
  assert.equal(light['--ds-color-text'], 'oklch(0.2 0 0)');
  assert.equal(light['--ds-color-muted'], 'oklch(0.51 0 0)');
  assert.equal(light['--ds-color-border'], 'oklch(0.94 0 0)');
  assert.equal(light['--ds-color-focus'], '#2563eb');
  const dark = resolved('graphite', 'dark');
  assert.equal(dark['--ds-color-background'], 'oklch(0.2 0 0)');
  assert.equal(dark['--ds-color-sidebar'], 'oklch(0.16 0 0)');
  assert.equal(dark['--ds-color-text'], 'oklch(0.98 0 0)');
  assert.equal(dark['--ds-color-focus'], '#93c5fd');
  // Graphite's accent IS its ink (D-T6).
  assert.equal(light['--ds-color-accent'], light['--ds-color-primary']);
});

test('all theme and scheme pairs resolve the same color roles', () => {
  const reference = Object.keys(resolved('signature', 'light')).sort();
  for (const { id } of THEMES) for (const scheme of ['light', 'dark'] as const) {
    assert.deepEqual(Object.keys(resolved(id, scheme)).sort(), reference, `${id}/${scheme}`);
  }
});
