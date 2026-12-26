# Tasks: memory-browse-exposed

## 1. Contract and server

- [x] 1.1 `contracts/openapi.yaml` 0.5.0 → 0.5.1: the four routes' 403 documents `host_forbidden` only; remove the `LoopbackOnly` response component; `CONTRACT_CHANGE=1 task codegen` — zero drift.
- [x] 1.2 `backend/internal/server/memory_handlers.go`: `guardBrowse` keeps `no-store`, drops the `loopback_only` branch; `memory_test.go`: the exposed-bind case serves with `no-store` (malformed still typed 400), Host rejection unchanged.
- [x] 1.3 Docs: `docs/development/cli.md`, `docs/product/product-context.md`; `findings.md` records D-MB8 revised by the operator's decision.

## 2. Verification

- [x] 2.1 `task lint:backend`, `CONTRACT_CHANGE=1 task gates:backend`, `go test -race ./...`, `pnpm check`.
- [x] 2.2 `CONTRACT_CHANGE=1 task verify` green (stack stopped, restarted after).

## 3. Review and hardening

- [x] 3.1 G2 (DoD): the zbot-reviewer subagent (read-only; gpt-6.2-sol as the second mind) over the change scope — every P0/P1 fixed; P2s fixed or recorded.
- [x] 3.2 Re-run `CONTRACT_CHANGE=1 task verify` green after the fixes; `signoff.md`; archive.
