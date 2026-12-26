# Frontend shell architecture

## Current boundary

The frontend is a pure Svelte 5/TypeScript/Vite SPA with Tailwind available and CSS semantic tokens for its visual foundation. It is a browser-compatible shell (the Wails desktop wrapper is target architecture, not landed) and a live client of the local daemon over `contracts/openapi.yaml` and its generated client: sessions, transcripts, the model catalog, providers, MCP, skills, wards, and the per-session SSE timeline. See `frontend/README.md` for runnable commands.

Research sessions have bookmarkable `/research/<session-id>` paths. The app restores the session on reload or browser history navigation, looking up older sessions outside the sidebar roster when necessary. Unknown IDs show a recovery message. The SPA host must serve its entry document for these paths.

The delegation details drawer displays the latest attributed execution phase, model, elapsed time, deadline budget and completed-call usage from `execution_telemetry` events. The daemon persists each phase snapshot and includes the latest snapshot in session state; the shared stream rebuilds its per-execution view in replay order. Missing usage and budgets remain explicitly unknown or unavailable. Delegation pills show queued calls until a slot becomes available or the call is cancelled.

The task analysis panel shows the root model, selection source and available
reason. Each delegation's details show the same fields for that child; an
unavailable selection reason is left unknown and a rejected assignment is
identified as a fallback rather than presented as the selected model.

The goal plan is a revisioned host-owned snapshot from session state and the same replayable stream. It shows dependencies, acceptance criteria and work lifecycle separately from evidence assessment. A new unplanned run clears the previous plan.

## Design contract

Mode: create. Surface genre: workspace. Supported minimum width: 375 CSS pixels. The primary job is the local agent workspace: navigation, the live transcript, model selection, the composer, and the right context panel (closed initially). Loading and daemon-unreachable states are explicit; so are empty states, disabled integrations, and the remaining preview destinations (Settings → Logging and Advanced are honest previews; every other destination is live).

Aesthetic reference: Open WebUI desktop, commit `0666e59d26a4d056e0bacee41742486badd71cf8`. Its source organization favors focused UI components and feature-specific settings; its README provides concrete installation and operating instructions. We apply those practices within Karta's required `app → features → entities → shared` architecture rather than copying its SvelteKit application, API/auth stores, or legacy reactivity.

Design handoff: no `[design]` section configured in repository or user-profile layout configuration. The explicit operator-supplied Open WebUI reference governs. XD genre routing: skipped (experience-design pack absent). No external handoff artifact was consumed.

Reference-derived visual choices: zero-chroma neutral surfaces (the default **Graphite** theme), system sans typography, compact navigation, rounded 58rem-max composer, and a large rounded settings dialog with 240px section navigation. Independently authored Karta extensions: a resizable 260px left panel (200–480; a 48px ward rail or hidden), a resizable 320px right panel (280–560), each capped so the centre keeps 360px. No Open WebUI source, stylesheet, font, logo, or asset is vendored. Lucide supplies bundled local icons. See the frontend third-party notice.

Colours follow a three-tier token system: primitive OKLCH ramps (one neutral ramp and one accent per theme, plus the shared status ramps) live only in `shared/styles/themes.ts` — the registry that maps roles to primitives per theme × scheme and that a unit test measures (every semantic pair ≥ AA, High Contrast ≥ 7:1 for text; accents ≥ 15° OKLCH hue from the status colours); semantic roles (`--ds-color-*`, `--ds-shadow-*`) are written once per scheme; component tokens (`--accent`, the bubble's background) reference roles only. No literal colour exists outside the three tier-1 files (`tokens.css`, `themes.ts`, `palette.ts` — `tests/unit/no-literal-colours.test.ts`). Shared controls use named classes; feature CSS stays scoped. Geometry is intentionally explicit in the owning component instead of an opaque global utility component. Avoid duplicated theme palettes or unbounded generic stores.

## Responsibilities

- `src/app/App.svelte` owns page composition, the settings overlay, composes `src/app/appearance.svelte.ts` (theme + scheme), and composes `src/app/layout.svelte.ts`: the app-owned layout store (preferred panel modes/widths, the transient drawer, the measured viewport, and the effective widths derived by `layout-rules.ts`). It closes drawers on breakpoint transitions and hands focus to the header toggles when a docked panel collapses under focus. App-level Sidebar and ContextPanel know only their own presentation and callbacks.
- `src/features/chat-stream/Chat.svelte` owns the composer draft and message presentation. Typed sample conversations live in `src/entities/session/`. The entity factory owns in-memory selection and transcript mutations; fixture model choices never initiate discovery.
- `src/features/settings/Settings.svelte` owns section navigation; `Providers.svelte`, `McpServers.svelte`, and `Skills.svelte` are live managed daemon views, while `fixtures.ts` supplies illustrative values for the Logging/Advanced draft sections only. No chat feature imports settings or vice versa.
- `src/shared/ui/Modal.svelte` owns native dialog lifecycle, explicit Tab wrapping, Escape/backdrop dismissal, and focus restoration. Dialog consumers supply their own content.
- `src/shared/api/schema.d.ts` is generated and never manually edited; `src/shared/api/client.ts` is the sole module that calls the daemon (generated types only, no hand-rolled bindings). No platform adapter is needed until a native capability exists; no Wails package is imported.

## Layout and keyboard behavior

One app-owned layout model (`app/layout.svelte.ts`, runes) drives the grid: each panel has a PREFERRED state (left: expanded / rail / hidden with a width in 200–480, default 260; right: docked / closed with a width in 280–560, default 320) written only by user action, and an EFFECTIVE state derived from the measured viewport (`app/layout-rules.ts`, unit-tested on its worked numbers). At 1280px and above both panels dock; at 768–1279px the left docks and the right is a drawer; below 768px both are drawers. Each docked panel's width is its preference capped by what the window can give the centre (floor 360px) after the other panel's effective width; collapsing a panel never grows the other past its preference, and a capped panel returns to its preference once the window allows. A small window never overwrites the desktop preference. The active drawer is one discriminated state, so two modal drawers cannot coexist; crossing a breakpoint closes it. Each docked panel has a separator on its inner edge (`shared/ui/SplitHandle.svelte`: pointer drag, arrow keys ±16 (Shift ±4), Home/End, Enter or double-click to reset, `role=separator` with value/bounds). Shortcuts: ⌘/Ctrl+B toggles the left sidebar (expanded ↔ rail), ⇧⌘/Ctrl+Shift+B hides/shows it, ⌘/Ctrl+J toggles the right panel — exact chords only, never under an open dialog, during composition, on a repeated key, or for an event already handled. When a docked panel collapses or closes while focus is inside it, focus moves to its header toggle.

### The rail peek (rail-peek)

The 48px ward rail peeks: resting the pointer on a ward icon for 400 ms
(hover intent — a pointer sweeping down the rail opens nothing) or pressing
→ on a focused icon opens a non-modal flyout beside the rail with the ward's
sessions — the expanded sidebar's own rows, through ONE snippet
(`Sidebar.svelte` `wardRow`; no native `title` over the flyout) — plus "Open
in sidebar" (an empty ward offers only "Start its warden"). A row activates
that session and the rail stays a rail. The flyout is `app/WardPeek.svelte`
(`role="dialog"`, `aria-labelledby` the ward; the icon carries
`aria-haspopup="dialog"`, never `aria-expanded`); the decisions are a pure
reducer, `app/rail-peek-rules.ts` (`reduce(state, event) → effects`; every
row of design.md's table is a unit test), and `Sidebar.svelte` performs the
effects (two timers, one shared leave-cancel with the tooltip, focus). ONE
transient surface per control: while a peek is open the text tooltip yields
and Escape dismisses both (the tooltip stays dismissed until the pointer
leaves). WCAG 1.4.13: dismissible (Escape, focus returns to the icon when it
was inside), hoverable (icon → flyout crosses a cancelled grace), persistent
(focus inside holds it; focus on the icon alone does not — a hover-opened
peek is hover's; → reopens it). Transient by construction: no store, no
`ui.yaml` write (the Playwright proof reads the page-side PUT stub counters
around a post-toggle baseline), no request to open or close; it closes on
pointer leave, Escape, focus leaving the icon + flyout, activation, or any
layout change; a scroll of the rail list re-anchors it (it follows its
icon, `preventScroll` on its programmatic focus), never closes it; it hangs
from the icon's top unless under 200 px remain below it (the rail's footer
leaves ≈181 px under the lowest icon — those flip up, bottom-anchored). The
flyout is a DOM child of the ward `<li>` (Tab from the icon enters it), so
the rail's label-hiding CSS stops at its edge (`:not(:global(.ward-peek)
.session)`). No motion. `tests/rail-peek.spec.ts` steps time with
`page.clock` (paused) so the intent delay and the grace never race the test;
axe runs un-paused (its `analyze()` uses page timers).

## Themes

`app/appearance.svelte.ts` owns the look: the chosen theme and the scheme preference (System / Light / Dark; System follows `prefers-color-scheme` live) and the effect that writes the registry's colours onto `<html>` before first paint (`tokens.css` carries Graphite as the static fallback, kept equal to the registry by a test). Settings → Appearance (the first section) is an APG radio-group picker — theme cards with live swatches from the registry, arrows/Home/End, instant apply — beside the scheme control and a reset; the header sun/moon flips the shown variant and makes it the explicit choice; the PWA `theme-color` follows. The daemon remembers the choice: `app/preferences.svelte.ts` loads `GET /api/ui/preferences` once at start (a field the user already changed from its default is left alone) and saves the PREFERRED state on change — debounced 400 ms, coalesced, flushed on `pagehide` with `keepalive`; never a measured width, never a browser write; offline, defaults and no saves. The file is `~/.zbot/config/ui.yaml` (atomic, 0600, human-editable; missing or unparseable = no preferences). See `docs/development/ui-preferences.md`. Every theme × variant passes axe on the shell and Settings (`tests/workspace-themes.spec.ts`).

The right panel's state lives above its view: ONE session stream per active research session is owned by the session entity (`entities/session`) and read by both the chat and the panel's Work tab, so closing the panel changes nothing about the connection and reopening loses nothing; the entity also applies the stream's terminal analysis decisions to the session state, ordered by identity then event time — the state response names its terminal event (`SessionState.intent_analysis_event`), so a frame from that execution is the snapshot's own decision (skipped) and every other frame is ordered by its stamp against the newest known decision; the snapshot yields to a decision already applied that is newer than its own event. A decision that lands while another view is open is there when the chat returns; a reconnect's replay — possibly partial — never replaces a newer decision (no request-time grace: the workspace-panels residual is closed); each connection's replay is buffered and published once the frames fall quiet, bounded at two seconds. The tab choice is a global preference and the expanded work-step keys live in the layout store.

Settings closes a drawer before opening, so focus traps never stack. Keyboard Tab/Shift+Tab stay inside the active dialog; Escape and backdrop dismiss it. Focus returns to the invoker; if a drawer invoker has been removed, restore to the stable left-panel toggle. Section navigation uses ordinary buttons and `aria-current`, not a partially implemented ARIA tab pattern. Icon-only controls have accessible names. Focus uses a 2px contrasting outline with 3px offset. Motion is opt-in under `prefers-reduced-motion: no-preference`.

The header and composer model pickers (`shared/ui/ModelPicker.svelte`) read the daemon's model catalog (`GET /api/models`, manual-refresh semantics — no fixture fallback; empty and daemon-down states are explicit). Enter sends unless IME composition is active; Shift+Enter inserts a newline. Blank input cannot submit. Sending streams the reply from the daemon (quick chat) or runs the research pipeline (research sessions, streamed over the session timeline) and reconciles the transcript to persisted truth; composer focus is retained. User text is escaped by Svelte interpolation. A small polite live region announces completion, not the entire transcript.

## Configuration preview truth

Providers is a live, manageable daemon view (see add-openai-compatible-providers and manage-model-providers): it lists providers from both sources with origin badges (`Managed` files under `config/providers/` vs read-only `config.yaml` entries), supports add/edit/rename/delete with immediate effect, stores API keys once in the OS keyring (never under `~/.zbot/`, never echoed), and its Test connection proxies model discovery through the daemon. Offline it shows an explicit daemon-connection state, never fixtures.

MCP and Skills are live managed views (see manage-mcps-and-skills): MCP lists servers with their declared transports (stdio command/args/env and/or HTTP url — both on one entry is valid), creates/edits/renames/deletes managed manifests through the daemon with immediate effect, and its Test connection probes every declared transport server-side (initialize → tools/list, tools capped at 256 with a truncation marker, typed spawn/connect/timeout/protocol failures with recoverable guidance). Skills list registered skills, round-trip the SKILL.md body, rename by moving the directory (bundle travels), and delete with a bundle-naming confirmation. Env values are manifest file content the user authored — they round-trip over the loopback, Host-validated API and never touch the keyring. Per-file load errors for broken hand-edits appear on both lists; daemon-down states are explicit, never fixtures. Legacy broader-named files stay editable in place; renames normalize. Logging and Advanced remain honest previews: illustrative fields, clearly labeled, drafts surviving section changes but discarded on close; no preview claims Save/Apply, connect, install, live-tail, export, restart, config opening, or actual reset. Runtime wiring — MCP tools in agent runs, skill injection — is future engine work on the existing tools seam.

## Data and verification

No localStorage, sessionStorage, IndexedDB, cookies, analytics, or external fonts are used — the daemon remembers the shell's preferences under the user's home. The only HTTP calls are the daemon-contract requests from `shared/api/client.ts` (including the preferences GET/PUT) and the SSE timeline store (`shared/sse/timeline.svelte.ts`, one EventSource per active research session over the dev proxy); mock surfaces make none. The page does not access `~/.zbot/`. Sample data is not a hardcoded production agent/tool registry. No real agent work occurs, so no fabricated eventbus emission is appropriate.

`task check:frontend` checks types/components and builds `frontend/dist`; `task test:frontend` runs deterministic Playwright behavior and axe checks. Both are included in `task verify`, alongside existing Go checks. Visual capture is separate from judgement: `pnpm build && node tests/capture.mjs` in `frontend/` creates images and a capture manifest; observations and known limitations belong in `frontend-shell-evidence.md`.

When the latest failed or partial goal has approved saved work, the session
state offers a synthesis-only retry. The client shows its progress separately;
the returned answer is marked unverified and does not restart research tools.

## Steering recovery

The session timeline folds typed steering events by submission ID across
live updates and replay. Instructions without confirmed dispatch remain
available near the composer, with undelivered and uncertain outcomes kept
distinct. Adding one to a draft does not send it. Drafts stay in memory per
session while the app is open; a delayed steering response cannot redirect a
fallback to another session or overwrite a newer draft.
