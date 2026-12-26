# Tasks: rename-chitta-khosha

## 0. Truth (propose time — D-K7)

- [x] 0.1 `git mv` the spec capabilities `openspec/specs/chitta{,-recall,-distillation,-contracts,-tools,-binding}` → `khosha*` (and the prose in `chat-modes`, `config-plane`, `intent-analysis`, `domain-model`, `system-prompt`); rename the prose inside in place (word-boundary `chitta` → `khosha`); `openspec validate --specs` 38/38.
- [x] 0.2 The deltas in this change address the new names (`specs/khosha`, `specs/khosha-tools`, `specs/config-plane`); `openspec validate rename-chitta-khosha --strict`.

## 1. Mechanics

- [x] 1.1 Stop the dev stack; `git mv backend/chitta backend/khosha`; rename every identifier and import path (`Chitta`→`Khosha`, `chitta`→`khosha`, `CHITTA`→`KHOSHA`, plain substring — compound identifiers too) across `backend/`, the Taskfile, `scripts/backend-gates.sh`, `backend/.air.toml`, `openspec/config.yaml`, `.pi/agents`, the docs and the AGENTS.md files; the Devanagari gloss replaced; `gofmt`, `go vet`, `go build ./...`. The rename's own LITERALS are the seams and stay: `ChittaMeta` (the legacy table), the legacy directory name, the `chitta` config key the loader names, the archived change names the comments point at (rule 5.7's allow-list).
- [x] 1.2 The contract: `khosha_tool_invoked` (enum value, payload property), `KhoshaToolInvokedPayload`; `task codegen` with CONTRACT_CHANGE=1 declared — zero drift; the contract diff recorded in findings.md; the web timeline (`timeline.svelte.ts`) and the TUI (`render.go`) follow.
- [x] 1.3 Config: `KhoshaConfig` under `yaml:"khosha"`; `validateKhosha`; the loader's rename-naming error for a top-level `chitta` key (D-K5).
- [x] 1.4 Disk: `khosha.DataDir(dataDir)` with the one-time rename (D-K3); the composition root uses it.
- [x] 1.5 Graph schema v3, in this order (G1 P0): legacy-meta probe → `ALTER TABLE ChittaMeta RENAME TO KhoshaMeta` (the copy-and-drop fallback only when both tables exist) → `schema.cypher` → the dimension check → v1 → v2 → the indexes → `schema_version = "3"` (D-K4).

## 2. Tests

- [x] 2.2 Config: a `chitta:` section fails with the rename named; both present → the same error; `khosha:` loads (3 subtests).
- [x] 2.3 Data dir: `<data>/chitta` is renamed to `<data>/khosha` when the new one is absent; untouched when both exist; a fresh home creates only `khosha/`.
- [x] 2.4 Ladybug (real driver, gated `KHOSHA_DRIVER=ladybug`, `t.Fatalf` on an open failure — a green run means they ran): a v2 database (a `ChittaMeta` with the version, the dimension, a marker with attempts=1 and a record) opens at v3 with every row in `KhoshaMeta`, the old table gone, the record and the marker intact with its value, and the order LOCKED: a different configured dimension (768) is refused with the RECORDED one (384) — the assertion that fails under the buggy rename-after-check order (G2 P1-1); the fallback when both tables exist (no overwrite); the composed proof — a real LadybugDB directory laid out as `<home>/chitta/db`, renamed the way `DataDir` renames it, then opened (`legacy_meta_test.go`, 3 tests). Plus the one-off proof on a COPY of the operator's real database: 25 meta rows / 1,034 records / 83 entities / 69 relationships / 110 contributions identical before and after, 23 markers carried.
- [x] 2.5 The suites: `go test -race ./...`, `task test:khosha:ladybug` (now also `./khosha/internal/ladybug/`), `task test:khosha:recall` (nDCG@10 0.829, MRR@10 0.762), the conformance suite, `pnpm check`.

## 3. Docs

- [x] 3.1 The constitution's rule 1; `backend/AGENTS.md`; `backend/cmd/zbotd/AGENTS.md`; `backend/khosha/AGENTS.md` (the `DataDir` rule, the no-lock warning, the open-time rename), `internal/ladybug/AGENTS.md`, `recalleval/AGENTS.md`, `distiller/AGENTS.md`, `apiconformance/AGENTS.md`, `resourceindex/AGENTS.md`, `textutil/AGENTS.md`; `docs/product/product-context.md` (the pillar keeps the new name only); `docs/development/{cli,go-rules}.md`; a one-line rename note under the title of the four dated records that carry the name — `docs/architecture/{simple-run,goal-run,run-quality-research,ward-research-exploration}.md` (`memory-graph-ladybugdb.md` carries none). `docs/SESSION-HANDOFF.md` is rewritten at the change's end.
- [x] 3.2 The guard: gates rule 5.7 — `chitta` (case-insensitive) appears only in the rename's own seams (an explicit allow-list: the legacy dir/table/key and their tests, the rule texts, the archives, the dated records, the handoff, the tracked binary); proven both ways (a planted mention fails the gate); `go-rules.md` 5.7 with its rationale.

## 4. Gates

- [x] 4.1 Lint, gates, the reviews (G1 plan, G2 DoD) folded; findings.md.
- [x] 4.2 `task verify` (stack stopped, restarted after) exit 0 on the settled tree; signoff.md; archive; the handoff.
