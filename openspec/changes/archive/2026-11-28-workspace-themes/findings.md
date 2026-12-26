# Findings — workspace-themes (research, 2026-11-28)

Two read-only lanes on the current tree (`5d39edb`): a token/colour audit
(lane A) and the constraints (lane B). Numbers are from greps on that tree.

## Lane A — the colour system today

| Priority | Finding (file:line / count) | Where it goes |
|---|---|---|
| P1 | **180 literal colours outside `tokens.css`**, 13 files: Chat.svelte 76, WorkSteps 32, ContextPanel 23, DelegationSlideout 15, Sidebar 11, Schedules 7, Agents 5, App 3, Skills 2, McpServers 2, ResizeMenu 1, Modal 1, Providers 1 | slice 1 migration (tasks 1.3) |
| P1 | **Dark-only fallbacks baked into `var()`**: `var(--ds-color-muted, #888)` ×28, `success, #22c55e` ×20, `border, #333` ×20, `primary, #6366f1` ×18, `primary, #3b82f6` ×11, `surface, #1e1e1e` ×10, `text, #eee` ×7, `hover, #2a2a2a` ×7, `field, #1a1a1a` ×6, `danger, #e5484d` ×6 — a missing token would silently render dark-on-light | slice 1 (`var(--x)`) |
| P2 | Raw roles without tokens: `#b3261e` danger (App.svelte confirm card), `#0008` dialog backdrop (Modal.svelte), `rgb(0 0 0 / .45)` overlay (App.svelte), `#fff` on-primary in several | new roles `overlay`; existing `danger`/`on-primary` |
| P2 | Two accent hues in fallbacks (`#6366f1` indigo, `#3b82f6` blue) that the tokens never deliver — `--ds-color-primary` is ink (`tokens.css:25,59`): components were designed for an accent the system does not have | the `accent` role (D-T6) |
| P2 | Input boundaries use the decorative divider token (`--ds-color-border` = `--neutral-94`, ≈1.2:1 on white) — fine for dividers, below 3:1 for the only boundary of an input | `border-strong` |
| gap | The token file mixes tiers: neutrals are primitives (`--neutral-*`), status colours are raw values inside the semantic block (`tokens.css:23,28–30,57,62–64`) | the three tiers (design §"token system") |
| gap | The component-token idiom exists locally: Chat's `--accent: var(--ds-color-primary)` (`Chat.svelte:545`) | generalize (tier 3) |
| gap | `theme-color` is a fixed `#171717` (`index.html:6`) regardless of scheme | the apply effect |
| good | Status colours are already OKLCH with distinct hues (danger 27°, success 152°, focus blue ≈ 262°) and already the roles the product renders — no `warning` ramp to carry | shared status ramps |
| contracts | e2e selectors to keep: "Switch to light theme"/"Switch to dark theme" (header toggle), the Settings dialog name, the nav `aria-current="page"` sections, the axe matrix (shell + Settings, both schemes, ≥ 24 px targets) — `shell.spec.ts:52–85,120–135` | kept by design; extended per theme |

## Lane B — constraints and architecture

| Finding | Disposition |
|---|---|
| `frontend-shell.md` "Reference-derived visual choices: zero-chroma neutral surfaces" (the Open WebUI reference) | Graphite IS that reference and stays the default; the other themes are opt-in — the doc is reworded, not the default changed |
| desktop-shell: "reloading … no localStorage, sessionStorage, IndexedDB, or cookies"; the constitution: persistent state under `~/.zbot` → no browser persistence | in-memory appearance store now; `ui-preferences` (contract-first) persists `appearance` with the layout — the handoff's next change |
| FSD: the appearance store is app-owned (like `layout.svelte.ts`); the registry/generator is `shared/styles` (no upward imports); Settings is a feature and receives the store as a prop or reads a passed-in `appearance` object | design §"scheme model" |
| Runes: `matchMedia` + a listener in an effect; the apply effect runs before paint (as today's `data-theme` effect); Graphite primitives inline in `:root` for first paint | design §risks 2 |
| Svelte scoped styles can hold tier-3 tokens on the component root (`--bubble-bg: var(--ds-color-primary)`) | design §"Tier 3" |
| Tests: `node --test` for the palette (erasable TS; OKLCH → sRGB → luminance is pure math); Playwright per theme × scheme for axe and computed styles; the ≥ 24 px check extended to the theme cards | tasks 1.1, 2.3 |
| Platform patterns (VS Code: two defaults + a live-preview picker; Slack/Notion: light/dark/system + a curated set) | design §"Settings → Appearance"; no arbitrary hue picker as the primary control |

## Web lane

Not run: the palette anchors in design.md are derived from the OKLCH ramp
rules (token-architecture, better-colors) and will be **measured** by the
unit test rather than researched; the contrast thresholds are WCAG 2.2
(1.4.3 text 4.5:1 / 7:1, 1.4.11 UI 3:1), the hue-distance rule is
better-colors' (≥ 15° OKLCH hue).

## G1 — phase gate (zbot-reviewer: sol frontend, terra store/math, 2026-11-28): NEEDS-FIXES → fixed

| ID | Sev | Reviewer | Finding | Fix |
|---|---|---|---|---|
| F1 | P1 | both | Accent fills (the user bubble, Send, the (i) button, New Research's hover) paired `accent` with `on-primary`; D-T6 was not implemented — coloured themes kept an INK `primary`, so Amber rendered white on amber (~3.7:1). | `resolved()` now mirrors the accent family into the primary family for coloured themes (primary = accent, hover, on-primary = on-accent); every accent fill uses `on-accent`; the unit test asserts the D-T6 invariant per theme × scheme and measures `on-primary × accent`. |
| F2 | P1 | both | Graphic roles still carried small text (links, analysis labels, complexity badges, agent labels, the ward name/lines, Settings `.badge.ok`/`.badge.warn`/`.danger`, `.pill.off`, `.fail-reason`, `.form-error`, `.test-status`, lint badges). | 28 rules moved to `accent-text` / `success-text` / `danger-text`; graphic roles remain for glyphs, borders, dots and fills. The axe matrix now audits a POPULATED research session (bubbles, links, badges, the Work tab) and hovered controls per theme × scheme. |
| F3 | P1 | terra | The destructive button put `on-primary` on `danger` — an unmeasured pair. | New role `--ds-color-on-danger` (paper light / ink dark); the button's fill is `danger-text` (so High Contrast holds 7:1); measured `on-danger × danger-text`. |
| F4 | P2 | sol | The composer's focus indicator used the theme accent (via `--accent`) before the shared focus colour; ordinary inputs and Settings inputs used the decorative/transparent border, so High Contrast promised a boundary it did not draw. | The composer focus ring is `--ds-color-focus` (border + 2 px ring); `input, select`, Settings fields and the composer use `border-strong`; the axe spec asserts the focused composer's border colour equals the focus role per theme × scheme. |
| F5 | P2 | both | The literal gate's id exclusion `["'(]#[a-zA-Z][\w-]*` also stripped quoted hex colours (`'#fff'`), and CSS colour keywords were not caught. | Exclusions are contextual (`href="#`, url(#, querySelector('#…)`); the colour regex requires a non-identifier char after the hex and catches keywords (`: white;`); the scanner is a function with its own regression test (quoted 3/6/8-digit hex, keywords, ids, hex-looking slugs). |
| F6 | P2 | both | The fallback test compared luminance (hue-agnostic, alpha-discarding). | `parseColor`/`sameColor` compare linear channels AND alpha; shadows compare as strings; independent OKLCH reference vectors (red → 255,0,0; the violet accent → Chromium's 109,71,184) pin the conversion. |
| F7 | P2 | both | Missing pairs/tests: `accent-text` on hover/field, `text` on `danger-soft`, `muted` on bubble/hover; the OS flipping after an explicit choice, the reverse toggle, `theme-color` after changes, reload → defaults. | All added (unit pairs; e2e: explicit Light then OS dark stays light; light→dark→light toggle; `theme-color` equals the registry's background after theme and scheme changes; reload returns to Graphite + System). |
| F8 | P1 (found by the populated audit) | — | The ward bar's "Leave" button was a 16 px-tall target (WCAG 2.5.8) — invisible to the empty-shell audits. | `min-height: 24px` + padding; the ≥ 24 px check now runs on the populated shell. |

### G1 round 2 (both reviewers)

| ID | Sev | Reviewer | Finding | Fix |
|---|---|---|---|---|
| F9 | P1 | both | Text in the graphic roles remained in Settings: `base.css .form-error` (Providers/MCP error copy), the Advanced cards' inline error/saved text. | → `danger-text` / `success-text`; the axe matrix now also audits Settings → Providers and → MCP in their daemon-unreachable states (error/status copy rendered). |
| F10 | P2 | terra | The reload test reset to defaults BEFORE reloading, so it could not tell "discarded" from "persisted defaults". | A non-default theme + explicit scheme is chosen immediately before the reload; Graphite + System are asserted after, and System is shown to follow the OS again. |
| F11 | P2 | terra | The scanner missed named colours in compound values (`background: white url(…)`) and names outside the short list (`rebeccapurple`). | The full CSS named-colour list, matched as the START of a declaration value or INSIDE a colour function's parentheses (`color-mix(… red …)`), never in prose; hex must be followed by a non-identifier character (so `'#abcdef-more'` is an id, not a colour); regression cases for each. |

| F12 | P2 | both (round 2) | Named colours mid-value (`border: red solid 1px`) and case-insensitive names slipped the scanner. | A named colour anywhere inside a declaration value (after `:` up to `; } ,`), case-insensitive; block comments are stripped across lines first (a multi-line `/* … red text … */` hint in WorkSteps was the first catch), so prose never matches; regression cases for each. |

| F13 | P2 | sol (round 3) | The named-colour list had a typo (`peachperu` for `peachpuff peru`) — `color: peachpuff` slipped through. | Fixed; the scanner test asserts the list has no duplicates and `peachpuff` is detected. |
| F14 | P2 | terra (round 3) | The Settings "unreachable" audits accepted `No providers`/`Add` as proof and never asserted an error state, so the F9 `.form-error` fix was not exercised. | The matrix aborts `/api/providers` and `/api/mcps`, asserts "Daemon unreachable." in both sections before axe; then recovers the list (Retry), opens the create form, submits to a mocked 409 and asserts `.form-error` contains "already exists" before auditing it — per theme × scheme. |

| D | decision | supervisor (DoD) | D-T3's `--t-*` CSS primitive layer is not materialised: `applyColours` writes resolved `--ds-*` values and `tokens.css` carries Graphite's resolved map. | Accepted amendment (design.md "Amendment at implementation"): tier 1 = the OKLCH anchors in `themes.ts`, tier 2 = `resolved()`'s role map (one source), tier 3 = component tokens. A CSS alias layer would have been a second source; `tokens-fallback.test.ts` guards the first-paint copy. D-T3's properties (one source, testable, Graphite inline, no generated file) hold. |
