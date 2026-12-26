// tokens.css carries Graphite as the static first-paint fallback; it must
// equal what the registry resolves for Graphite in both schemes, or the
// first frame would differ from the applied theme.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { sameColor } from '../../src/shared/styles/palette.ts';
import { resolved } from '../../src/shared/styles/themes.ts';

const css = readFileSync(new URL('../../src/shared/styles/tokens.css', import.meta.url), 'utf8');

function block(selector: string): Record<string, string> {
  const start = css.indexOf(`${selector} {`);
  const end = css.indexOf('}', start);
  const out: Record<string, string> = {};
  for (const line of css.slice(start, end).split('\n')) {
    const m = line.match(/^\s*(--ds-[\w-]+):\s*(.+?);\s*$/);
    if (m) out[m[1]] = m[2];
  }
  return out;
}

for (const [selector, scheme] of [[':root', 'light'], ["[data-scheme='dark']", 'dark']] as const) {
  test(`tokens.css ${selector} equals resolved('graphite', '${scheme}') colour for colour`, () => {
    const fromCss = block(selector);
    const fromRegistry = resolved('graphite', scheme);
    for (const [prop, value] of Object.entries(fromRegistry)) {
      assert.ok(prop in fromCss, `${prop} missing from tokens.css ${selector}`);
      if (prop.startsWith('--ds-shadow-')) { assert.equal(fromCss[prop], value, prop); continue; }
      // Colour identity: channels AND alpha (not luminance — two hues can share it).
      assert.ok(sameColor(fromCss[prop], value), `${prop}: css ${fromCss[prop]} vs registry ${value}`);
    }
    // And nothing in the CSS block is unknown to the registry.
    // And no COLOUR token in the CSS block is unknown to the registry (radius/font/spacing tokens live here too).
    for (const prop of Object.keys(fromCss)) if (/^--ds-(color|shadow)-/.test(prop)) assert.ok(prop in fromRegistry, `${prop} in tokens.css but not in the registry`);
  });
}
