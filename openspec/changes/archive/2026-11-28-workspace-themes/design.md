# Design

## Context (measured — findings.md lane A)

`shared/styles/tokens.css` is a flat semantic set: `:root` (light) and
`[data-theme='dark']` alias ~16 `--ds-color-*` roles; the neutrals are OKLCH
primitives (`--neutral-16…98`, hue 0 chroma 0) but the status colours are raw
values (`--ds-color-danger: oklch(0.55 0.19 27)`, `--ds-color-success:
oklch(0.6 0.14 152)`, `--ds-color-focus: #2563eb`), and `--ds-color-primary`
IS the text colour (ink): the design language is monochrome, status-coloured,
Open WebUI-flavored (`frontend-shell.md` "Reference-derived visual choices").
Components carry 180 literal colours (proposal), 28 of them `#888` fallbacks
for `--ds-color-muted` — dark-theme assumptions that would be wrong in light
if the token ever went missing — and raw `#b3261e`/`#0008`/`#fff`. Chat
already uses the component-token idiom locally (`--accent: var(--ds-color-
primary)`, `Chat.svelte:545`) — the pattern to generalize. Settings' sections
are a button list with `aria-current="page"` (`Settings.svelte:18–26`); the
scheme is `matchMedia` at init + a header toggle (`App.svelte:31,52,114`);
`index.html` pins `theme-color #171717`.

Binding specs (lane B): desktop-shell "Accessible overlays and theme control"
(Theme preview scenario: a theme toggle with a visible state change — kept),
"Daemon-independent local preview" (no browser storage → in-memory until
`ui-preferences`), "Karta product identity" (the wordmark and names do not
depend on colour). Platform patterns: VS Code ships two default themes plus
a picker with live preview; Slack/Notion offer light/dark/system and a small
curated set — never an arbitrary hue picker as the primary control.

## Goals / Non-Goals

Goals: a token system that makes a theme a single block of primitives; a
curated set whose every pair is measured; a Settings surface that is a
pleasure (preview, keyboard, instant); zero literal colours in `src/`; every
existing e2e contract kept. Non-Goals: persistence, custom themes, fonts.

## The token system — `shared/styles/`

**Tier 1, primitives** (`--t-<ramp>-<step>`), one neutral ramp and one accent
ramp per theme, plus the shared status ramps. Steps exist because a role
consumes them (token-architecture "every step has a job"):

| step | neutral (light) | neutral (dark) | accent |
|---|---|---|---|
| 0 | background | text | — |
| 1 | sidebar | text | — |
| 2 | surface (cards) | surface | soft (tints, chip fills) |
| 3 | field (inputs), hover | hover, field | — |
| 4 | border, border-strong | border-strong | hover |
| 5 | muted text | muted text | primary |
| 6 | text | border | on-primary |

Status ramps (`--t-success-*`, `--t-danger-*`, `--t-focus-*`) are shared by
all themes: the product renders them (ward green, danger red, focus blue) and
each theme's accent hue stays **≥ 15° OKLCH hue** away from all three
(better-colors "one colour, one meaning").

**Tier 2, semantics** (`--ds-color-*`): written ONCE per scheme in
`tokens.css`, pointing at the theme's primitives —
`:root { --ds-color-background: var(--t-neutral-0); --ds-color-text:
var(--t-neutral-6); --ds-color-primary: var(--t-accent-5); … }` and
`[data-scheme='dark'] { … var(--t-neutral-0) … }`. New roles the migration
needs: `accent` (interactive emphasis), `accent-soft` (chip/badge fills),
`on-accent`, `border-strong` (input boundaries — 3:1), `overlay` (dialog
backdrop), `shadow`, `on-accent-muted`.

**Tier 3, components**: `--bubble-bg`, `--accent`, `--step-live`… reference
semantics only. Svelte-scoped styles get theirs on the component root.

**Registry + generator (D-T3):** `shared/styles/themes.ts` holds the
themes — `{ id, label, neutral: { hue, chroma }, accent: … }` — and maps
roles per scheme; `palette.ts` holds the OKLCH maths (ramp steps at fixed
lightness with the theme's hue and chroma held end to end, sRGB conversion,
contrast). `applyColours(root, theme, scheme)` writes the resolved `--ds-*`
values on `document.documentElement`; the appearance store sets
`data-theme`/`data-scheme` (the CSS keeps Graphite's resolved map inline in
`:root` as the first-paint default). One source of truth, no generated file
to drift, and the SAME module feeds the unit tests. See "Amendment at
implementation" below for how the tiers are materialised.

**The set (D-T2), worked numbers** (OKLCH L C H; the generator computes the
steps; these are the anchors the contrast test pins):

| Theme | neutral (hue, chroma) | accent anchors — light / dark | Notes |
|---|---|---|---|
| **Graphite** (default) | 0, 0 | primary = ink (L .20 / .98) — today's look, byte-for-byte | `--ds-color-primary` stays text-ink |
| **Violet** | 290, 0.015 | primary `0.50 0.17 295` / `0.72 0.14 295`; soft `0.95 0.03` / `0.30 0.06` | on-primary white (light) / ink (dark) |
| **Amber** | 75, 0.015 (warm paper) | primary `0.58 0.15 70` / `0.80 0.13 70`; soft `0.95 0.05` / `0.30 0.04` | on-primary INK in both (white on amber fails 4.5:1) |
| **Teal** | 200, 0.012 (cool slate) | primary `0.48 0.10 185` / `0.78 0.10 185`; soft `0.95 0.03` / `0.28 0.04` | 27° from success green — distinct |
| **High Contrast** | 0, 0 (pure) | primary = ink; `muted` = `text`; `border` = `text` | 7:1 text, 3:1+ every boundary |

"Fill exactly one action per view": `primary` is the filled emphasis (the
Send button, the user bubble, the active row stripe) — ink in Graphite and
High Contrast, the accent elsewhere; `accent-soft` carries the chip/badge
tints (analysis chip, ward card, skill chips) that today borrow `primary`.

**Measured, not eyeballed (D-T4):** `tests/unit/palette.test.ts` — for every
theme × scheme: `text`/`muted` × {background, sidebar, surface, field} ≥
4.5:1 (High Contrast ≥ 7:1); `on-primary`/`primary` ≥ 4.5:1; `focus` ×
{background, surface, sidebar} ≥ 3:1; `border-strong` × {background, field}
≥ 3:1; `success`/`danger` × {background, surface} ≥ 3:1 as graphics (4.5:1
where they carry text — the ward name, the danger copy — the test names
those pairs). Contrast is computed from the OKLCH values (relative luminance
via linear sRGB); a failing pair fails the suite with the pair and its ratio.

## The scheme model

`app/appearance.svelte.ts` (runes): `theme` (default `graphite`), `scheme`
(`'system' | 'light' | 'dark'`, default `system`), `resolved = scheme ===
'system' ? media : scheme`, the `matchMedia` listener (updated live), and
the apply effect (`data-theme`, `data-scheme`, the `--t-*` write,
`meta[name=theme-color]` ← the scheme's background). The header toggle flips
`resolved` light↔dark and sets `scheme` to that value (leaving `system`
until the user touches it — the today-behaviour preserved); Settings'
Appearance offers the three-way control.

## Settings → Appearance

First section in the Settings nav (D-T5), icon `Palette`. Content: the
scheme control (a segmented `radiogroup`: System / Light / Dark), then the
theme list — `role="radiogroup" aria-label="Theme"`, each card a
`role="radio"` button with `aria-checked`, roving tabindex, ←/→/↑/↓ wrap,
Home/End; selecting applies immediately (preview) and the card shows five
swatches (background, sidebar, surface, accent, text) rendered from the
registry (so the picker never drifts from the theme), the theme's name, and
a one-line description ("Today's monochrome look", "Warm paper, amber
accent"). A "Reset to defaults" (Graphite + System) sits beside it. No
persistence copy: "Remembered once `ui-preferences` lands" is NOT shown —
the section simply does not promise persistence.

## Migration (slice 1, by file — the order of the audit)

Chat.svelte (76) → WorkSteps.svelte (32) → ContextPanel.svelte (23) →
DelegationSlideout.svelte (15) → Sidebar.svelte (11) → Schedules (7) →
Agents (5) → App (3) → Skills/McpServers/ResizeMenu/Modal/Providers (1–2
each). Each literal maps to an existing or new role; `var(--x, #fallback)`
becomes `var(--x)` (tokens always exist); `rgb(0 0 0 / .45)` → `overlay`;
`#0008` → `overlay`; `#b3261e` → `danger`; `#fff` → `on-primary`/`text`.
A grep gate lands in `tests/unit/` (or the backend-gates-style script): no
literal colour outside `tokens.css`/`themes.ts`.

## Amendment at implementation (D-T3, recorded 2026-11-28)

The three tiers landed with a different materialisation than the sketch
above, same properties:

- **Tier 1, primitives** are the OKLCH anchors in `shared/styles/themes.ts`
  — the neutral ramp's lightness steps, each theme's accent anchors, the
  shared status ramps — not CSS custom properties (`--t-*` was dropped).
- **Tier 2, semantics** is `resolved()`'s role map in the same module (the
  single source): `applyColours` writes the resolved concrete `--ds-*`
  values onto `<html>`. Putting the aliases in CSS as `var(--t-*)` would
  have made TWO sources (the CSS alias block and the TS role map); the
  implemented model has one, and `tokens.css` is a first-paint copy of
  Graphite's resolved map, kept equal to the registry by
  `tests/unit/tokens-fallback.test.ts` (channels + alpha, shadows as
  strings).
- **Tier 3, components** reference roles only; the gate test enforces it.

What D-T3 asked for holds: one source of truth, testable under `node --test`,
Graphite inline for first paint, no generated CSS file.

## Risks

1. **Contrast regressions in a theme** → the unit test per pair; axe per
   theme × scheme on the shell + Settings.
2. **First-paint flash** before the registry applies → Graphite's primitives
   stay inline in `:root`; the apply effect runs before paint (as today's
   `data-theme` effect).
3. **A contract (`Switch to light/dark theme` names, `aria-current` nav,
   dialog name `Settings`) breaks** → the Appearance section is additive;
   existing specs keep running; new specs per theme.
4. **Scope creep into `ui-preferences`** → the store is shaped for it
   (`appearance: { theme, scheme }`) but nothing is persisted here.

## Decisions — recommended; take them as a set or amend

- **D-T1 scope**: this change = token system + registry + contrast tests +
  the 180-literal migration + 5 themes + Appearance (in memory);
  persistence → `ui-preferences` immediately after (contract-first).
- **D-T2 the set**: Graphite (default), Violet, Amber, Teal, High Contrast.
- **D-T3 architecture**: runtime registry + OKLCH generator (one source of
  truth, testable in `node --test`), CSS semantics per scheme, primitives
  inline for Graphite; no generated CSS file.
- **D-T4 verification**: every semantic pair measured per theme × scheme in
  a unit test (AA; High Contrast AAA text); axe per theme × scheme.
- **D-T5 Settings**: Appearance is the FIRST Settings section; scheme =
  System / Light / Dark; the header toggle stays as the quick flip.
- **D-T6 colour meaning**: status colours (success, danger, focus) are
  shared across themes; each theme's accent stays ≥ 15° from them; `primary`
  = ink for Graphite/High Contrast and the accent for the others.
