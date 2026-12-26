# Tasks

## 0. Decisions (operator) — D-T1…D-T6 in design.md

- [x] 0.1 Decided (operator, 2026-11-28: "all approved"): D-T1 scope (tokens +
  registry + contrast tests + migration + 5 themes + Appearance in memory;
  persistence → `ui-preferences`), D-T2 Graphite (default) / Violet / Amber /
  Teal / High Contrast, D-T3 runtime registry + OKLCH generator with CSS
  semantics per scheme and Graphite inline for first paint, D-T4 measured
  contrast per theme × variant (AA; High Contrast 7:1) + axe per theme ×
  variant, D-T5 Appearance first with System / Light / Dark and the header
  toggle kept, D-T6 shared status colours, accent ≥ 15° from them, primary
  = ink for Graphite/High Contrast and the accent otherwise.

## 1. Slice 1 — the token system (no visible change beyond fixed fallbacks)

- [x] 1.1 `shared/styles/palette.ts` (OKLCH ramp generation: one hue per
  ramp, vividness mid-ramp, fine steps at the light end; role → step per
  scheme; relative-luminance contrast) + `shared/styles/themes.ts` (the five
  themes: id, label, description, neutral/accent anchors). Verify:
  `tests/unit/palette.test.ts` — every semantic pair per theme × scheme
  (AA; High Contrast 7:1 text), status accents ≥ 15° from the theme hue.
- [x] 1.2 `shared/styles/tokens.css` → the semantic roles (`--ds-color-*` /
  `--ds-shadow-*`) with Graphite's resolved map inline for first paint
  (`:root` / `[data-scheme='dark']`; kept equal to the registry by
  `tokens-fallback.test.ts`), the new roles (`accent`, `accent-soft`,
  `on-accent`, `border-strong`, `overlay`, `shadow`, `success-text`,
  `danger-text`, `on-danger`). Primitives live in the registry, not in CSS
  (design.md "Amendment at implementation"). Verify: shell/branding specs
  green; computed styles match Graphite's current values exactly (the spec
  pins background/text/border-strong/primary in both schemes).
- [x] 1.3 Migrate every literal colour by file (Chat 76, WorkSteps 32,
  ContextPanel 23, DelegationSlideout 15, Sidebar 11, Schedules 7, Agents 5,
  App 3, Skills/McpServers/ResizeMenu/Modal/Providers): `var(--x, #f)` →
  `var(--x)`; raw values → roles; component tokens (`--bubble-bg`,
  `--accent`, `--step-live`) on component roots. Verify: a unit test that
  greps `src/` for literal colours outside `tokens.css`/`themes.ts` → zero;
  screenshots per theme.

## 2. Slice 2 — the appearance store, Settings → Appearance, the header

- [x] 2.1 `app/appearance.svelte.ts` (runes: `theme`, `scheme`, `resolved`,
  the `matchMedia` listener, the apply effect incl. `meta[theme-color]`);
  App's scheme effect moves onto it; the header toggle flips `resolved` and
  sets `scheme` (the names "Switch to light theme"/"Switch to dark theme"
  kept). Verify: specs for System-follows-media, toggle-sets-explicit.
- [x] 2.2 Settings → Appearance (first section): the scheme radiogroup
  (System / Light / Dark), the theme radiogroup (five cards from the
  registry with live swatches; roving tabindex, arrows wrap, Home/End,
  `aria-checked`; instant apply), "Reset to defaults". Verify: keyboard
  spec; the e2e contracts (nav `aria-current`, dialog name) untouched.
- [x] 2.3 Axe per theme × scheme (shell + Settings, light and dark, both
  themes' extremes), 320 px / 200 %, the ≥ 24 px target check on the cards.
  Verify: the matrix spec.

## 3. Docs, gate, closure

- [x] 3.1 Docs + phase gate (sol + terra): three rounds, F1–F14 fixed (findings.md G1), both APPROVE: `frontend-shell.md` (the token system, the theme set, the
  appearance store, the zero-chroma reference qualified as Graphite =
  the reference look), `frontend/AGENTS.md` (the three tiers, no literal
  colours, the registry as the only place primitives change),
  `product-context.md` (Appearance). Phase gate (gpt-6.1-sol + terra on the
  store).
- [x] 3.2 Final zbot-reviewer pass (DoD: NOT-READY → fixed → READY-FOR-
  ARCHIVE; signoff.md §2); `task verify` with the dev stack stopped —
  every task green except the load-flaky machine-qualified backend budget
  (Go suite untouched; signoff.md §4); archived as
  `2026-11-28-workspace-themes`, scenario audit PASS (signoff.md §4);
  screenshots of every theme (light + dark, shell + Settings) in
  `evidence/` (signoff.md §3).

## Follow-ups (NOT this change)

- `ui-preferences` — daemon-owned persistence of `{ layout, appearance:
  { theme, scheme } }` (contract-first, `CONTRACT_CHANGE=1`), replacing the
  in-memory store's defaults on load.
- User-defined themes (an accent hue picker constrained by the ≥ 15° rule
  and the contrast test) — only if the curated set proves insufficient.
