# Tasks

Each task: copy from `backend/zh/domain` the named types **and only the
types they reference**, into fresh files with fresh file-level docs; do
not `git mv`. `cd zh && go build ./... && go vet ./...` green per commit.

## 1. The tool contract

- [x] 1.1 `domain/tool.go`: `Def`, `Result` (+ `MCPOrigin`,
  `DelegationResult` and the types `Result` names), `Tool`, `Provider`,
  `Execute`, `Lookup`, `Multi`, `Children`. `purity_test.go` for `domain`.
  **Done — and measured:** `shards/tools/core` names 10 symbols (Tool, Def,
  Result, Provider, MCPOrigin, DelegationResult, Execute, Lookup, Multi,
  Children); the closure is 17 declarations, 297 LOC with tests (211
  non-test) — 8% of the donor's 2,531. Reviewer F3: the earlier "9" missed
  `Children`. Note for 03 (reviewer F7): `wardtools` — which 03 deliberately
  does NOT copy — additionally names `ValidWardName` and
  `UnhostedWardSourceIdentity`; if 03 ever absorbs those paths it adds them
  itself under the same by-reference rule.
- [x] 1.2 `domain/event.go`: **not copied — out of closure.** `Result` and
  `Execute` reference no timeline event; `DelegationPayload` (one type,
  extracted from the donor's event.go into delegation_handoff.go) is the
  only event-adjacent type the closure needs. `TimelineEvent` is copied by
  05, when the engine's code names it. Test for `Execute`'s typed error:
  done in tool_test.go.

## 2. The seams the next shards implement

- [x] 2.1 `domain/engine.go` + `domain/memory.go`: **not copied — out of
  closure.** No code in `zh/` or the tools shard names `AgentEngine`,
  `MemoryStore` or `KnowledgeGraph` yet. They are copied by 04 (memory)
  and 05 (engine), by what those shards' copied code references. Copying
  them now would leave exported interfaces nothing implements — the exact
  orphan `deadcode` is here to catch.
- [x] 2.2 `eventbus/`: **not copied — out of closure.** The tools shard
  imports nothing from it (measured). It is copied by 05, when the engine
  publishes to it.
- [x] 2.3 Prove the rule: `deadcode -test ./...` over `zh/` → 0. **Done:
  0.** No unreachable type was ever copied, so none had to be deleted.
  (Reviewer F4, recorded honestly: `deadcode` proves reachability from
  mains/tests, which for a contract package means "referenced by a test
  or by compose" — it does NOT by itself prove "referenced by a shard".
  The by-reference claim rests on the measured grep of tools/core, which
  is the evidence the tasks above cite; deadcode is the backstop against
  orphan copies, not the proof of minimality.)

## 3. Review

- [x] 3.1 `zbot-reviewer` read-only; fix P0/P1; record P2s here.
  **Findings — all fixed:** F1 (P1) purity test could not see intra-`zh`
  imports (first segment `zbot` has no dot); explicit guard added to BOTH
  domain and compose, verified by planting `zbot/zh/compose` in domain
  (caught) — the compose fix lands with this merge. F2 (P1) `Children`'s
  doc had been reattached to `Tools()`; donor order restored. F3 (P2)
  measurement said 9 symbols, is 10. F4 (P2) deadcode's claim scoped
  honestly (reachability, not minimality). F5 (P2) stray `// ` on file
  docs. F6 (P2) `zh/domain/AGENTS.md` written. F7 (P2) note for 03 about
  wardtools' two extra symbols.

## Observed once, recorded

- One `go test -race -count=50` run over `zh/...` reported a FAIL whose
  output was lost to a grep filter; the identical run immediately after
  was clean, and 4 × `count=100` (400 runs, both packages) were clean
  after. Not reproduced in 450 subsequent runs. Recorded rather than
  dismissed: if a flake appears in `zh/compose` under `-race -count=50`,
  start from the quiescence fuzz and the concurrent-unmount tests — they
  are the ones with real scheduling freedom.
