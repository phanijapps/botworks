# Tasks

> All delivered (04). Reconciled 2026-12-05 before archiving — the boxes were never ticked, and 1.1 deviated by a RECORDED constitution decision: textutil/typeref went into the memory shard (they need golang.org/x/text; zh is stdlib-only) and noclobber into the engine shard (05). embeddings/, distiller/, alaya/ delivered as written.

Copy by reference from `backend/shards/memory`. Per commit: shard
`go build && go test -race` green; `zh` purity + hygiene green.

## 1. What the shard drags into zh

- [x] 1.1 `zh/{textutil,typeref,noclobber}` — copied whole (tiny, each
  imported by alaya's code), with their tests. `zh` purity and
  `deadcode` still 0.

## 2. The memory piece

- [x] 2.1 `shards/memory/go.mod`, `alaya/` copied (open/close/recall/
  configure/distill paths + the LadybugDB driver binding, as a
  third-party dep of the shard), `AGENTS.md`, `boundary_test.go`.
^- [x] 2.2 `piece.go`: the Piece — a ROOT provider (Needs nothing; alaya's
  tool provider implements domain.Provider directly and imports no tools
  code — the proposal's "Needs the tools slot" was wrong). On opens →
  configures recall → publishes on `"memory"`; undo = Close. Tests:
  opens and publishes; a failed publish closes what it opened (observed
  via `Closing()`); remount is clean; re-forms when memory is replaced.

- [x] 3.1 `embeddings/`: the precondition chain (model → warm cache →
  ONNX → embedder → smoke), publishing `EmbeddingStatus`; Off drains the
  worker. Tests: unprovisioned machine is active+off; re-evaluates when
  memory is replaced.
- [x] 3.2 `distiller/`: the worker (copied with its prompt from
  `zh/domain`), as a third piece that Needs memory. Tests: local-only
  sessions never reach distillation.

## 4. Seal

- [x] 4.1 6.2 enforced for `shards/memory` (`ENFORCED_SHARDS=tools memory`).
  `deadcode`: 5 names remain, all harness entry points (SetExtensionDir,
  LegacyDirNames, Distiller.Run, IdleThreshold) whose caller
  is the rebuilt composition root — recorded in the shard's AGENTS.md,
  not deleted, not given a fake caller.
- [x] 4.2 `zbot-reviewer` read-only; fix P0/P1; record P2s.

  **Review findings — all fixed:**
  - **P0** — rule 5.7's allow-list was an INVALID REGEX (my twin-path
    edit appended after the closing `)`), so `grep -E` errored, `grep -v`
    passed everything, and EVERY retired-name leak was invisible. The
    gate I touched to extend it I had blinded. Rebuilt as one explicit
    alternation list; falsified: a planted "chitta" outside the seams
    fails, clean passes.
  - **P1** — 6.2 gate failed open for TEST-ONLY imports: `go build` never
    loads `_test.go`, so a test importing another shard passed. The gate
    now runs `go vet` (loads tests, verifies test deps) and captures
    `go list`'s status explicitly instead of a process substitution that
    hides it. Falsified with exactly the reviewer's plant.
  - **P1** — `zh/domain`'s purity guard had regressed (my import-stripping
    loop destroyed it; the intra-zh guard 02 added was gone) and
    eventbus/typeref had no purity test at all. One standard guard per
    package, intra-zh imports caught explicitly.
  - **P1 — the constitution decision.** `zh/textutil` imports
    `golang.org/x/text`. DECIDED: textutil and typeref live in the
    memory SHARD, not zh. zh is stdlib-only by constitution; admitting
    "stdlib plus what we need" is how a boundary dies; only the memory
    shard names them (measured), so the by-reference rule puts them
    there. zh is `compose domain eventbus` — stdlib-only, the rule intact
    without amendment. textutil's purity test pins exactly its one
    allowed third-party import.
  - **P1** — the real-LadybugDB suite never ran under task verify (env-
    gated). `test:shards` now runs it for real: 144s against the driver.
  - **P2s** — `Distiller.SetInterval` was dead (claimed "tests", no test
    used it): deleted. Spec/proposal/AGENTS overclaimed "memory Needs the
    tools slot" and "distiller is a piece": corrected with dated notes —
    the memory piece is a root provider; the distiller is a worker the
    root Runs. The `go list -m` exec in the vendored walk is now
    sync.Once-cached. Rule 5.7's twins, the LOC grandfather list, and
    the hygiene mirror made explicit about which tree they cover.

  **Scope corrections vs the proposal (all measured, recorded in the
  AC with dates):** noclobber NOT copied (only config's dep); eventbus
  copied NOW (alaya emits through it); config.Load replaced by
  ZBOT_HOME/KARTA_EMBED_MODEL; LOC is 10,665 not <6,500 (the "browse/
  settings surface" is not separable — the shard is the engine whole);
  three donor test files belong to 05.

  **Gate fixes found en route:** the 6.2 block needs CGO_ENABLED=1 (a
  cgo shard is legitimate; task runs gates without it); rule 5.7's
  allowlist is by path and needed the new-tree twins of the alaya
  rename seams; the AC regexes needed the root-package/test-package
  variants and the go.sum exclusion.
