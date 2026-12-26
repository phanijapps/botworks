# Design

## Context

- `agent-jk/ui`: Vite 6.4.6, `@sveltejs/vite-plugin-svelte` 5.1.1, Svelte
  5.58.0, TypeScript 5.7.3, `@tailwindcss/vite` 4.3.5, pnpm 9.15.9
  (`packageManager`), Node 24.19. `vite.config.ts` is two plugins, a
  strict port (9245 / `WAILS_VITE_PORT`) and a dev proxy — nothing
  Rollup- or esbuild-specific. `svelte.config.js` is `vitePreprocess()`.
- The tasks around it: `build:ui` (`pnpm install --frozen-lockfile` when
  `node_modules` is absent, then `pnpm build`), `check:frontend`
  (`pnpm check` + `pnpm build`), `test:frontend` (`node --test
  tests/unit/*.test.ts` then `playwright test`, whose `webServer` is
  `pnpm dev`), `dev`. No CI: `task verify` is the oracle, on this
  machine.
- Measured (proposal.md — Why): build 9.9 s → 5.7 s wall; JS 494 → 476
  kB; suite 269/269 on the Vite 8 dev server; the production bundle boots
  in WebKitGTK. Registry: Vite 8.4.1 current; plugin 7.3.3 (`vite ^8`,
  `svelte ^5.46.4`); Tailwind's plugin accepts `^8`; svelte-check accepts
  TypeScript `^5 || ^6` only.
- Rule 4.3 (a wall-clock budget for the backend suite) was retired with
  the donor, and today showed why it stays retired: the same Playwright
  suite took 3.0 and 4.3 minutes on the same commit, by machine load.
- The suite's shared fixture (`tests/helpers.ts`) already gives every
  spec a hermetic preferences daemon; 16 moved the six bypassing specs
  onto it, so one place sees every page.

## Goals / Non-Goals

**Goals:**
- The production bundle built by Rust (Rolldown, Oxc, Lightning CSS) and
  proven in both engines, with nothing from the JS pipeline left in the
  tree.
- The speed this change is for cannot silently regress, nor can the
  bundle grow — where that can be measured without noise.
- The suite owns its page errors: zero, enforced by the suite.
- The two test-time patterns Vite 8 made visible are gone, not muted.

**Non-Goals:**
- Bun as package manager or runtime (measured; proposal.md).
- TypeScript 6 or 7, Svelte 6, Tailwind 5, Playwright bumps.
- Any app feature, any Go, any contract.
- A wall-clock gate inside `task verify`.

## Decisions

### D1. 6 → 8 in one step, not through `rolldown-vite`

Vite's guide offers `rolldown-vite` (Vite 7 + Rolldown) as an
intermediate. It exists for apps that need to separate the bundler change
from the v8 changes; neither list names a construct this app uses
(measured: no `rollupOptions`, `esbuild.*`, Sass, `import.meta.glob`,
object `define`, decorators, own CJS), and the spike did the full jump
with a clean build log and 269/269. The intermediate would add a version
to review without removing a risk we have.

### D2. The versions, and the three that stay

`vite ^8.4.1`, `@sveltejs/vite-plugin-svelte ^7.3.3`, `svelte ^5.60.2`
(the plugin's floor is 5.46.4; we take the current 5.x). **TypeScript
stays ~5.7**: svelte-check's peer range is `^5 || ^6`, and the compiler
behind `pnpm check` is svelte-check's, not Vite's — Oxc strips types for
the bundle and never type-checks. Bumping to 6 is a separate, unforced
change; 7 (npm-latest) is unsupported. **`@tailwindcss/vite` stays** at
4.3.5 (already `^8`-compatible). **Node stays** 24.19 — Vite 8's floor
is 20.19 / 22.12, the README already asks for 22.12+.

### D3. `vite.config.ts` does not change

The default browser target rises to Chrome 111 / Safari 16.4; the app
runs in Chromium and WebKitGTK 2.52.3, both far above it. The dev proxy,
the strict port and the two plugins are as before. `vite preview` is not
used by any task. The one thing worth knowing: Vite 8 forwards the
browser's unhandled errors to the dev server's terminal — a feature, and
the reason for D5.

### D4. The Rust pipeline is new output; it is proven where it runs

Oxc's minifier and Lightning CSS make different assumptions from esbuild
(Vite's guide links both lists). The production bundle is therefore new
bytes: proven by the full Playwright suite (the dev server), and by the
WebKitGTK parity tests, which load the product's **embedded** bundle —
the production output — in the window's engine (`test:desktop`, in
`task verify`). The spike's boot check of `dist` in WebKitGTK is the
pre-proposal evidence; the parity tests are the standing one.

### D5. Sizes are enforced in `verify`; wall-clock only by an explicit budget task

`scripts/ui-budget.sh` measures `pnpm build` three times (median wall
time) and the bundle (`dist/assets/*.js`, `*.css`). Two faces:
- **Sizes** (deterministic): JS ≤ 480 kB, CSS ≤ 116 kB — enforced in
  `task verify` through `check:frontend`'s build. A regression in the
  minifier or a dependency that grows the bundle fails the oracle.
- **Time** (machine-qualified): median ≤ 7.0 s — enforced by
  `task budget:frontend` alone, to be run on a quiet machine. It is not
  in `task verify`: the same suite varied 3.0–4.3 minutes by load today;
  a wall-clock gate there would fail for reasons that are not the code.
  The threshold sits in the script with its dated reason (main 9.9 s,
  spike 5.7 s, so 7.0 s is 19 % of headroom over the measurement and 29 %
  under today).

### D6. The suite enforces zero unhandled page errors itself

Vite's forwarding is a convenience, not a guard: it is a dev-server log
line nothing parses, and it only exists on Vite 8. The shared fixture
(`tests/helpers.ts`) already sees every page; it now records each test's
`pageerror`s and, after the test, fails it naming the first error. On
`main` that guard fails 23 times (the same 23 Vite 8 prints) — the
guard is right before the fixes are. The plant: a spec that throws in
the page fails with its message.

### D7. The transcript trusts the cursor, and now also enforces it

`refreshTranscript` and the two other sync sites append whatever
`/api/chat/messages?after_seq=N` returns. The daemon's contract is rows
strictly after `N`; a correct server never re-sends, and the app should
not need to check — but a replay or a mock can, and the failure mode is
a duplicated turn (a keyed-each collision). The three sites filter
`seq > cursor` after fetching. A spec plants a mock that re-serves the
same row below the cursor and asserts one turn.

### D8. The fixtures get a harness page instead of a dying app

`context-meter.spec.ts` and `live-narration.spec.ts` load `/` for its
CSS and then set `document.body.innerHTML = ''` while the app's
components are still mounted; the `effect_update_depth_exceeded` is the
app reacting to its DOM being removed. A `tests/fixtures/harness.html`
that imports the app's two global stylesheets (`tokens.css`,
`base.css`) and nothing else gives the fixtures the styles without the
app. Two `mountX` helpers change one line each. The harness removed one
cause; one `effect_update_depth_exceeded` stayed, deterministically in
one meter test — and it was the component's: `ContextMeter`'s pulse
effect did `pulse++` (read and write of its own state) whenever a
reclaim was in progress. One line, now an untracked read; the guard
had found a real bug behind what looked like a harness artifact.

### D9. Bun: measured, not adopted

Bun 1.3.9. Package manager: cold install 8.5 s (pnpm 7.1 s), warm
`--frozen-lockfile` 0.02 s (pnpm ~1.4 s from the store) — a second of
warm time for a second lockfile (`bun.lock`) and a second toolchain in
the README, the tasks and every agent's habits. Runtime: `vite build`
6.8 s under Bun against 5.6 s under Node; svelte-check 10.9 s against
8.2 s — Vite's heavy lifting is native Rust either way, and Bun's
Node-API layer costs. Playwright runs under `bun x`, no faster. Not
adopted in this change; if a warm-install second ever matters, it is a
package-manager-only change with its own proposal.

## Risks / Trade-offs

- [Oxc's minifier or Lightning CSS mis-compiles something the suite does
  not reach] → the parity tests load the real production bundle in the
  window's engine on every `task verify`; the spike's boot check is the
  pre-proposal evidence; `build.minify: 'oxc'` is the only minifier, so
  a suspicion is tested against `esbuild` by hand, not by a config we ship.
- [Consistent CJS interop changes a dependency's default import] → our
  runtime dependencies are ESM with `exports` (measured: a clean build
  log, suite green); `legacy.inconsistentCjsInterop` exists as a dated
  escape hatch and is not used.
- [Rolldown's native binding on a new platform] → the lockfile carries
  the gnu, musl and wasm bindings (`@rolldown/binding-*`,
  `lightningcss-*`), as Tailwind's oxide already did; a platform without
  a binding fails the install loudly, not at runtime.
- [Vite 9 lands] → the version range is `^8`; a major is a proposal like
  this one, with the same spike.
- [A wall-clock budget misleads] → it is enforced only by the explicit
  task, on a quiet machine, with the threshold's reason beside it (D5).
- [The page-error guard hides an error class] → it records `pageerror`
  only (uncaught exceptions); console errors are not page errors and are
  not counted — the guard is exact about what it is.

## Migration Plan

One commit changes `package.json` and the lockfile; `task build:ui`
installs from the lockfile on a fresh clone; no script, task or config
edits are needed for the build itself. Rollback is a revert of that
commit. The harness page, the cursor filter and the page-error guard are
each their own commit with their own test.

## Open Questions

- None that change the specs, the approach or the tasks. Whether to bump
  TypeScript to 6 (svelte-check's other peer) is a separate, unforced
  proposal.
