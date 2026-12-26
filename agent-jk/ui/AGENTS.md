> 09: this is the product's UI, moved whole from the repo's old top-level
> UI dir. The
> daemon serves it (`daemon/server.MountUI`) when built with
> `-tags embedui` — `task build:agent-jk` builds it first. The generated
> schema (`src/shared/api/schema.d.ts`) regenerates here via `task
> codegen`; `task check:frontend` and `task build:ui` run here.
> `task check:frontend` is part of `task verify`: `svelte-check`, the
> unit suite (`pnpm test:unit` — the guards under `tests/unit/`), the
> build. The Playwright suite is `task test:frontend`, explicit.

# agent-jk/ui — Svelte 5 Constitution

Scope rules for all work in `agent-jk/ui/` (the SPA, served by the product binary and in browsers;
embedded in the Wails v3 shell), on top of the root constitution. Target
stack: Svelte 5 + TypeScript + Vite 8 + Tailwind, zero SSR. Vite 8 builds
on its Rust pipeline — Rolldown (bundling), Oxc (transforms, minification),
Lightning CSS (styles); esbuild and Rollup are not in the tree
(`tests/unit/toolchain.test.ts` keeps it that way).

## Svelte 5 Runes Only

Use `$state`, `$derived`, `$effect`, `$props`. **Never** legacy Svelte 4
reactive syntax (`$:` statements, `export let`). The SSE Timeline Tree store
in particular must be runes-based so 100+ tokens/sec streams render without
jank.

## FSD Import Rules

Layer direction, strictly one way:

```
app → features → entities → shared
```

- No cross-feature imports.
- Layers only import downward: `app` may import `features`; `shared` imports
  nothing above it.
- Colours are a three-tier token system. Primitives (OKLCH ramps) live ONLY
  in `shared/styles/themes.ts` — the registry; a unit test measures every
  theme × scheme against WCAG AA (High Contrast 7:1) and `tokens.css` is
  the static Graphite fallback kept equal to it. Components reference
  semantic roles (`--ds-color-*`) or component tokens that reference
  roles; never primitives, never literals
  (`tests/unit/no-literal-colours.test.ts` fails the suite on one). A new
  colour is a new ROLE in the registry, not a value in a component.
- The look is app-owned: `app/appearance.svelte.ts` (theme + scheme) writes
  the registry onto `<html>`; Settings → Appearance is a feature that
  receives the store's fields as props (features never import app).
- The shell layout is app-owned: `app/layout.svelte.ts` (the runes store —
  preferred panel modes/widths, the transient drawer, the measured viewport)
  derives every effective width through `app/layout-rules.ts` (pure TS,
  unit-tested by `pnpm test:unit`). Measure the viewport, never write a
  measured width back into a preference; `shared/ui/SplitHandle.svelte`
  knows nothing about the store (props + callbacks).
- The compact rail contains the primary destinations and one hoverable tooltip.
- Feature folders: `chat-stream`, `timeline-tree`, `config-editor`,
  `settings`, `agents`, `memory` (the Memory view: Records and Connections
  are READ-ONLY by construction — they issue only the browse endpoints' GETs;
  its one pane that acts is Flagged, which deletes and keeps through guarded
  routes behind the shared confirm card; its search debounces and ABORTS the previous request,
  and every async pane drops an answer that is not the latest —
  `memory-rules.ts` holds the pure derivations, unit-tested). Its
  relationship inspector (`RelationshipInspector.svelte`) is fed by the
  chips on the Graph pane's neighbour rows (`aria-pressed`; → on a row
  reaches its chips, Enter opens, ← / Escape returns); the registry link
  and "Open session" go through APP callbacks — never a cross-feature
  import; announcements use a short status element, not a live body. Entities: `session`, `agent`, `memory-fact`, `timeline-event`.

## The shell is one control per job (43)

Each panel has exactly ONE toggle (the navigation rail for the docked left panel, the header when it is hidden or on a narrow screen, and the header for the right panel; `⌘B` / `⌘J`) and ONE resize
path (the `SplitHandle` separator — pointer drag AND keyboard, so no resize
menu). A close button appears only inside a narrow-screen drawer, where the
header toggle is off-screen. Nothing else may add a second way to do either:
the docked navigation toggle replaces its header counterpart; both resize menus were removed as duplicates. The confirm card (`<dialog class="confirm-card">`) and the
button system (`.studio-btn` / Settings' `.primary` `.secondary` `.danger`)
are ONE rule set each in `base.css` — never copy them into a component.
The `.primary` `.secondary` `.danger` aliases are styled ONLY inside
`.settings-content`: a pane anywhere else that uses them renders bare
text (the Memory view's Flagged pane did). Outside Settings use
`.studio-btn`, with `.primary` or `.danger`; a destructive action asks
through the confirm card.

## Agent definitions and `$<agent>` (43)

An agent is a YAML file (`~/.zbot/agents/<name>.yaml`, managed by
`42-agent-management`); `entities/agent/agents.svelte.ts` is the one roster
store (features never import each other — the App passes the store down).
`features/knowledge` is the knowledge map (knowledge-graph D): a standalone
window the desktop opens beside Pin / Contract — `graph/ForceMap.svelte` (the
d3-force + SVG renderer), `graph/GraphWindow.svelte` (inspector, legend,
search, filters, export) and the pure rules beside them (`graph-layout`,
`graph-style`, `graph-inspector`), all over the generated client. It is a
view: the operator's corrections (retype, forget) are API-only today.
`features/agents` is the hub at `/agents` (list + `load_errors`, Create,
Configure, Delete over the generated client). The hub and launch
choices show ward agents. Companions are available for delegation, with their
work shown in the parent conversation. An old companion chat remains readable
under Other chats. Each ward agent row expands its existing chats. **New chat**
opens the agent chooser. Selecting one or using the hub's **Chat** button starts a dedicated chat whose
`Chat` instance receives `activeAgent` and dispatches every send under
`$<name>`. The composer's `$` picker is an ARIA combobox ON the textarea
(`role="combobox"` only while open — so the field is a `textbox` otherwise,
and tests locate it by `#composer-input`, never by role); `dollar-autocomplete.ts`
holds the pure matching. The pinned model (`agent.model`) wins over the header
picker's startup default unless the person actively chose a model in this
agent chat (`ModelPicker`'s `onchoose`, tracked by the App as
`modelOverrideFor`). The session API stores the chosen agent on new agent chats. The sidebar and reopened chat read that session field. Older sessions without that field stay unassigned. The UI surfaces conversations by agent or under Other chats. Existing ward bindings are carried through agent updates.

## Motion (43)

The working dot, live-narration dot, and indeterminate context meter are
static. The composer ray may repeat during the visible conversation's active
run. In line with [WCAG 2.2.2](https://www.w3.org/WAI/WCAG22/Understanding/pause-stop-hide.html),
the composer provides a keyboard-accessible pause and resume control. End the
motion with the run and use a static outline in Reduced Motion and High
Contrast. Disable entry transitions under `prefers-reduced-motion`.

## API Client Rule

All daemon access goes through the generated client in `src/shared/api/`
(regenerated from `contracts/openapi.yaml` via `task codegen`) and the
centralized SSE Timeline Tree store. No hand-rolled `fetch` calls to the
daemon, no per-feature API clients.

Settings → Providers shows the model-metadata snapshot's provenance
(the **Model metadata** block): counts, fetch date and origin, a stale
marker after 30 days measured from the last check, and **Refresh
 catalog** — present only when the daemon reports `refresh_enabled`, and
the one action that fetches; opening the section never does. Each model
a connection test lists carries its effective window and its source
(`reported by Ollama`, `your model_limits.yaml`, `models.dev`, `limits
table`, `the smallest the catalog publishes — pin it in
model_limits.yaml`, `128k fallback`). The hand-rolled `ModelCatalog`
type and raw `fetch("/api/models")` that used to live in `client.ts`
(its comment said "32k fallback") are gone: `getModelCatalog()` returns
the generated `ModelCatalog`, status included.

## Wails Integration Rule

- `agent-jk/ui/` runs identically in a browser (`task dev`) and inside the Wails
  WebView (`task build:desktop`).
- Keep every `@wailsio/runtime` call behind `src/shared/platform/`; nothing
  outside that adapter may import Wails APIs.
- `vite.config.ts` uses `server.port = Number(process.env.WAILS_VITE_PORT) ||
  9245` with `strictPort: true`; static output lands in `agent-jk/ui/dist/` — which the product binary embeds (`-tags embedui`, 09) and serves from `/` after the API routes.

- Delegation on the wire comes in three shapes — the legacy dispatch
  tool `delegate_agent` (agent in the args), the retired ADK spine's
  per-agent tools `delegate_<agent>` (agent in the name, `task` the only
  argument), and the one engine's verbs (40a): the model calls ONE tool
  (`bash`) and a delegation is a bash call whose command is
  `karta delegate run --agent NAME -- TASK`; `delegate wait/status/cancel`
  act on the started child. `features/chat-stream/delegation.ts` names a
  bash call by its verb (`normalizeDelegation`), tells the call that
  STARTS a delegation (`isDelegationLaunch`) from the verbs that act on
  one (`isDelegationTool`), and reads the agent (`delegationTarget`; ""
  for an acting verb). Never key a surface on the literal name. The
  seam's `delegate_run` result is only the launch's acknowledgement: the
  child's id binds the group to its execution, and the report is the
  child's answer (`delegationGroups`). `DELEGATE_COMMAND` names all five
  verbs (`run`, `wait`, `status`, `cancel`, `read`). In `buildSteps` a
  launch registers the child id its result names, and a child's steps
  bind to that launch by id BEFORE any agent-name match (40c: two
  children of one agent nest under their own launches whatever the order
  of their rows); the legacy adjacency rule ("an unattributed row after
  an open delegation is its child") applies only to rows with NO
  attribution — the one engine's root rows carry their execution id and
  stay at the top level. An id match is recorded like any other binding
  and every launch that owns a child by id is claimed, so the name
  fallback never takes it. The slideout's groups live in
  `delegation-groups.ts` (`delegationGroups`: a child's row joins the
  launch that names its execution before any open launch to its agent). The engine offers no tool for an agent whose name
  is not verbatim-safe (characters outside [A-Za-z0-9_-]), is literally
  `agent`, or collides with another — so a per-agent suffix is always the
  registry name verbatim (the skipped ones stay reachable as
  `delegate_agent {agent}`). `tests/delegation-tools.spec.ts` pins the
  per-agent shape (pills, slideout, Work nesting and turn boundary,
  Context roster); `run-legibility.spec.ts` keeps the legacy shape.

- `pnpm test` runs the unit tests first (`node --test tests/unit/*.test.ts` —
  plain TS under Node's type stripping: erasable syntax only, no parameter
  properties/enums) and then Playwright (`playwright.config.ts` ignores
  `tests/unit/`).
- **The page-error guard** (17): the shared fixture (`tests/helpers.ts`)
  records every uncaught exception every page of a test raises and
  `afterEach` fails the test naming the first — whatever its own
  assertions said. A passing suite means zero unhandled page errors. It
  is the suite's own check, not the dev server's: Vite 8 forwards browser
  errors to its terminal (Vite 6 did not), and that log line still shows
  the browser's `ResizeObserver loop completed with undelivered
  notifications` notice — a notice with no Error object, not an exception,
  which the guard rightly does not count. Console errors are not counted
  either. Every spec imports `test` from `./helpers` — a spec that
  imports it from `@playwright/test` skips this guard AND the hermetic
  preferences daemon below.
- **Bundle size** (17): `task check:frontend` reports JS and CSS sizes and
  warns above the reference values during the UI refresh. Use
  `scripts/ui-budget.sh sizes --strict` to enforce the limits explicitly.
  `task budget:frontend` builds
  three times and fails when the median wall time exceeds 7.0 s on a
  quiet machine (`scripts/ui-budget.sh time`) — wall-clock is NOT a verify
  gate (the same suite took 3.0 and 4.3 minutes on one commit by load).
  Each threshold in the script carries its date and measurements; lower
  one only with a dated reason. The `B_UI_*` variables exist for plants.
- `tests/_live/workspace-shots.mjs` screenshots the shell (rail, resized
  layout, drawers) against the dev server with route mocks — the
  workspace-panels evidence; no run is started.
- `tests/_live/karta-live.mjs` is NOT an e2e spec (Playwright ignores the
  name): it drives the REAL UI against the live daemon (New chat → a
  goal → the run to completion), records every SSE frame the page sees,
  reads the transcript and session state back, and writes a report +
  screenshots to /tmp. `GOAL="…" node tests/_live/karta-live.mjs` from
  the UI's measurement runs (engine-adk-spine 2.5) use
  it; it costs real tokens on the configured default model.
  `tests/_live/karta-shots.mjs` screenshots an existing research session
  (thread + Work tab, slideout, Context tab, Settings → Agents) — the
  signoff evidence; no run is started.

**The analyst's surface left (38c).** The Task Analysis chip, popover sections, the context panel's analysis trail and "skills in use", and the session entity's decision ordering are gone with the contract's `analysis_*` kinds and `IntentAnalysisPayload`. The chip reads **Run details**: the run's model and selection source, the original research purpose (goal + availability), the goal plan and provisional progress. `shared/ui/format.ts` holds `fmtTokens` (the former `entities/timeline-event/analysisText.ts`). A run's first step frame re-reads the state once, so the details are there mid-run.

## Workspace operations

The app-owned command palette and prioritized chat index use the shared roster and generated APIs. Pins and the Outputs tab use daemon-owned layout preferences. Draft text uses revisioned daemon conversation storage; user edits are never persisted in browser storage. The Outputs panel consumes saved message surfaces and attachment references, while generated result preview/export reuses the shared result renderer. Queued steering actions use the durable receipt and exact run cancellation contract.
