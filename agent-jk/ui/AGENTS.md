> 09: this is the product's UI, moved whole from the repo's old top-level
> UI dir. The
> daemon serves it (`daemon/server.MountUI`) when built with
> `-tags embedui` — `task build:agent-jk` builds it first. The generated
> schema (`src/shared/api/schema.d.ts`) regenerates here via `task
> codegen`; `task check:frontend` and `task build:ui` run here.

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

- No cross-feature imports (`features/chat-stream` never imports
  `features/wards`).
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
- Rail surfaces are transient and ONE at a time (`app/rail-peek-rules.ts`,
  the reducer behind the ward peek + the tooltip): a hover with focusable
  content is a dialog popup (`app/WardPeek.svelte`), never a tooltip; its
  decisions live in the reducer with a unit test per table row, the
  component only performs effects. The flyout is a DOM child of the ward
  `<li>` for Tab order, so rail CSS that hides labels must stop at its edge.
  Playwright steps time with `page.clock` (paused) where a delay matters —
  but axe's `analyze()` needs real timers.
- Feature folders: `chat-stream`, `timeline-tree`, `wards`, `config-editor`,
  `settings`, `memory` (the Memory view — READ-ONLY by construction: it
  issues only the browse endpoints' GETs and offers no edit, delete or
  decide affordance; its search debounces and ABORTS the previous request,
  and every async pane drops an answer that is not the latest —
  `memory-rules.ts` holds the pure derivations, unit-tested). Its
  relationship inspector (`RelationshipInspector.svelte`) is fed by the
  chips on the Graph pane's neighbour rows (`aria-pressed`; → on a row
  reaches its chips, Enter opens, ← / Escape returns); the registry link
  and "Open session" go through APP callbacks — never a cross-feature
  import; announcements use a short status element, not a live body. Entities: `session`, `agent`, `memory-fact`, `timeline-event`.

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

- Delegation tools on the wire come in two shapes — the legacy dispatch
  tool `delegate_agent` (agent in the args) and the ADK spine's per-agent
  tools `delegate_<agent>` (agent in the name, `task` the only argument;
  engine-adk-spine D1). Never key a surface on the literal name: use
  `features/chat-stream/delegation.ts` (`isDelegationTool`,
  `delegationTarget`). The engine offers no tool for an agent whose name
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
- **Budgets** (17): `task check:frontend` checks the built bundle's size
  after the build (JS ≤ 480 kB, CSS ≤ 116 kB — `scripts/ui-budget.sh
  sizes`), so `task verify` enforces it; `task budget:frontend` builds
  three times and fails when the median wall time exceeds 7.0 s on a
  quiet machine (`scripts/ui-budget.sh time`) — wall-clock is NOT a verify
  gate (the same suite took 3.0 and 4.3 minutes on one commit by load).
  Each threshold in the script carries its date and measurements; lower
  one only with a dated reason. The `B_UI_*` variables exist for plants.
- `tests/_live/workspace-shots.mjs` screenshots the shell (rail, resized
  layout, drawers) against the dev server with route mocks — the
  workspace-panels evidence; no run is started.
- `tests/_live/karta-live.mjs` is NOT an e2e spec (Playwright ignores the
  name): it drives the REAL UI against the live daemon (New Research → a
  goal → the run to completion), records every SSE frame the page sees,
  reads the transcript and session state back, and writes a report +
  screenshots to /tmp. `GOAL="…" node tests/_live/karta-live.mjs` from
  the UI's measurement runs (engine-adk-spine 2.5) use
  it; it costs real tokens on the configured default model.
  `tests/_live/karta-shots.mjs` screenshots an existing research session
  (thread + Work tab, slideout, Context tab, Settings → Agents) — the
  signoff evidence; no run is started.
