# Acceptance — 17-vite-8-rolldown

Exactly five, each a command. Each FAILED on `main` before implementation
(recorded below); each must pass on the branch; the one-shot must print
`ALL ACS MET`. No daemon, no provider and no network is touched by any of
them.

- [ ] **AC1 — The Rust toolchain, whole.** The versions are declared; a
  clean frozen install works; the toolchain guard passes.

```bash
grep -q '"vite": "\^8' agent-jk/ui/package.json && grep -q '"@sveltejs/vite-plugin-svelte": "\^7' agent-jk/ui/package.json && grep -q '"svelte": "\^5.60' agent-jk/ui/package.json \
&& ( cd agent-jk/ui && node --test tests/unit/toolchain.test.ts >/tmp/ac17-1.log 2>&1 ) \
&& grep -q '^ℹ pass [1-9]' /tmp/ac17-1.log && grep -q '^ℹ fail 0' /tmp/ac17-1.log && echo "AC1 MET"
```

- [ ] **AC2 — Budgets: sizes in verification, time by the explicit task.**
  `task check:frontend` checks the bundle's size; `task budget:frontend`
  enforces the build time on a quiet machine.

```bash
( export PATH="$HOME/go/bin:$PATH"; task check:frontend >/tmp/ac17-2a.log 2>&1 && grep -q '^bundle: OK' /tmp/ac17-2a.log ) \
&& ( export PATH="$HOME/go/bin:$PATH"; task budget:frontend >/tmp/ac17-2b.log 2>&1 && grep -q '^budget: OK' /tmp/ac17-2b.log ) && echo "AC2 MET"
```

- [ ] **AC3 — The suite owns its page errors.** The guard is in the shared
  fixture; the whole suite passes with it on — zero unhandled page errors.

```bash
grep -q 'pageerror' agent-jk/ui/tests/helpers.ts \
&& ( cd agent-jk/ui && CI=1 pnpm exec playwright test >/tmp/ac17-3.log 2>&1 ) \
&& grep -qE '^\s+[0-9]+ passed' /tmp/ac17-3.log && ! grep -qE '^\s+[0-9]+ (failed|flaky)' /tmp/ac17-3.log && echo "AC3 MET"
```

- [ ] **AC4 — The two visible patterns are gone.** The transcript enforces
  its cursor (spec), and the fixtures mount on a harness page.

```bash
( cd agent-jk/ui && CI=1 pnpm exec playwright test tests/transcript-cursor.spec.ts tests/context-meter.spec.ts tests/live-narration.spec.ts >/tmp/ac17-4.log 2>&1 && grep -qE '^\s+[0-9]+ passed' /tmp/ac17-4.log && ! grep -qE '^\s+[0-9]+ (failed|flaky)' /tmp/ac17-4.log ) \
&& [ -f agent-jk/ui/tests/fixtures/harness.html ] \
&& ! grep -q "document.body.innerHTML = ''" agent-jk/ui/tests/context-meter.spec.ts agent-jk/ui/tests/live-narration.spec.ts \
&& grep -q 'afterCursor(page.messages' agent-jk/ui/src/entities/session/session.svelte.ts && echo "AC4 MET"
```

- [ ] **AC5 — The record.** The package doc names the toolchain and the
  guard; the README says Vite 8; specs validate; `task verify` is green
  with the WebKitGTK parity tests on the Vite 8 bundle.

```bash
grep -q 'Rolldown' agent-jk/ui/AGENTS.md && grep -q 'page error' agent-jk/ui/AGENTS.md && grep -q 'budget:frontend' agent-jk/ui/AGENTS.md && grep -q 'Vite 8' README.md \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate 17-vite-8-rolldown 2>&1 | grep -q 'is valid' ) \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate --all 2>&1 | grep -q ' 0 failed' ) \
&& ( export PATH="$HOME/go/bin:$PATH"; task verify >/tmp/ac17-verify.log 2>&1 ) && echo "AC5 MET"
```

One-shot (from the repo root):
```bash
export CGO_ENABLED=1 GOWORK=off PATH="$HOME/go/bin:$PATH"
grep -q '"vite": "\^8' agent-jk/ui/package.json && grep -q '"@sveltejs/vite-plugin-svelte": "\^7' agent-jk/ui/package.json && grep -q '"svelte": "\^5.60' agent-jk/ui/package.json \
&& ( cd agent-jk/ui && node --test tests/unit/toolchain.test.ts >/tmp/ac17-1.log 2>&1 ) \
&& grep -q '^ℹ pass [1-9]' /tmp/ac17-1.log && grep -q '^ℹ fail 0' /tmp/ac17-1.log \
&& ( task check:frontend >/tmp/ac17-2a.log 2>&1 && grep -q '^bundle: OK' /tmp/ac17-2a.log ) \
&& ( task budget:frontend >/tmp/ac17-2b.log 2>&1 && grep -q '^budget: OK' /tmp/ac17-2b.log ) \
&& grep -q 'pageerror' agent-jk/ui/tests/helpers.ts \
&& ( cd agent-jk/ui && CI=1 pnpm exec playwright test >/tmp/ac17-3.log 2>&1 ) \
&& grep -qE '^\s+[0-9]+ passed' /tmp/ac17-3.log && ! grep -qE '^\s+[0-9]+ (failed|flaky)' /tmp/ac17-3.log \
&& ( cd agent-jk/ui && CI=1 pnpm exec playwright test tests/transcript-cursor.spec.ts tests/context-meter.spec.ts tests/live-narration.spec.ts >/tmp/ac17-4.log 2>&1 && grep -qE '^\s+[0-9]+ passed' /tmp/ac17-4.log && ! grep -qE '^\s+[0-9]+ (failed|flaky)' /tmp/ac17-4.log ) \
&& [ -f agent-jk/ui/tests/fixtures/harness.html ] \
&& ! grep -q "document.body.innerHTML = ''" agent-jk/ui/tests/context-meter.spec.ts agent-jk/ui/tests/live-narration.spec.ts \
&& grep -q 'afterCursor(page.messages' agent-jk/ui/src/entities/session/session.svelte.ts \
&& grep -q 'Rolldown' agent-jk/ui/AGENTS.md && grep -q 'page error' agent-jk/ui/AGENTS.md && grep -q 'budget:frontend' agent-jk/ui/AGENTS.md && grep -q 'Vite 8' README.md \
&& openspec validate 17-vite-8-rolldown 2>&1 | grep -q 'is valid' \
&& openspec validate --all 2>&1 | grep -q ' 0 failed' \
&& ( task verify >/tmp/ac17-verify.log 2>&1 ) && echo "ALL ACS MET"
```

## Verified to FAIL (2026-12-07, `main` @ `8958972`, before implementation)

Each command above was extracted from this file and run against `main`;
every one exited 1:

- **AC1** — at its first test: `package.json` declares `"vite": "^6.0.0"`.
- **AC2** — `task budget:frontend` does not exist, and `task
  check:frontend`'s output has no `bundle: OK` line (it builds, it does
  not check a budget).
- **AC3** — `tests/helpers.ts` has no `pageerror` (0 occurrences); the
  suite passes on `main` with 23 uncaught page errors nobody counts.
- **AC4** — `tests/transcript-cursor.spec.ts` and
  `tests/fixtures/harness.html` are absent; both fixture specs still
  wipe `document.body`.
  (Corrected during implementation: the AC's last clause grepped for an
  imagined `seq > …` spelling; the filter is `afterCursor(` — the command
  now names a call site (`afterCursor(page.messages`), not the definition,
  in the AC and the one-shot.)
- **AC5** — dies at its first test: `agent-jk/ui/AGENTS.md` and `README.md`
  mention neither Rolldown nor Vite 8.

The spike behind the Why (a throwaway copy of the UI with only the three
versions changed): `pnpm check` 8.2 s, `pnpm build` 5.5–5.9 s wall
(494 → 476 kB JS), Playwright 269/269 on the Vite 8 dev server, the
production bundle booting in WebKitGTK — measured 2026-12-07 on this
machine.

## Review round (2026-12-07, implementation at `c393bf0`)

`zbot-reviewer`, read-only: **0 P0, 0 P1, 14 P2**; verdict "mergeable as
is". Every P2 was taken or recorded:

- **Taken, with plants:** the research path's filter now has its own
  test (a `tool_call` frame → `refreshTranscript`, the same re-serving
  server); plant A (that filter removed) fails only the research test,
  plant B (reconcile's removed) only the quick-chat test. The 400 ms
  wait is gone: the quick-chat test barriers on the roster request
  `reconcile` issues right after the transcript is set, the research
  test on the response having arrived and two frames. The full loader
  filters too (three sites, as first planned; a page-overlapping replay
  could still duplicate *within* one page — accepted, the 23 on main
  were all incremental). The guard names `@rollup/*`, accepts `~` and
  exact ranges, and keeps the whole page-error message (Svelte's detail
  line follows its code). The harness follows the scheme the shell's
  `system` default resolves to (Playwright runs dark). `LC_ALL=C` on
  the budget's sort; no null YAML item; App.svelte is main's.
- **Records:** proposal and design say the ContextMeter fix (a real
  one-line component bug found by the guard); task 2.1 ticked and its
  specs named; the proposal's table notes the lockfile resolved 8.4.2 /
  rolldown 1.4.0.
- **Recorded, not chased:** four effects in the app read and write their
  own state (`Chat.svelte` `retrySession` and `pendingSteer`,
  `WorkSteps.svelte` `autoOpened`/`open`, `ModelPicker.svelte` `value`) —
  each clears its own condition on the first re-run and none has looped
  under the guard; the guard would catch any that stops converging.
  No CSS consumes `[data-pulse]` (pre-existing).

## The one-shot (2026-12-07, `d2c33ec`)

**`ALL ACS MET`, exit 0, ~17 min.** Inside it, `task verify`: 271
Playwright tests, 0 page-error-guard failures, both WebKitGTK parity
tests on the Vite 8 bundle, `bundle: OK`, hygiene with the ratchet flat.
`task budget:frontend`: builds 5.70 / 5.79 / 5.74 s, median 5.74 s / 7.0.
Against `main` (Vite 6.4.6): builds 9.5–10.1 s, JS 494.45 kB, 23 uncaught
page errors nobody counted.
