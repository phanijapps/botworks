# Signoff — workspace-themes

**Change:** `workspace-themes` — a measured three-tier token system (primitive
OKLCH ramps per theme → semantic roles written once per scheme → component
tokens), the migration of every literal colour, a curated theme set
(Graphite default, Violet, Amber, Teal, High Contrast) from a runtime
registry with per-theme × scheme contrast tests, Settings → Appearance
(System / Light / Dark + an APG radio-group theme picker with live swatches),
in memory until `ui-preferences`. Frontend only; no contract change.
**Branch:** `feature/provider-plane-and-model-catalog`. **Date:** 2026-11-28.
**Status:** complete — gated (G1: three rounds, sol + terra APPROVE);
DoD-passed (NOT-READY → fixed → READY-FOR-ARCHIVE, §2); verified (§4: every
`task verify` task green except the load-flaky machine-qualified backend
budget, recorded for the operator); archived as `2026-11-28-workspace-themes`
with the scenario audit below.

## 1. What shipped

- **The token system** — `shared/styles/palette.ts` (OKLCH → OKLab → linear
  sRGB, WCAG luminance/contrast, colour identity with alpha, sRGB bytes)
  and `shared/styles/themes.ts` (the registry: five themes, each a neutral
  ramp and an accent; shared status ramps; `resolved()` maps roles to
  colours per theme × scheme; `applyColours` writes them onto `<html>`).
  `tokens.css` carries Graphite as the first-paint fallback and is kept
  equal to the registry by a test. Roles added for the migration: `accent`,
  `accent-hover`, `accent-soft`, `accent-text`, `on-accent`, `border-strong`,
  `overlay`, `shadow-popover`, `shadow-tooltip`, `success-text`,
  `danger-text`, `on-danger`. D-T6: `primary` is ink for Graphite/High
  Contrast and the accent otherwise (the registry mirrors the accent family
  into the primary family).
- **Measured, not eyeballed** — `tests/unit/palette.test.ts`: for every
  theme × scheme, text/muted on every surface, every filled label
  (`on-primary`, `on-accent`, `on-danger`), accent-coloured and status text
  on the surfaces they render on, focus and strong boundaries ≥ 3:1, status
  graphics ≥ 3:1; High Contrast ≥ 7:1 for text; accents ≥ 15° OKLCH hue from
  the status colours; independent OKLCH reference vectors (red → 255,0,0;
  the violet accent → Chromium's 109,71,184).
- **The migration** — 180 literal colours → roles (112 lines by regex, the
  rest by hand); `tests/unit/no-literal-colours.test.ts` fails the suite on
  any hex/`rgb()`/`oklch()`/named colour outside the two tier-1 files
  (contextual id exclusions, multi-line comments stripped, its own
  regression cases). Graphic roles no longer carry text (28+ rules moved to
  the `*-text` roles).
- **The appearance store** — `app/appearance.svelte.ts`: theme + scheme
  (System follows the OS live), the apply effect (inline colours, datasets,
  `meta[theme-color]`), `toggleScheme`, `reset`; created in App, passed to
  Settings structurally (features never import app).
- **Settings → Appearance** (first section) — the scheme radio group and the
  theme picker (`features/settings/Appearance.svelte`: five cards with live
  swatches from the registry, roving tabindex via `shared/ui/roving.ts`,
  arrows wrap, Home/End, instant apply, "Reset appearance"). The header
  sun/moon flips the shown variant and makes it explicit.
- **A11y fixed along the way** — input boundaries and the composer use
  `border-strong`; the composer's focus ring is the shared focus colour;
  the destructive button is `danger-text`/`on-danger`; the ward bar's
  "Leave" target grew to 24 px.
- **Docs** — `docs/architecture/frontend-shell.md` (three tiers, the Themes
  paragraph, Graphite = the reference), `frontend/AGENTS.md` (the tiers, the
  registry, the gate), `docs/product/product-context.md` (Appearance).

## 2. Gate history (zbot-reviewer; findings.md G1)

| Gate | Verdict → outcome |
|---|---|
| G1 round 1 (sol + terra) | NEEDS-FIXES: 3 P1 (accent fills paired with `on-primary` and D-T6 unimplemented — Amber rendered white on amber; graphic roles carrying small text in ~30 rules; the danger button's unmeasured label) + P2s (focus/border migration, the gate regex swallowing quoted hex, luminance-only fallback equality, missing pairs and lifecycle tests) → all fixed (F1–F8); the populated audit also found a 16 px "Leave" button |
| G1 round 2 | 1 P1 (Settings error copy still on the graphic role — `base.css .form-error`, the Advanced cards) + P2s (the reload test; named colours mid-value; then case-insensitive and multi-line-comment coverage) → fixed (F9–F12) |
| G1 round 3 | 2 P2 (a typo in the named-colour list; the Settings "unreachable" audits accepting non-error states) → fixed (F13, F14: the matrix asserts "Daemon unreachable." and a `.form-error` from a mocked 409 before auditing). **sol: APPROVE; terra: APPROVE** |
| DoD pass (sol, task 3.2) | NOT-READY → fixed: an unrecorded D-T3 materialisation (now design.md "Amendment at implementation"); four P2 — the theme group ignored ←/→ (now all four arrows, asserted); `success-text` on `hover` unmeasured (added); closure records contradicting the code (`--t-*` in task 1.2, border/primary pins promised but not asserted — now asserted, six vs seven audited states, F12 missing from the round-2 row, an unqualified zero-chroma line, two vs three tier-1 files); unused `preview()` and three stale comments (removed/rewritten). Re-verified below. |

## 3. Test evidence

- `pnpm test:unit` — 47 passed: `palette.test.ts` 28 (every theme × scheme
  pair set, hue distances, High Contrast, D-T6, reference vectors, Graphite
  pinned), `layout-rules.test.ts` 11, `recent-ids.test.ts` 4,
  `tokens-fallback.test.ts` 2, `no-literal-colours.test.ts` 2 (the gate +
  its scanner regressions).
- `pnpm exec playwright test` — 153 passed: the 138 existing (the specs that
  relied on Providers being the default Settings section now click it:
  `providers.spec.ts` helper, `models.spec.ts` ×3, `shell.spec.ts`) + 15 in
  `tests/workspace-themes.spec.ts` (Graphite pinned to the DOM in both
  schemes; a theme re-colours every surface with no Graphite tracer left;
  the APG pickers; System/Light/Dark incl. an OS flip after an explicit
  choice, both toggle directions, `theme-color`, reset, a non-default choice
  then reload → defaults; the 320 px / 200 % reflow; and the axe matrix —
  5 themes × 2 schemes, each auditing seven states: Settings on Appearance,
  Providers unreachable, MCP unreachable, a failed provider create
  (`.form-error`), the populated research shell, hovered controls — with
  the ≥ 24 px target check and the focused composer's border colour).
- Evidence: `evidence/<theme>-<scheme>.png` and `-settings.png` (20 images;
  `node tests/_live/theme-shots.mjs` from `frontend/`, dev server + route
  mocks, no run).

## 4. Verification

**`task verify` with the dev stack stopped** (`~/go/bin/task` on PATH), on
the final tree, 2026-11-28:

- `gates:backend`, `codegen` (zero contract drift), `lint`, `lint:backend`,
  `test` (30 packages under `-race`), `test:chitta:ladybug`, `build`,
  `check:frontend` (svelte-check 0 errors, 1 pre-existing CapabilityCard
  warning; `vite build` OK) and `test:frontend` (`pnpm test`: 47 unit +
  153 Playwright — the first run under `task verify` caught two theme
  specs whose mock had leaned on the running daemon for the ward roster;
  they are hermetic now) — **all green**, run inside `task verify` up to
  the budget step and individually (`/tmp/task-verify-themes-rest.log`).
- `budget:backend` (rule 4.3, machine-qualified 30 s warm suite) —
  **load-flaky on this box**: 30.3 s and 30.4 s under an ambient load of
  2.2–3.3 (the operator's desktop), `budget gates: OK` once standalone in
  between. The Go suite is byte-identical to the previous change's tree
  (`git diff --stat -- backend/ contracts/` is empty), so this is the same
  environmental variance recorded in the workspace-panels signoff §4 — not
  a regression. Operator action unchanged: a quiet-box `task verify` for
  the single green run on record, or revisit the constant. Logs:
  `/tmp/task-verify-themes.log`, `/tmp/task-verify-themes-rest.log`.

**Archive + scenario audit (3.2):** `openspec archive workspace-themes -y` →
"Change 'workspace-themes' archived as '2026-11-28-workspace-themes'";
`openspec/specs/desktop-shell/spec.md` synced (+3 requirements, ~1
modified, 0 removed). Audit of the synced headers: the MODIFIED requirement
"Accessible overlays and theme control" keeps BOTH original scenarios
(Keyboard settings flow; Theme preview) and gains "System appearance"; the
three ADDED requirements (A theme applies everywhere without persistence —
1 scenario; Every theme is measured — 1; The theme picker is operable by
keyboard — 1) are present; every other requirement and scenario of the
spec is unchanged. `openspec validate --specs`: all pass.

## 5. Accepted limitations

- The theme and scheme live in memory until `ui-preferences` (the next
  change) persists `appearance: { theme, scheme }` with the layout.
- Tinted light themes use step 980 for the page background because `oklch`
  at L = 1 cannot hold chroma (it would clip to pure white); cards stay
  white so they lift off the page.
- The literal gate is lexical (hex, colour functions, every CSS named colour
  in declaration values or colour functions, comments stripped), not a CSS
  parser; a colour smuggled through a computed string would need a review.
