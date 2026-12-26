# Tasks: rename-khosha-alaya

## 0. Truth (propose time — D-A7)

- [x] 0.1 `git mv` the six spec capabilities `khosha{,-recall,-distillation,-contracts,-tools,-binding}` → `alaya*`; prose renamed in place (chat-modes, intent-analysis, config-plane, domain-model, system-prompt too); the two legacy requirements in `alaya/spec.md` and the section requirement in `config-plane/spec.md` rewritten to the two-generation truth; `openspec validate --specs` 38/38.
- [x] 0.2 The deltas address the new names; `openspec validate rename-khosha-alaya --strict`.

## 1. Mechanics

- [x] 1.1 Stop the dev stack; the contract FIRST (constitution rule 2): `alaya_tool_invoked`, `AlayaToolInvokedPayload`; `task codegen` with CONTRACT_CHANGE=1 declared — zero drift; the diff recorded in findings.md. THEN `git mv backend/khosha backend/alaya` and the plain substring replace across the tree EXCLUDING the explicit list of D-A6 (both archives, this change, `openspec/specs/**`, the dated records, the handoff, the tracked binary, the vendored tree, the generated files, the five seam files, the three seam tests); the post-replace checks: `rename-chitta-khosha` pointers intact (the mangled `rename-chitta-alaya` appears nowhere — caught once in flight, restored in 5 files, now rule 5.7's second half), rule 5.7 green; `gofmt`, `go vet`, `go build ./...` after 1.5 (the seam files reference the new identifiers only once hand-edited).
- [x] 1.2 Config: `AlayaConfig` under `yaml:"alaya"`; both former keys rejected by name (D-A5).
- [x] 1.3 Disk: `alaya.DataDir` — `khosha/` else `chitta/` renamed to `alaya/`; `LegacyDirs` reports every leftover with its database file's date for the neutral log line (D-A3).
- [x] 1.4 Graph schema v4: `AlayaMeta` in `schema.cypher`; the legacy probe over `KhoshaMeta` then `ChittaMeta`; the rename first; a surviving second legacy table folded in (existing keys kept) and dropped; the fallback; `schemaVersion = "4"` (D-A4, G1 F-3); the v1 → v2 migration's index-drop tolerance matches the engine's real words — a true v1 database (no indexes, `DOUBLE[]` column) migrates (G2 P2-5, a latent bug found by the column-faithful fixture).
- [x] 1.5 Gates rule 5.7 guards both retired names (the allow-list is the inventory of D-A6; the dead `rename-chitta-khosha/` entry dropped) AND flags the mangled change name anywhere outside the archives, this change, the rule texts and the handoff (G1 F-1).

## 2. Tests

- [x] 2.1 Config: `khosha:` → the rename error; `chitta:` → the same; a former key with `alaya:` → the error; `alaya:` loads (4 subtests).
- [x] 2.2 DataDir: `khosha/` → `alaya/`; `chitta/` → `alaya/` (no `khosha/`); both legacy present → `khosha/` taken, `chitta/` left and reported with its db's date; `alaya/` present → untouched and the leftover reported; a fresh home names `alaya/` and creates nothing.
- [x] 2.3 Ladybug (real driver, gated, fatal on open failure): a v3 database (`KhoshaMeta`), a v2 one (`ChittaMeta`) AND a v1 one (its marker in `ChittaMeta`, Memory rebuilt by the v1 → v2 migration) open at v4 with every row in `AlayaMeta`, the recorded dimension kept (768 refused with 384), the record and the marker intact with its value; the three pairs with two tables present (`AlayaMeta`+`KhoshaMeta`, `AlayaMeta`+`ChittaMeta`, `KhoshaMeta`+`ChittaMeta`): no legacy table remains and the more recent table's value wins for a shared key; the composed proof (a real `khosha/db` layout renamed then opened).
- [x] 2.4 The one-off proof on a COPY of the operator's real database (v3): 25 / 1,049 / 83 / 69 / 110 identical before and after, 23 markers carried, version 3 → 4.
- [x] 2.5 The suites: `go test -race ./...`, `task test:alaya:ladybug`, `task test:alaya:recall` (nDCG@10 0.829), the conformance suite, `pnpm check`.

## 3. Docs

- [x] 3.1 The constitution's rule 1; `backend/AGENTS.md`; `alaya/AGENTS.md` — the swept file carried a one-generation truth under the new name (G1 F-4): the DataDir entry (now both legacy names + `LegacyDirs`), "schema v3" → v4 in two places, the meta table line; `internal/ladybug/AGENTS.md` (the probe over both tables, v4); `cmd/zbotd/AGENTS.md` (the leftover log line); the other package AGENTS.md files; `docs/product/product-context.md`; `docs/development/{cli,go-rules}.md`; the four dated records' note → "Chitta → Khosha → Alaya".
- [x] 3.2 Rule 5.7 proven both ways for both names (each planted in a non-seam file fails the gate).

## 4. Gates

- [x] 4.1 Lint, gates, the reviews (G1 plan, G2 DoD) folded; findings.md.
- [x] 4.2 `task verify` (stack stopped, restarted after) exit 0 on the settled tree; signoff.md; archive; the handoff.
