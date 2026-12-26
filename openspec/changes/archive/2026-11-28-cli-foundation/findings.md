# Findings — cli-foundation

## G1 — adversarial review of the plan (zbot-reviewer, read-only, 2026-11-28)

No P0. Six P1, fifteen P2; every one fixed in the plan before apply or
recorded. The parent's probe (a fresh daemon in `/tmp`) had already found
three of the P1s' facts; the review found the other three and the gap
list's real diagnoses.

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | The fixture's `config.yaml` could not load: `engine` is mandatory (`config.go:292–294`), strict `KnownFields` (`:286–290`); the file is `<home>/config.yaml` (`resolve.go:53`); the build needs cgo; `test:conformance` lacked `{{.CGO}}` | **Probe-confirmed** (three failed attempts first): the recipe in design D-L2 — `engine: eino` + address + vault root, `CGO_ENABLED=1`, `{{.CGO}}` in the task; shipped as `testdata/config.yaml` |
| 2 | P1 | `daemon start --home X` would write `ui.yaml`/`ui.epoch`/`distillation.json` into the operator's real `~/.zbot/config/` — `uiPrefsHome()` and `distillationPath()` resolve `ZBOT_HOME`→`~/.zbot` and ignore `--home` (`ui_preferences_handlers.go:32–41`, `distillation_handlers.go:17–24`) | Lifecycle moved to its own slice; `cli-lifecycle` will set `ZBOT_HOME` in the child env; gap `daemon.home-flag` recorded (fix: thread the resolved home into `server.New`) |
| 3 | P1 | `internal/apiconformance` had no `AGENTS.md` (rule 5.2 fails on day one) and the fixture/driver must be NON-test files for `cmd/zbot`'s tests to import them; a 4.1 exemption is wrong (the package has tests) | Fixed: D-L3 + tasks 2.2 |
| 4 | P1 | Two-sided coverage is unsatisfiable for `health` and `sessions.get` — the web client never calls them (`client.ts:302–366`) | Fixed: manifest `clients:`; the tag required only for web ids |
| 5 | P1 | `chat.send.no-provider` mis-described: the sync endpoint answers 502 with a `ChatExchange` (`chat_handlers.go:76–85`) while the contract declares `ProviderFailure` (`openapi.yaml:1030–1031`) — the typed decode yields empty `Code`/`Reason` | Renamed `chat.send.provider-failure` (asserts what the server does); gap `chat.send.502-shape` (fix: contract 502 → `ChatExchange`, `CONTRACT_CHANGE=1`) |
| 6 | P1 | A detached daemon with piped stderr dies of SIGPIPE on its first log line after the CLI exits; the test had no pid to stop | Lifecycle slice: stdin → `/dev/null`, stderr → a log file the CLI owns, `--print-pid`; tests use `--foreground` or the pid |
| 7 | P2 | The hand-written `sse` package would hide inside rule 1.1's generated-code exclusion | Fixed: the exclusion narrows to the file `internal/apiclient/gen.go` |
| 8 | P2 | `~/.cache/fastembed` is READ when warm (`chitta/embed.go:179–184`); the keyring is not touched at startup but a managed-provider scenario would prompt it | Recorded: the fake HOME makes the cache cold; no managed-provider scenarios |
| 9 | P2 | "Operator's `~/Documents/wards` mtime unchanged" is vacuous without the dir | Fixed: snapshot `ReadDir` + mtimes when present; assert not created when absent |
| 10 | P2 | Shutdown with an open stream times out (5 s) and exits 1 — `Shutdown` does not cancel request contexts (`main.go:365–369`, `engine_handlers.go:360–362`) | Fixed: the stop sequence (cancel streams → SIGTERM → Wait → SIGKILL; exit 1 accepted only with a stream open) |
| 11 | P2 | Decoder omissions: data-only frames + `[DONE]` (`openai_handlers.go:223–245`); typed errors before the stream; the `…WithResponse` variant does `io.ReadAll` (`gen.go:14280–14282`); `events.unknown-session` (contract 404 vs server 200-empty, `engine_handlers.go:334–358`) | All in D-L3/D-L5/D-L8; gap `events.unknown-session` |
| 12 | P2 | Mock-vs-real parity overstated | Fixed: D-L4 says the tag is a coverage ledger, not a shared-server proof |
| 13 | P2 | 5.5b's `grep -v` chain drops a violating line whose trailing comment names an allowed package | Fixed: the import-token awk (tasks 4.1) + that negative test; the rule-5.1 false positive (a doc comment naming `zbot/backend/cmd/zbotd`) and rule 2.2 (`ctx` from the caller) noted in 2.2 |
| 14 | P2 | Gap mis-diagnoses: `models.failure-reason` is not a gap (transport labels); `provider.mutation-failure` is untyped codes | Re-diagnosed in D-L5 |
| 15 | P2 | Seven candidate gaps the plan missed: warden marker, seam dedupe, replay marker, analysis precedence, transcript tail, sessions cursor, events unknown-session | All added (D-L5) |
| 16 | P2 | "The contract's loopback default" contradicts `backend/AGENTS.md`; the fallback is unavoidable and is the daemon's documented bind | Fixed: "the daemon's documented default bind, a constant in `cmd/zbot`" |
| 17 | P2 | Slice size — lifecycle is the least coupled and carries two P1s | Fixed: lifecycle → `cli-lifecycle` |

Probe facts (parent, `/tmp`, nothing in the repo): fresh home →
`/healthz` in ≈0.7 s; SIGTERM stop <2 s; the official `fts` extension is
loaded from `~/.lbdb/extension/0.22.0/linux_amd64/fts/` (strace); the
vendored preload is cwd-relative (`db.go:486–489`); the tokenizer cache
follows `HOME` (`$HOME/.cache/tokenizer`), not `XDG_CACHE_HOME`.

## Implementation notes (apply, 2026-11-29 — operator: "go recommended", D-L1–D-L8 taken as recommended)

| # | What | Why |
|---|---|---|
| 1 | The manifest is **JSON** (`contracts/conformance-scenarios.json`), not YAML | both sides parse it with their standard library — the frontend's coverage test runs under bare Node with no dependencies |
| 2 | `models.list`'s title corrected: the endpoint has no failure status; a no-provider catalog is a 200 | the contract (`GET /api/models` → 200/400 only) |
| 3 | Rule 5.5a′ admits `internal/apiconformance` by path | its `preferences.get-reserves` scenario NAMEs `ui.yaml` in a `Stat` to assert the document was not written — never an open; the gate caught it on the first run |
| 4 | `Stream` (the CLI's `API` and the suite's `Driver`) returns an `errs` channel with at most one terminal error | a stream that dies mid-flight is a transport failure the CLI must exit 1 on — not a discard; `watch` prints `daemon unreachable at …: <err>` |
| 5 | The tokenizer cache follows `HOME`, not `XDG_CACHE_HOME` — the fixture test asserts `<root>/home/.cache/tokenizer` | the probe; the first assertion checked the wrong dir |
| 6 | Commands write to the command's writers (`cmd.OutOrStdout()`), and a failed write is returned | a CLI should honor its writer; errcheck's check-blank is right to refuse `_, _ = fmt.Fprintln` |
| 7 | Rule 5.5b is the import-token awk; the negative test plants `chitta`, `server` (with a decoy comment naming an allowed package), `apiconformance` in a non-test file — all flagged — and `apiclient/sse` + `apiconformance` in `_test.go` — passed | the reviewer's exact grep (G1-E) |

Negative tests (tasks 4.1), one run: `cmd/zz-probe/main.go:4` (chitta),
`:5` (server, trailing `// via "zbot/backend/internal/apiclient"`), `:7`
(apiconformance, non-test) flagged; `:6` (`apiclient/sse`) and
`x_test.go:3` (apiconformance in a test) not. Reverted; gates OK.

Verified: `sse` 6 tests; `apiconformance` (opt-in) fixture + 12 scenarios
+ manifest coverage in 5.3 s incl. the daemon build; without the env var
it skips in 8 ms; `cmd/zbot` 4 unit tests + (opt-in) the suite through
the driver and the commands end to end; frontend unit 63/63 (the four
coverage tests incl. a removed-tag negative); `lint:backend` 0 issues;
`gates:backend` OK; `svelte-check` 0 errors.

## G2 — DoD review of the implementation (zbot-reviewer, read-only, 2026-11-29)

No P0. One P1, fifteen P2s; every one fixed (none merely recorded).

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | `watch` against an unreachable daemon printed `context canceled`: `Stream` cancelled the (shadowed) ctx before `wrap`, and `wrap` preferred `ctx.Err()` | **Fixed + reproduced first** (`ZBOT_ADDRESS=http://127.0.0.1:1 zbot sessions watch x` → `context canceled`): the transport error is built before the cancel; now `daemon unreachable at …: dial tcp …: connect: connection refused`, exit 1 |
| 2 | P2 | The fixture broke `go build ./...` on Windows (`Setpgid`, `syscall.Kill`) | Fixed: `proc_unix.go` / `proc_windows.go` (the `internal/hooks` pattern); `GOOS=windows go vet` green |
| 3 | P2 | Temp leaks: the binary dir, a failed attempt's root, the `ctx.Done()` branch | Fixed: `Cleanup()` from `TestMain`; `kill()` removes the attempt's root; the ctx branch cleans before returning |
| 4 | P2 | "Exited early" was dead code (`ProcessState` is set only by `Wait`) | Fixed: the `Wait` goroutine starts in `start()`; `waitHealthy` and `Stop` share its `done` channel |
| 5 | P2 | The decoder capped a `data:` line at 64 KiB (`ErrBufferFull`) | Fixed: `readLine` joins pieces past the buffer; a 200 KiB line is read whole (test) |
| 6 | P2 | `Stream` swallowed `ErrTruncated` | Fixed: only `io.EOF` ends cleanly; a stream cut mid-frame reaches `errs` and `watch` exits 1 |
| 7 | P2 | Scenario error paths dereferenced a nil response on transport failure (a panic instead of a failure) | Fixed: 13 sites split into `err != nil` / `JSON… == nil` branches |
| 8 | P2 | Go coverage was one-directional | Fixed: `TestManifestCoverage` also fails on a scenario absent from the manifest |
| 9 | P2 | Test filler (`TestGoBuildFromBackendDir`) | Removed |
| 10 | P2 | `show`'s 50-page cap was silent | Fixed: `… transcript truncated after 50 pages` on stderr |
| 11 | P2 | `resolveAddress`'s error quoted `flag+env` | Fixed: quotes the chosen input |
| 12 | P2 | Usage errors printed no usage | Fixed: `UsageString()` on stderr with exit 2 |
| 13 | P2 | `test:conformance` ran without `-race` | Fixed — **and `-race` found a real race**: `watch`'s idle-hint timer could fire after RunE returned, writing to a writer the caller was reading. Rewritten as a goroutine selecting on first-frame / timer / ctx, which the command waits for. (A first attempt with `Timer.Stop` deadlocked — `Stop` returns false for both "fired" and "already stopped"; the test hung under `-race` and the goroutine dump showed it.) |
| 14 | P2 | Gate hygiene: 5.5a′'s message and comment | Fixed |
| 15 | P2 | Doc drift (`.yaml`, `Driver.Do`, `GoClientDriver`, `manifest_test.go`) | Fixed in design/tasks/proposal |
| 16 | P2 | `cli.md` not in the review diff (untracked) | Staged explicitly with the commit |
| 17 | P2 | Two tagged Playwright titles weaker than their ids: the web client streams (`/api/chat/send` with `Accept: text/event-stream`), never the sync 502; its transcript mock never truncates | Fixed honestly: `chat.send.provider-failure` is `[cli]`; a NEW scenario `chat.stream.provider-failure` `[cli, web]` exercises the streamed failure on the wire (the Go suite decodes the terminal `chat_exchange` frame), and `chat-streaming.spec.ts:106` is tagged with it; `transcript.paging` is `[cli]` with a `web_note` in the manifest (its tag stays as a ledger of partial coverage) |
| 18 | P2 | No trailing newline in the manifest | Fixed |

Post-G2: unit 63/63; `sse` 7 tests; the suite (13 scenarios) + the CLI's commands green under `-race`; lint 0; gates OK; `task verify` exit 0 with the suite inside (`-race`: apiconformance 6.7 s, cmd/zbot 12.7 s; budget 31.3 s at the 32 s line).
