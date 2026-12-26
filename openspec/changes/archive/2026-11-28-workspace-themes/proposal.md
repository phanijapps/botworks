# Proposal

## Why

Karta's shell is deliberately monochrome (`frontend-shell.md`: "zero-chroma
neutral surfaces") with exactly one light and one dark scheme
(`tokens.css:14–66`), and its colours are only half-tokenized: a grep for
literal colours outside `tokens.css` finds **180** across 13 files — 76 in
`Chat.svelte`, 32 in `WorkSteps.svelte`, 23 in `ContextPanel.svelte`,
15 in `DelegationSlideout.svelte` — most as `var(--ds-color-x, #darkFallback)`
with the fallback baked in (28× `#888`, 20× `#333`, 18× `#6366f1`,
11× `#3b82f6`), plus raw `#b3261e` (App danger), `#0008` (Modal backdrop),
`rgb(0 0 0 / .45)` (overlay), `#fff` on-primary. The "theme" control is a
light/dark toggle (`App.svelte:31,52`) with no choice of palette. A desktop
app people live in should let them pick a look they love — and the
precondition is a real token system (primitive → semantic → component), which
also removes the dark-only fallbacks that silently break the light theme.

## What Changes

- **A three-tier token system** — primitive ramps (one neutral ramp per
  theme, one accent ramp, the status ramps the product renders: success,
  danger, focus), a semantic layer (`--ds-color-*` roles, written once per
  scheme and pointing at the theme's primitives), and component tokens
  (`--bubble-bg`, `--accent`, …) that reference semantics only. Every
  literal colour in `src/` migrates onto a semantic token; the missing roles
  get tokens (`accent`, `accent-soft`, `on-accent`, `border-strong` for input
  boundaries, `overlay`, `shadow`).
- **A curated set of themes**, each with a light and a dark variant:
  **Graphite** (today's look, default), **Violet**, **Amber**, **Teal**,
  **High Contrast**. A theme = its two ramps in OKLCH (hue held across the
  ramp; every step has a role), generated from a registry — one source of
  truth — and **measured**: a unit test asserts every semantic pair in every
  theme × scheme meets WCAG AA (text 4.5:1, UI boundaries 3:1; High Contrast
  7:1), so no theme can ship unmeasured.
- **Settings → Appearance**: theme cards (name + swatches of the roles the
  theme colours: background, sidebar, surface, accent, text) in an APG radio
  group (arrows, Home/End, `aria-checked`), applied instantly as a preview;
  a scheme control — **System / Light / Dark** (System follows
  `prefers-color-scheme`, the default) — and the header sun/moon toggle
  kept as the quick light↔dark flip. The PWA `theme-color` follows the scheme.
- **In memory until `ui-preferences`**: the choice lives in an app-owned
  appearance store (`app/appearance.svelte.ts`) and resets on reload, like
  the scheme today; the daemon-owned preference (`~/.zbot/config/ui.yaml`,
  `GET/PUT /api/ui/preferences`, contract-first) is the next change and
  persists `{ layout, appearance: { theme, scheme } }` — no browser storage
  (desktop-shell: "reloading … no localStorage, sessionStorage, IndexedDB,
  or cookies"; the constitution: all persistent state under `~/.zbot`).
- **Out of scope — their own changes**: persistence (`ui-preferences`),
  user-defined themes (arbitrary hue pickers), per-section theming, fonts
  and typography, the Wails chrome (`desktop/`).

## Capabilities

### Modified Capabilities
- `desktop-shell`: theme selection from Settings (every surface follows; the
  picker is keyboard-operable; contrast measured per theme) beside the
  existing light/dark control, and the scheme's System option.

## Impact

Frontend only: `shared/styles/` (tokens, the theme registry + palette
generator, the migration of 180 literals), `app/` (the appearance store,
App's scheme effect, the header toggle), `features/settings/` (Appearance
section), every component that carries a literal (Chat, WorkSteps,
DelegationSlideout, ContextPanel, Sidebar, Schedules, Settings sections,
Modal), `index.html` (theme-color), tests (contrast unit tests per theme ×
scheme; axe per theme × scheme on the shell + Settings; the picker's
keyboard contract; the existing "Switch to light/dark theme" names kept).
No contract change. Final gate: zbot-reviewer (sol + terra), `task verify`,
archive.
