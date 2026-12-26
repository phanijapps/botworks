# Signoff — cli-foundation

## 1. What shipped
- `internal/apiclient/sse` — the `text/event-stream` decoder (7 tests; no
  line cap; `ErrTruncated` on a cut frame; `Stream` with the reader
  goroutine + ctx + caller-closes-body contract).
- `internal/apiconformance` — the client conformance suite: the real
  daemon built fresh with cgo, started in a throwaway home (the measured
  recipe: `<home>/config.yaml` with `engine: eino`, a fake `HOME` seeded
  from `~/.lbdb`, `ZBOT_HOME`/`XDG_CACHE_HOME` temp, cwd = backend, a free
  port, three attempts; stop = cancel streams → SIGTERM → wait → SIGKILL),
  the `Driver` (typed client + raw `Stream` with status/content-type check
  and an `errs` channel), 13 scenarios, the fixture test, two-sided
  manifest coverage; POSIX/Windows process split; `Cleanup()`.
- `contracts/conformance-scenarios.json` — 13 scenarios with `clients:`,
  13 gaps with their fixes.
- `cmd/zbot` — cobra; `health`, `sessions list|show|watch`, `wards list`,
  `prefs get`; address precedence flag → env → the daemon's documented
  default bind (a constant); output through the command's writers; exit
  0/1/2/130; the idle-stream hint; unit tests with a fake API; the
  conformance test (opt-in) through the driver and the commands end to
  end.
- `frontend/tests/unit/conformance-coverage.test.ts` + `@scenario:` tags;
  `task test:conformance` (`-race`, in `verify`); rule 1.1's exclusion
  narrowed to `gen.go`; rule 5.5b as the import-token awk; 5.5a′ admits the
  suite's `Stat`; go-rules 5.5/5.6; `backend/AGENTS.md`; `docs/development/
  cli.md`; `product-context.md`.

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan): 6 P1 / 15 P2 → plan fixed (lifecycle split out).
- G2 (DoD): 1 P1 / 15 P2 → all fixed; `-race` found a real race in
  `watch`'s idle hint.

## 3. Test evidence
`sse` 7/7; `apiconformance` (opt-in) fixture + 13 scenarios + manifest
coverage, skips in 8 ms without the env var; `cmd/zbot` 4 unit tests +
(opt-in) the suite and the commands end to end; frontend unit 63/63 (the
coverage tests incl. a removed-tag negative); negative tests for 5.5b
(the decoy comment, the non-test import) in findings.

## 4. Verification
`task verify` with the dev stack stopped, 2026-11-29 20:46, no
`CONTRACT_CHANGE`: gates OK; codegen ×2 zero drift; vet/gofmt;
golangci 0; Go suite under `-race`; budget **31.3 s** at the 32 s line
(the two new packages add ≈2 s of `-race` package floor to `task test`
and ≈0 s to the budget gate — the rise is mostly this box's variance;
see the budget note in the handoff); **the conformance suite under
`-race` inside verify** (6.7 s + 12.7 s); chitta LadybugDB; build;
svelte-check 0; unit 63/63; Playwright 178. Exit 0. Stack restarted.

## 5. Archive + audit
`openspec archive cli-foundation -y`; the new `cli` spec (5 requirements);
`openspec validate --specs`.

## 6. Accepted limitations
- The suite needs `task setup:chitta` once (the embedded core's official
  `fts` extension lives under `~/.lbdb`); it skips with a message without
  it. On Windows the fixture reports itself unsupported.
- Two web tags are ledgers of partial coverage (`transcript.paging`); the
  manifest says so.
- The 13 gaps are the next contract-first change's input; the CLI lives
  with them (e.g. `watch <unknown-id>` opens an empty stream — said after
  2 s).
