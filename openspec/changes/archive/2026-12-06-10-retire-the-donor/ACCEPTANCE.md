# Acceptance Criteria — 10-retire-the-donor

- [ ] **AC1 — The donor is gone, and nothing live names it.** Scanned: every file a commit would carry (`git ls-files -co --exclude-standard`), any extension — for `backend/`, `backend-gates`, `cmd/zhd`, `agent-jk/internal`, `frontend/`, and the donor's `internal/<package>` paths. Tolerated: dated records (the archive, the founding docs, the handoff log, the gate scripts' dated notes, the changes README, the `.review/` and `.archify/` artifacts), eino's own `adk/backend/` package path (by line, not by file), and the main specs — which this change's deltas rewrite at archive (the last clause walks every requirement that names the donor and proves a delta carries it). Plus: no `"backend"` string literal in Go.

```bash
[ ! -d backend ] && [ "$(git ls-files backend | wc -l)" = 0 ] \
&& pat='backend/|backend-gates|gates:backend|test:backend|lint:backend|budget:backend|dev:backend|test:conformance:donor|cmd/zhd|agent-jk/internal|(^|[^a-z])frontend/|(^|[^a-z_])internal/(engine|eventbus|compose|domain|server|apiclient|apiconformance|uiprefs|compaction|registry|store|providers|config|chat|hooks|skillhub|mcpimport|scheduler|pieces|distiller|textutil|typeref|noclobber|retrieval|intent|synthesis|modelrouting|resourceindex|sysprompt)\b' \
&& excl='^openspec/changes/archive/|^openspec/changes/10-retire-the-donor/|^openspec/changes/README\.md$|^docs/architecture/|^docs/SESSION-HANDOFF\.md$|^scripts/|^\.review/|^\.archify/|^openspec/specs/' \
&& live=$(git ls-files -co --exclude-standard | grep -vE "$excl" | xargs -r grep -nE "$pat" 2>/dev/null | grep -vE 'eino-ext/adk/backend|adk/backend/local' | cut -d: -f1 | sort -u) \
&& [ -z "$live" ] && echo "live refs: none" \
&& ! grep -rn '"backend"' --include="*.go" zh shards daemon agent-jk | grep -q . \
&& ! for sp in openspec/specs/*/spec.md; do awk -v pat="$pat" '/^### Requirement:/{req=$0} $0 ~ pat && $0 !~ /no top-level/ && prev !~ /no top-level$/ {print req} {prev=$0}' "$sp" | sort -u | while read -r req; do grep -qF -- "$req" openspec/changes/10-retire-the-donor/specs/$(basename $(dirname $sp))/spec.md 2>/dev/null || echo "$sp: no delta for ${req#\#\#\# Requirement: }"; done; done | grep -q . && echo "every requirement naming the donor has a delta" \
&& echo "AC1 MET"
```
- [ ] **AC2 — A fresh clone builds and tests after setup.** `third_party/go-ladybug` and `third_party/ladybug-ext` exist after `task setup:alaya`; `grep -c "third_party/go-ladybug" go.work` ≥ 1 and no `backend/third_party` in any go.mod; for each of zh, shards/tools, shards/memory, shards/engine, daemon, agent-jk: `CGO_ENABLED=1 GOWORK=off go build ./... && go vet ./...` → ok; the memory shard's real-driver suite (`ALAYA_DRIVER=ladybug … ./alaya/ ./alaya/internal/ladybug/`) → ok.
- [ ] **AC3 — `task verify` covers the whole repository and is green.** Its task body names none of the donor tasks; `scripts/gates.sh` has no `cd backend` (and `scripts/backend-gates.sh` does not exist); hygiene's `B_DEADCODE` = 0; `task verify` → exit 0.
- [ ] **AC4 — Every change is archived; the record is whole.** `ls openspec/changes | grep -v archive | grep -v README` = `10-retire-the-donor`; `openspec/specs/` has `compose-plane/ daemon/ agent-jk/ clients/ composition-root/ shard-engine` (or the names 01–09 used); `task gates` → no rule-5.7 failure.
- [ ] **AC5 — The lint config and the vendoring tool have new homes.** `[ -f golangci.yml ]`; every `golangci-lint run` in Taskfile.yml and scripts/ uses `golangci.yml` (no `backend/.golangci.yml`); `[ -d shards/memory/tools/lbug-setup ]` and `task setup:alaya`'s body runs it from `shards/memory`.

One-shot (from the repo root):
```bash
export CGO_ENABLED=1 GOWORK=off PATH="$HOME/go/bin:$PATH"
[ ! -d backend ] && [ "$(git ls-files backend | wc -l)" = 0 ] && pat='backend/|backend-gates|gates:backend|test:backend|lint:backend|budget:backend|dev:backend|test:conformance:donor|cmd/zhd|agent-jk/internal|(^|[^a-z])frontend/|(^|[^a-z_])internal/(engine|eventbus|compose|domain|server|apiclient|apiconformance|uiprefs|compaction|registry|store|providers|config|chat|hooks|skillhub|mcpimport|scheduler|pieces|distiller|textutil|typeref|noclobber|retrieval|intent|synthesis|modelrouting|resourceindex|sysprompt)\b' && excl='^openspec/changes/archive/|^openspec/changes/10-retire-the-donor/|^openspec/changes/README\.md$|^docs/architecture/|^docs/SESSION-HANDOFF\.md$|^scripts/|^\.review/|^\.archify/|^openspec/specs/' && [ -z "$(git ls-files -co --exclude-standard | grep -vE "$excl" | xargs -r grep -nE "$pat" 2>/dev/null | grep -vE 'eino-ext/adk/backend|adk/backend/local' | cut -d: -f1 | sort -u)" ] && ! grep -rn '"backend"' --include="*.go" zh shards daemon agent-jk | grep -q . && ! for sp in openspec/specs/*/spec.md; do awk -v pat="$pat" '/^### Requirement:/{req=$0} $0 ~ pat && $0 !~ /no top-level/ && prev !~ /no top-level$/ {print req} {prev=$0}' "$sp" | sort -u | while read -r req; do grep -qF -- "$req" openspec/changes/10-retire-the-donor/specs/$(basename $(dirname $sp))/spec.md 2>/dev/null || echo "$sp: no delta for ${req#\#\#\# Requirement: }"; done; done | grep -q . && \[ -d third_party/go-ladybug ] && [ -d third_party/ladybug-ext ] && grep -q "./third_party/go-ladybug" go.work && ! grep -rq "backend/third_party" --include=go.mod --include=go.work . && \
( cd agent-jk/ui && pnpm install --frozen-lockfile >/dev/null 2>&1 && pnpm build >/dev/null 2>&1 ) && \
( cd zh && go build ./... && go vet ./... ) && ( cd shards/tools && go build ./... && go vet ./... ) && ( cd shards/memory && go build ./... && go vet ./... && ALAYA_DRIVER=ladybug go test -race -count=1 -timeout 600s ./alaya/ ./alaya/internal/ladybug/ >/dev/null ) && ( cd shards/engine && go build ./... && go vet ./... ) && ( cd daemon && go build ./... && go vet ./... ) && ( cd agent-jk && go build ./... && go vet ./... && go vet -tags embedui ./... ) && \
! ( awk '/^  verify:/{f=1;next} f && /^  [a-z]/{f=0} f' Taskfile.yml | grep -qE 'task: (lint:backend|test:backend|gates:backend|budget:backend|test:conformance:donor|test:alaya:ladybug|dev:backend)$' ) && [ ! -e scripts/backend-gates.sh ] && ! grep -q 'cd backend\|cd "\$REPO_ROOT/backend"' scripts/gates.sh scripts/hygiene-gates.sh && grep -q '^B_DEADCODE=0' scripts/hygiene-gates.sh && \
[ "$(ls openspec/changes | grep -v archive | grep -v README)" = "10-retire-the-donor" ] && [ -d openspec/specs/compose-plane ] && [ -d openspec/specs/daemon ] && [ -d openspec/specs/agent-jk ] && ! ( task gates 2>&1 | grep -q "rule 5.7" ) && \
[ -f golangci.yml ] && ! grep -rq "backend/.golangci.yml" Taskfile.yml scripts/ && [ -d shards/memory/tools/lbug-setup ] && grep -q "shards/memory" <(awk '/^  setup:alaya:/{f=1;next} f && /^  [a-z]/{f=0} f' Taskfile.yml) && \
( task verify >/dev/null 2>&1 ) && echo "ALL ACS MET"
```

## Amendments (2026-12-06, during 4.3 — each from running the AC, not reading it)

- **AC1** — the grep's exclusions are the dated records (the archive, the founding docs, the handoff log, the gate scripts' "until 10" notes), eino's own `adk/backend/` package path, and the main specs — which cannot stop naming the donor until this change archives; the second clause proves every such spec has a delta here. Running it found the `dev-backend-quality` REMOVED delta had never been written.
- **AC2** — the one-shot vetted `agent-jk` with `-tags embedui` before any UI build existed (`pattern all:ui/dist: no matching files`). The line now installs and builds the UI first — the fresh-clone sequence the README documents.
- **AC3** — the donor-task regex listed `build`; the one tree's `build` task (every module, standalone) is a different task with the same name, and the regex could not tell them apart. `build|` is dropped; the AC's intent (no donor task named, no donor gate script) is carried by the other names and `[ ! -e scripts/backend-gates.sh ]`. The `test:alaya:recall*` tasks were dropped from the regex too (and from the spec): they are live memory-shard tasks, not donor tasks, and `verify` does not need them — their tests run inside `test:shards` (measured: the verify body names 16 tasks).
- **AC1, second widening (same day)** — `VendoredExtensionsDir` still returned `../backend/third_party/ladybug-ext`, built from the literals `"backend"` and `"third_party"`: no `backend/` for the grep to find. The CLI lifecycle test caught it (`stat .: no such file`), the grep did not. AC1 now also refuses a `"backend"` string literal in any Go file. The lesson is recorded, not just patched: a path grep is blind to `filepath.Join` segments; the suites are the oracle.

## Environment finding (2026-12-06, during 4.3) — not a repo defect

`task verify`'s `test:shards` fails on this desktop with `couldn't initialize
inotify: too many open files` in the four engine packages that open an
fsnotify watcher (modelrouting, providers, registry, synthesis; the other 16
with tests pass). Measured: the kernel's per-user limit is 128 inotify
instances and the desktop held 126 of them (chat app 18, browser 15, file
manager 12, …) — a probe could open 2. The suite's own peak is ≤ 8 (≤ 2
watchers in each of ≤ 4 packages at full `go test` parallelism), far under a
default 128 on a machine that is not a desktop. The fix is the machine's:
`sudo sysctl fs.inotify.max_user_instances=512` (documented as a
prerequisite in the README). This session cannot sudo; the one-shot's final
line (`task verify` → `ALL ACS MET`) is therefore expected to stay red HERE
until the operator raises the limit — every other step was run individually
and is green (gates, codegen, lint, zh/daemon/agent-jk tests, both binaries,
CLI 14/14, UI check + tests, hygiene, both conformance runs, build).

**Resolved (2026-12-06):** the operator applied the sysctl (512); the full
one-shot then printed `ALL ACS MET` (exit 0, 15 min) on commit `9179f3f`.
- **AC1, third widening (reviewer, 2026-12-06)** — the grep had been `--include`-by-extension (blind to `.gitignore`), matched `backend/` with a slash (blind to `backend-gates`, to the donor's `internal/…` paths and to `frontend/`), and was the reason a ticked 4.3 coexisted with stale user-facing copy in two Svelte screens, donor paths in the conformance manifest's prose, 28 Go comments and the product-context doc. Now: every file a commit would carry, any extension; the specs clause keys on the main specs' own mentions.
