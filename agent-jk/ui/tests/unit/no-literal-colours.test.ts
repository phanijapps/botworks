// The token gate (workspace-themes design.md "Migration"): no literal colour
// anywhere in src/ except the three tier-1 files (tokens.css, themes.ts,
// palette.ts). Components reference roles.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';

const SRC = new URL('../../src/', import.meta.url).pathname;
const ALLOWED = new Set(['shared/styles/tokens.css', 'shared/styles/themes.ts', 'shared/styles/palette.ts']);
const EXT = /\.(svelte|css|ts)$/;
// Every CSS named colour. (`transparent` is a colour value too, but the
// components legitimately use it in color-mix and borders, so it is NOT
// in this list; `currentcolor` is a keyword, not a literal.)
const NAMED = 'aliceblue antiquewhite aqua aquamarine azure beige bisque black blanchedalmond blue blueviolet brown burlywood cadetblue chartreuse chocolate coral cornflowerblue cornsilk crimson darkblue darkcyan darkgoldenrod darkgray darkgreen darkgrey darkkhaki darkmagenta darkolivegreen darkorange darkorchid darkred darksalmon darkseagreen darkslateblue darkslategray darkslategrey darkturquoise darkviolet deeppink deepskyblue dimgray dimgrey dodgerblue firebrick floralwhite forestgreen fuchsia gainsboro ghostwhite gold goldenrod gray grey green greenyellow honeydew hotpink indianred indigo ivory khaki lavender lavenderblush lawngreen lemonchiffon lightblue lightcoral lightcyan lightgoldenrodyellow lightgray lightgreen lightgrey lightpink lightsalmon lightseagreen lightskyblue lightslategray lightslategrey lightsteelblue lightyellow lime limegreen linen magenta maroon mediumaquamarine mediumblue mediumorchid mediumpurple mediumseagreen mediumslateblue mediumspringgreen mediumturquoise mediumvioletred midnightblue mintcream mistyrose moccasin navajowhite navy oldlace olive olivedrab orange orangered orchid palegoldenrod palegreen paleturquoise palevioletred papayawhip peachpuff peru pink plum powderblue purple rebeccapurple red rosybrown royalblue saddlebrown salmon sandybrown seagreen seashell sienna silver skyblue slateblue slategray slategrey snow springgreen steelblue tan teal thistle tomato violet wheat white whitesmoke yellow yellowgreen'.split(' ');
// Literals and colour functions; then a named colour ANYWHERE inside a
// declaration value (after `:` up to `;`/`}`/`,`), case-insensitively —
// `border: red solid 1px`, `background: white url(…)`, `color: rebeccapurple`.
// Comments are stripped first, so prose ("the ward green") never matches.
const CORE = /#[0-9a-fA-F]{3,8}(?![\w-])|\brgba?\(|\boklch\(|\boklab\(|\bhsla?\(|\bcolor\(/;
const VALUE_NAMED = new RegExp('(?<=:[^;{}]*\\b)(' + NAMED.join('|') + ')(?=\\b)', 'i');
// HTML/Svelte and CSS comments are never colours.
const COMMENT = /\/\/.*$|<!--.*?-->/g;
// `#` that names an element (a fragment href, an id lookup), never a colour.
const ID_REFERENCE = /(href=["']#|url\(#|querySelector(?:All)?\(\s*["']#|getElementById\(\s*["']#|closest\(\s*["']#|aria-controls=["']#|id=["']#)\w[\w-]*/g;

/** The lines of `source` that carry a literal colour (exported for the scanner's own regression test). */
export function colourLines(source: string): number[] {
  const hits: number[] = [];
  // Block comments first (they can span lines; keep the line count), then per-line comments.
  const noBlocks = source.replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, ''));
  noBlocks.split('\n').forEach((line, i) => {
    const code = line.replace(COMMENT, '').replace(ID_REFERENCE, '');
    if (CORE.test(code) || VALUE_NAMED.test(code)) hits.push(i + 1);
  });
  return hits;
}

function* walk(dir: string): Generator<string> {
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) yield* walk(path);
    else if (EXT.test(path)) yield path;
  }
}

test('no literal colour outside tokens.css / themes.ts / palette.ts', () => {
  const offenders: string[] = [];
  for (const path of walk(SRC)) {
    const rel = relative(SRC, path);
    if (ALLOWED.has(rel)) continue;
    for (const n of colourLines(readFileSync(path, 'utf8'))) offenders.push(`${rel}:${n}`);
  }
  assert.deepEqual(offenders, []);
});

test('the scanner: quoted hex colours, named colours in compound values and keywords are caught; element ids and prose are not', () => {
  assert.deepEqual(colourLines('.x { background: white url(a.png); }'), [1]);
  assert.deepEqual(colourLines('.x { color: rebeccapurple; }'), [1]);
  assert.deepEqual(colourLines('.x { border: 1px solid color-mix(in oklab, red 50%, transparent); }'), [1]);
  assert.deepEqual(colourLines('.x { border: RED solid 1px; }'), [1]); // case-insensitive, mid-value
  assert.deepEqual(colourLines('.x { color: peachpuff; }'), [1]);
  assert.equal(NAMED.length, new Set(NAMED).size); // no typos, no duplicates
  assert.deepEqual(colourLines('.x { border: red solid 1px; } // a red border, like the ward green'), [1]);
  assert.deepEqual(colourLines('// TODO: make the badge green'), []); // comments are prose
  assert.deepEqual(colourLines('{/* the active row is black in Graphite */}'), []);
  assert.deepEqual(colourLines('  /* Error hint: the danger color as a BORDER — red text\n     on a neutral pill */\n  .pill { color: var(--ds-color-danger-text); }'), []);
  assert.deepEqual(colourLines('// the ward green and the red badge stay tokens'), []);
  assert.deepEqual(colourLines('.x { background: var(--ds-color-surface); }'), []);

  // Quoted hex values in TS, every length, and CSS colour keywords.
  assert.deepEqual(colourLines("const c = '#fff'; const d = '#abcdef'; const e = '#12345678';"), [1]);
  assert.deepEqual(colourLines('.x { color: white; }\n.y { background: black }'), [1, 2]);
  // `#` naming an element — a fragment, an id lookup, an aria-controls target, a hex-looking slug — is not a colour.
  assert.deepEqual(colourLines('<a href="#workspace"></a>'), []);
  assert.deepEqual(colourLines("document.querySelector('#composer-input'); getElementById('right-sidebar')"), []);
  assert.deepEqual(colourLines('aria-controls="right-sidebar" id="left-sidebar"'), []);
  assert.deepEqual(colourLines("const slug = '#abcdef-more'; const ward = '#stock-analysis';"), []);
  assert.deepEqual(colourLines('background: url(#gradient);'), []);
});
