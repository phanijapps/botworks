# Proposal

## Why

The UI builds on Vite 6 with esbuild and Rollup. Vite 8 builds with
**Rolldown, Oxc and Lightning CSS** — Rust — and the difference is
measured, not asserted. On this machine, `main` @ `8958972`, three runs
each, and a throwaway copy of the UI with only the versions changed:

| | Vite 6.4.6 (today) | Vite 8.4.1 (spike) | |
|---|---|---|---|
| `pnpm build`, wall | 9.5 – 10.1 s | 5.5 – 5.9 s | **−42 %** |
| Vite's own build time | 8.4 – 9.1 s | 4.5 – 4.8 s | −46 % |
| production JS | 494.45 kB (gzip 159.8) | 475.75 kB (gzip 148.7) | −3.8 % |
| production CSS | 115.45 kB | 115.28 kB | — |
| dependency tree | esbuild + rollup | `rolldown@1.3.4` + `lightningcss@1.33.0`, **no esbuild, no rollup** (the lockfile later resolved Vite 8.4.2 / rolldown 1.4.0 — a patch published after the spike) | |

The spike is not a guess about compatibility: with the versions changed,
`pnpm check` passes unchanged (8.2 s — svelte-check does not use Vite),
`vite build` logs no deprecation or interop warning, the **full Playwright
suite passes 269/269** on the Vite 8 dev server, and the production
bundle — Oxc-minified JS, Lightning-CSS output — **boots in WebKitGTK**
(the window's engine: shell rendered, 909 rules applied, script
executed).

What the registry says (2026-12-07): Vite **8.4.1** is current (8.0.0
shipped 2026-03-12; no 9). `@sveltejs/vite-plugin-svelte` **7.3.3** is
the plugin for Vite 8 (`vite ^8.0.0`, `svelte ^5.46.4`). Svelte is still
**5.x** (5.60.2; we run 5.58.0) — "Svelte needs updates" means the
*plugin*, not the framework. `@tailwindcss/vite@4.3.5` already accepts
`^8`. `svelte-check` accepts TypeScript `^5 || ^6` — not 7 — so the
npm-latest TypeScript 7.0.2 is out. Node 24.19 satisfies Vite 8's floor
(`^20.19.0 || >=22.12.0`).

Neither migration list (6 → 7, 7 → 8) names a construct this app uses:
no `rollupOptions`, no `esbuild.*` options, no Sass, no `import.meta.glob`,
no object-form `define`, no decorators, no CJS of its own. The default
browser target rises to Chrome 111 / Safari 16.4 — far below both engines
the app runs in.

**Bun — measured, a bonus that does not pay.** Bun 1.3.9 as the package
manager: cold install 8.5 s against pnpm's 7.1 s, warm `--frozen-lockfile`
0.02 s against ~1.4 s — at the price of a second lockfile and a second
toolchain to document. As the runtime it is **slower**: Vite's work is
native Rust either way, and Bun's Node shim costs — `vite build` 6.8 s
against 5.6 s on Node, svelte-check 10.9 s against 8.2 s. Not adopted;
the numbers stay in design.md so the decision can be revisited.

**What the upgrade makes visible.** Vite 8 forwards the browser's
unhandled errors to the dev server's terminal; Vite 6 did not. The first
spike run of the suite printed 23 — and `main` produces the **same 23**
when Playwright is made to listen: a keyed-each duplicate (22) and an
effect-update-depth error (1). Both are test-time, neither is the
upgrade's, and after the upgrade they are in every verify log:

- `each_key_duplicate`: the transcript keys turns by the user row's id
  (`Chat.svelte:245`) and appends whatever a message sync returns,
  trusting the daemon's `after_seq` contract; many specs' mocks re-serve
  the same rows below the cursor, so a turn appears twice.
- `effect_update_depth_exceeded`: the context-meter and live-narration
  fixtures load the whole app for its CSS and then wipe `document.body`
  under the still-running components.

A visible defect is fixed or explained — so this change also makes the
suite enforce its own page-error count (independent of Vite's
forwarding), hardens the transcript against rows at or below its cursor,
and gives the fixtures a harness page instead of a dying app.

## What Changes

- **Vite ^8.4.1, `@sveltejs/vite-plugin-svelte` ^7.3.3, Svelte ^5.60.2**;
  the lockfile gains Rolldown's and Lightning CSS's native bindings and
  loses esbuild and Rollup. `vite.config.ts` is unchanged. TypeScript
  stays 5.7, Tailwind's plugin unchanged, pnpm 9.15.9 stays the package
  manager.
- **A toolchain guard**: a unit test asserts the lockfile carries
  `rolldown` and `lightningcss` and no `esbuild` or `rollup` package — a
  stray dependency cannot bring the JS pipeline back unnoticed.
- **Budgets, machine-qualified, in `task verify`**: the production build's
  median wall time (3 runs) ≤ 7.0 s (today's 9.9 s, the spike's 5.7 s) and
  the bundle's size (JS ≤ 480 kB, CSS ≤ 116 kB) — the speed this change is
  for cannot silently regress.
- **The suite fails on any unhandled page error**: the shared Playwright
  fixture records each test's page errors and fails the test naming the
  first — the guard does not depend on the dev server's forwarding.
- **The transcript ignores rows at or below its cursor** at its three sync
  sites — the daemon's contract says it never sends them; a replay or a
  misbehaving mock cannot duplicate a turn.
- **The two fixture specs mount on a harness page** (the app's two global
  stylesheets, no app) instead of wiping a live app's DOM.
- **A real one-line component bug the guard then found**: `ContextMeter`'s
  pulse effect read and wrote its own state whenever a reclaim was in
  progress, so every live reclaim re-ran the effect until Svelte stopped
  it. The read is untracked now.
- Records: `agent-jk/ui/AGENTS.md` (the toolchain, the guard, the
  budgets), `README.md` prerequisites (Vite 8), `dev-workspace` spec.

**Not changed:** the CLI, the daemon, the contract, the Wails integration
(`server.port`, `strictPort`), the dev proxy, Playwright (1.65), the unit
tests (`node --test`). Bun is not adopted.

## Capabilities

### New Capabilities
- `ui-toolchain`: what the UI's build runs on (Vite's Rust toolchain,
  nothing else), what it costs (time and size budgets), and that the
  suite enforces zero unhandled page errors.

### Modified Capabilities
- `dev-workspace`: the frontend build runs on that toolchain, `task
  verify` includes the frontend budgets, and the interaction tests fail
  on any unhandled page error.

## Impact

`agent-jk/ui/package.json` + `pnpm-lock.yaml` (versions, native optional
dependencies); `agent-jk/ui/tests/helpers.ts` (the page-error guard);
`agent-jk/ui/src/entities/session/session.svelte.ts` (the cursor filter);
`agent-jk/ui/tests/{context-meter,live-narration}.spec.ts` + a
`tests/fixtures/harness.html`; `agent-jk/ui/src/features/chat-stream/ContextMeter.svelte`
(the pulse effect); a new `scripts/ui-budget.sh` behind
`task budget:frontend`, in `task verify`; `agent-jk/ui/AGENTS.md`,
`README.md`, `openspec/specs/{ui-toolchain,dev-workspace}`. No Go, no
contract.
