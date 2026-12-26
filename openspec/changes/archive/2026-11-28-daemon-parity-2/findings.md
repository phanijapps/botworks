# Findings — daemon-parity-2

## G1 — adversarial review of the plan (zbot-reviewer, read-only, 2026-11-29)

No P0. Two P1, seven P2; every one fixed in the plan or the code.

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | D-N4's tokenizer half rested on a false premise: the library creates its cache dir at ITS package init (`init.go:13–22`, before main) and nothing in the daemon reads `CachedDir` (fastembed loads from files) — the `tokenizer.CachedDir = …` line just written in `main.go` was dead | Fixed: the dead line deleted; the spec narrowed (the embedding cache under the home; the tokenizer dir pinned by the LAUNCHER's `GO_TOKENIZER`); a directly launched `zbotd` leaves an EMPTY `~/.cache/tokenizer` (recorded in design, docs and the manifest); vendoring the library's init is the follow-up |
| 2 | P1 | "With no token set the endpoint is loopback-only" was FALSE on an exposed bind — the guard skips the Host check there (`guard.go:34`), Origin is enforced only when present | Fixed: the handler refuses with 403 `token_required` when `exposedBind && apiToken == ""` — never an unauthenticated remote stop; spec scenario + test |
| 3 | P2 | The SIGTERM path's grace/exit-1 outcome unrecorded; the CLI's "stopped" could precede the process's exit | Fixed: recorded; the CLI says "no longer answering"; the lifecycle test `waitGone` |
| 4 | P2 | Contract hygiene: no `security:` on the operation; the scheme said "/v1 only"; "the guard's 403/415" documented nowhere | Fixed: `security: bearerAuth`, the scheme description, a 403 declared |
| 5 | P2 | The cli "Stop" scenario had no normative anchor and mixed a negative in | Fixed: "SHALL stop it through the contract"; two scenarios |
| 6 | P2 | "A cross-site page cannot stop it" was written at the browser level | Fixed: a POST with a foreign Origin or a non-JSON content type → 403/415, the callback does not fire |
| 7 | P2 | The CLI seam change unstated (the bearer + JSON content type on a bodyless POST; `API.Shutdown`) | Fixed in D-N5 / tasks; implemented with `WithRequestEditorFn`-style editors |
| 8 | P2 | The extension error did not name the configured dir | Fixed: `errVendoredMissing` names it and the searched dirs |
| 9 | P2 | "The setup tool warms the same place" is true only for the default model (hardcoded) | Qualified in the scenario; the hardcode is pre-existing |

Scope notes taken: the tokenizer relocation is a follow-up (vendor the
init); stream draining on shutdown stays deferred; a UI stop button is out
of scope (no bearer plumbing in the web client).

## Implementation notes (apply, 2026-11-29 — operator: "go finish the queues")

| # | What | Why |
|---|---|---|
| 1 | The contract edit needed three repairs before redocly parsed it: a `: ` inside a plain scalar, a missing blank line between schemas, an undefined `ServiceUnavailable` response (which the edit then defined) | YAML hygiene; the 503 is now a real component |
| 2 | `cmd/zbotd` may not import `chitta/internal/ladybug` (Go's internal rule) — `chitta.SetExtensionDir` is the public seam | the package boundary is the design |
| 3 | The `extension_dir` validation landed twice in the wrong branch (inside the mmr check; inside the non-local-provider branch) before reaching the top of `validateChitta` — the config test caught both | keyed-literal placement; the test is the net |
| 4 | `run()` cannot see `main()`'s `stop` — `adminStop` (closed once) is a third case of the serve select, sharing `gracefulStop` with `ctx.Done()` | one stop path, two triggers |
| 5 | The ExtensionDir lifecycle test needs `t.Chdir(root)` so the cwd walk cannot find the repo's `third_party` from the test's cwd — otherwise the negative would pass for the wrong reason | the review's own question (F) |
| 6 | `daemon stop` in the lifecycle test (b) replaced the SIGTERM ending — the contract's stop is proven end to end against the real daemon | D-N5's proof |

Verified: server tests (home ×4 paths, the shutdown's five layers, the
config key), the CLI unit tests (stop's three cases), the suite + the
lifecycle tests under `-race` (stop through the contract → gone; `--home`
alone reaches every file; `extension_dir` proven with a negative), lint 0,
gates OK under `CONTRACT_CHANGE=1`.

## G2 — DoD review of the implementation (zbot-reviewer, read-only, 2026-11-29)

No P0. One P1, seven P2; all fixed.

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | The manifest and `backend/AGENTS.md` still claimed all four daemon gaps open — the earlier script had aborted (an AGENTS.md anchor) BEFORE reaching the manifest edit | Fixed: three gaps removed, `tokenizer.cache-location` narrowed to "PARTIALLY closed" with the real fix; the constitution's open list updated |
| 2 | P2 | Contract precision: the guard answers 415 for a non-JSON content type (not 403) and 415 was undeclared; `requestBody.required: false` let generated clients send no content type | Fixed: `'415'` declared; the 403 reworded; the body REQUIRED (`{}`) so every client sends the JSON content type |
| 3 | P2 | `adminStop` was a third select case + `sync.Once`, not "the SIGTERM path": the scheduler/distiller/watcher saw no cancellation during the drain | Fixed: `run` derives a cancellable child context and `SetShutdown(runCancel)` — the admin path cancels exactly as a signal does; the third case is gone |
| 4 | P2 | The 50 ms `AfterFunc` was "enough" but the flush was implicit | Fixed: `http.NewResponseController(w).Flush()` after the 202 (a flush failure is logged, never blocks the stop) |
| 5 | P2 | Stale comments stating the opposite (lifecycle.go, the lifecycle test, the fixture) | Fixed |
| 6 | P2 | Planning artifacts still described the pre-G1 D-N4 and the un-narrowed manifest | Fixed (tasks 3.1/5.1, the proposal) |
| 7 | P2 | The ExtensionDir negative didn't pin its cause | Fixed: asserts "vendored extension" in the report |
| 8 | P2 | "A CLI-launched daemon leaves no tokenizer trace" had no integration assertion; the token hint never named the flag | Fixed: lifecycle test (b) stats the dir under the home and its absence under the fake HOME; 401/403 append "(pass --token, or set ZBOT_TOKEN)" |

Also caught by the tree-vs-diff check: the diff showed `flagInherited(cmd,
"token")` (a P0 in waiting — `--token` is a local flag; `daemon stop` would
have exited 2 every time). The tree already had `flagString`; `task
verify`'s first run failed on exactly that before the fix, as it should.
