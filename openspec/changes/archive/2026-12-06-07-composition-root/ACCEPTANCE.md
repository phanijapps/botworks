# Acceptance Criteria — 07-composition-root

- [ ] **AC1 — The root is the only composer.** `cd daemon && CGO_ENABLED=1 GOWORK=off go build -o /dev/null ./cmd/zbotd` → ok; its `go list -deps -test ./...` closure (output captured, asserted non-empty, exit checked) names only `zbot/zh`, `zbot/shard/*`, `zbot/daemon` under `zbot/`; `go list -f '{{.Name}}: {{.ImportPath}}' ./...` over zh, every shard and daemon (a module whose `go list` FAILS fails this check rather than vanishing) → exactly one `main:` package, `zbot/daemon/cmd/zbotd` (`testdata/` fixtures are not packages).
- [ ] **AC2 — Same behavior, measured.** `cd daemon && CGO_ENABLED=1 GOWORK=off ZBOT_CONFORMANCE=1 go test -race -count=1 ./apiconformance/` → `ok` — `TestFixture`, `TestScenarios` (every scenario, against the FRESH new binary) and `TestManifestCoverage` pass; the donor's suite passes the same scenarios today (`cd backend && ZBOT_CONFORMANCE=1 go test ./zh/apiconformance/`, 15.7s).
- [ ] **AC3 — The allowlist promise is kept.** From the workspace root, `deadcode -test zbot/zh/... zbot/shard/... zbot/daemon/... ./backend/zh/cmd/zhd/` filtered to `^(zh|shards)/` names exactly `NewWardGuard`, `readFileTool.Def`, `wardGuard.Def` — and `newtree_allow` in `scripts/hygiene-gates.sh` lists only those (the 10 engine + 4 memory harness entry points 04/05 recorded are gone from it: the root calls them).
  - *Amended 2026-12-05 (measured, not predicted):* the proposal predicted the 3 `.Def` dispatch names. Reality: `memoryGuard.Def` is reachable now (the chat plane guards memory writes through `NewMemoryGuard`), and `NewWardGuard` is the one the wards-less root cannot call — it wraps ward tools for the chat plane, which only a product with a vault wires (`agent-jk`, 08). 17 → 3, every name classified.
- [ ] **AC4 — A daemon without wards boots and serves.** The `wards.unwired` conformance scenario passes on the new binary (`GET /healthz` 200, `GET /api/wards` 404); the fixture's throwaway home holds `data/` and `config/` (the storage rule's layout, bootstrapped — no plaintext credential file under it).
- [ ] **AC5 — The client lives beside the daemon; contract-first holds.** `task codegen && git diff --quiet -- daemon/apiclient backend/zh/apiclient` → zero drift; `gen_hash()` in `scripts/backend-gates.sh` hashes `../daemon/apiclient/gen.go`; `task build:daemon` and `task test:conformance` exist, target the daemon, and `test:conformance` is in `verify`.

> *Found 2026-12-05, fixing this one-shot:* the script exports `GOWORK=off`
> globally, so a `deadcode zbot/zh/...` run from the repo root resolves
> nothing, errors into `/dev/null`, and yields EMPTY — and an empty value
> makes a `| wc -l = 0` check pass **vacuously**. 06's one-shot had exactly
> that shape (its deadcode clause was blind at merge; the hygiene GATE runs
> with the workspace and measured correctly throughout, so no dead code
> shipped). Here the deadcode command runs with `GOWORK=` (auto-detect
> go.work) and compares the exact three names, so an empty value fails.

One-shot (from the repo root; each check in its own subshell):
```bash
export CGO_ENABLED=1 GOWORK=off PATH="$HOME/go/bin:$PATH"
( cd daemon && go build -o /dev/null ./cmd/zbotd ) && \
( cd daemon && out="$(go list -deps -test ./... 2>&1)" && [ -n "$out" ] && ! printf '%s\n%s\n' "$out" | grep '^zbot/' | grep -vE '^zbot/(zh|shard|daemon)(/|\.|_test|\[|$)' ) && \
mains="$(for m in zh shards/tools shards/memory shards/engine daemon; do (cd "$m" && out="$(CGO_ENABLED=1 GOWORK=off go list -f '{{.Name}}: {{.ImportPath}}' ./... 2>&1)" && printf '%s\n' "$out" || echo "LIST-FAILED: $m"); done)" && ! printf '%s\n' "$mains" | grep -q '^LIST-FAILED' && [ "$(printf '%s\n' "$mains" | grep '^main:')" = "main: zbot/daemon/cmd/zbotd" ] && \
( cd daemon && ZBOT_CONFORMANCE=1 go test -race -count=1 ./apiconformance/ >/dev/null ) && \
[ "$(GOWORK= go run golang.org/x/tools/cmd/deadcode@latest -test zbot/zh/... zbot/shard/... zbot/daemon/... ./backend/zh/cmd/zhd/ 2>/dev/null | grep -E '^(zh|shards|daemon)/[^ ]*\.go:[0-9]+:[0-9]+: unreachable (func|method)' | sed 's|.*unreachable func: ||' | sort | tr '\n' ' ')" = "NewWardGuard readFileTool.Def wardGuard.Def " ] && \
! grep -qE 'BindRoutingModel|RestoreCatalog|SetExtensionDir|Distiller\.Run|KnownMCP|NewMemoryGuard' scripts/hygiene-gates.sh && \
( cd daemon && ZBOT_CONFORMANCE=1 go test -count=1 -v -run 'TestScenarios/wards\.unwired' ./apiconformance/ 2>&1 | grep -qE -- '--- PASS: TestScenarios/wards\.unwired' ) && \
( task codegen >/dev/null 2>&1 && git diff --quiet -- daemon/apiclient backend/zh/apiclient ) && \
grep -q '\.\./daemon/apiclient/gen\.go' scripts/backend-gates.sh && \
task build:daemon >/dev/null 2>&1 && grep -q 'test:conformance' Taskfile.yml && \
echo "ALL ACS MET"
```
