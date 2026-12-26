# Proposal

## Why

The workspace now has two app-owned preference stores — the layout
(`app/layout.svelte.ts`: the left sidebar's mode/width/last-shown, the right
panel's mode/width/tab) and the appearance (`app/appearance.svelte.ts`:
theme, scheme) — and both reset on reload. The desktop specs forbid the
shell from persisting anything in the browser (desktop-shell "Offline
preview": no localStorage, sessionStorage, IndexedDB or cookies) and the
constitution puts all persistent state under `~/.zbot`. A desktop app
people live in must remember its panels and its look; the daemon already
owns exactly this kind of file (`~/.zbot/config/distillation.json`,
`intent-analysis.json`: GET/PUT handlers, read fresh, written atomically —
`distillation_handlers.go`). This change gives the layout and the
appearance the same treatment, contract-first.

## What Changes

- **Contract** (`contracts/openapi.yaml`, `CONTRACT_CHANGE=1`): `GET
  /api/ui/preferences` and `PUT /api/ui/preferences` over a new
  `UiPreferences` schema — `layout { left_mode, left_width, left_last_shown,
  right_mode, right_width, right_tab }` and `appearance { theme, scheme }`,
  every field optional (absent = default), enumerated where the shell
  enumerates (modes, scheme, tab), bounded where it clamps (widths),
  `theme` a validated slug (the shell's registry decides which slugs
  exist). 400 on an out-of-range body.
- **Daemon**: `~/.zbot/config/ui.yaml` (human-readable, atomic write,
  0600), read fresh on each GET like the other settings; a missing or
  unparseable file is "no preferences" (defaults), never an error — the
  shell must still start with a broken file. Handler in `internal/server`
  (generated glue), the file logic in a small `internal/uiprefs` package
  with its own tests (temp home).
- **Shell**: both stores load the preferences once the daemon answers and
  save the PREFERRED state on user action (debounced, coalesced; a
  `pagehide` flush); the measured viewport never reaches the file (the
  workspace-panels rule). Offline, the shell runs on defaults exactly as
  today and saves nothing — no error surface for a missing daemon on this
  path (it is a preference, not data). A theme the registry does not know
  falls back to the default.
- **Decision-identity fold-in (D-P5, recommended)**: the same contract pass
  adds `SessionState.intent_analysis_event { id, execution_id, timestamp }`
  so the shell orders analysis decisions by identity — closing the
  workspace-panels residual (its signoff §6) and removing the 500 ms grace.
- **Docs/specs**: the desktop-shell offline scenario re-worded ("the SHELL
  writes no browser storage; the daemon may remember preferences under
  `~/.zbot`"), the theme-preview scenario likewise; product-context and
  frontend-shell updated.
- **Out of scope**: per-ward or per-session layouts, importing/exporting
  preferences, sync between machines, the Wails chrome.

## Capabilities

### Modified Capabilities
- `desktop-shell`: the daemon remembers the layout and the appearance
  (reload restores them when the daemon is up; offline keeps defaults and
  writes no browser storage); the offline and theme-preview scenarios
  re-worded accordingly.

## Impact

Contract + codegen (`apigen` Go types, the TS client), `backend/internal/
{server,uiprefs}` (+ their AGENTS.md), `frontend/src/app/{layout,appearance}.svelte.ts`
(load/save), `shared/api/client.ts` (two generated-typed calls), docs,
tests (handler tests over a temp home; e2e: reload restores when the
daemon answers, defaults when it does not, a PUT per user action with the
measured width never sent). `CONTRACT_CHANGE=1`; final gate: zbot-reviewer
(terra on the contract/daemon, sol on the shell), `task verify`, archive.
