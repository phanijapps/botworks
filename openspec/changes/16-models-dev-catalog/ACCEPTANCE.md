# Acceptance — 16-models-dev-catalog

Exactly five, each a command. Each FAILED on `main` before implementation
(recorded below); each must pass on the branch; the one-shot must print
`ALL ACS MET`. No test dials a provider or fetches the snapshot. Every Go
step greps its PASS lines: `go test` exits 0 on "no tests to run", so an
exit code proves nothing.

- [ ] **AC1 — The snapshot is pinned, trimmed, reproducible and
  measured.** The bundle and its provenance are committed; the digest,
  reproducibility, boundary and measured-facts tests pass.

```bash
[ -f shards/engine/modelsdev/bundle/models.dev.json.gz ] && [ -f shards/engine/modelsdev/bundle/meta.json ] \
&& ( cd shards/engine && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestBundleDigestMatchesMeta|TestBundleIsReproducible|TestIndexAnswersTheMeasuredFacts|TestSnapshotBoundary' ./modelsdev/ >/tmp/ac16-1.log 2>&1 ) \
&& ( for t in TestBundleDigestMatchesMeta TestBundleIsReproducible TestIndexAnswersTheMeasuredFacts TestSnapshotBoundary; do grep -q "^--- PASS: $t" /tmp/ac16-1.log || exit 1; done ) && echo "AC1 MET"
```

- [ ] **AC2 — Identity is the configured provider's binding.** Exact
  URL, host order, explicit id, never a local host, the api-less vendor
  table pinned; a cross match never claims bound scope and never
  undercuts the run floor.

```bash
( cd shards/engine && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestBindIsProviderQualified|TestHostTableCoversEveryApilessVendor|TestLookupNeverPromotesCrossToBound|TestCrossMinimumBelowTheFloorIsUnknown' ./modelsdev/ >/tmp/ac16-2.log 2>&1 ) \
&& ( for t in TestBindIsProviderQualified TestHostTableCoversEveryApilessVendor TestLookupNeverPromotesCrossToBound TestCrossMinimumBelowTheFloorIsUnknown; do grep -q "^--- PASS: $t" /tmp/ac16-2.log || exit 1; done ) && echo "AC2 MET"
```

- [ ] **AC3 — One chain, facts carried and not routed on, effort and
  max output from data.** The order holds step by step; the residual
  table keeps only ids the catalog lacks and the removed rows still
  resolve; enrichment never touches a routing input; a non-Ollama model
  is still refused; the hand-coded effort rule is gone.

```bash
( cd shards/engine && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestResolveChainOrder|TestResidualTableStaysLocal|TestRemovedRowsStillResolve|TestEnrichmentCarriesFactsAndStampsNoFingerprint' ./providers/ >/tmp/ac16-3a.log 2>&1 ) \
&& ( cd shards/engine && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestANonOllamaModelIsStillRefusedUntilSelectionLands|TestTierNeverComesFromTheSnapshot' ./modelrouting/ >/tmp/ac16-3b.log 2>&1 ) \
&& ( cd shards/engine && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestEffortFollowsTheSnapshot|TestAnalystAsksForTheOutputLimit' ./intent/ >/tmp/ac16-3c.log 2>&1 ) \
&& ( for t in TestResolveChainOrder TestResidualTableStaysLocal TestRemovedRowsStillResolve TestEnrichmentCarriesFactsAndStampsNoFingerprint; do grep -q "^--- PASS: $t" /tmp/ac16-3a.log || exit 1; done ) \
&& grep -q '^--- PASS: TestANonOllamaModelIsStillRefusedUntilSelectionLands' /tmp/ac16-3b.log && grep -q '^--- PASS: TestTierNeverComesFromTheSnapshot' /tmp/ac16-3b.log \
&& ( for t in TestEffortFollowsTheSnapshot TestAnalystAsksForTheOutputLimit; do grep -q "^--- PASS: $t" /tmp/ac16-3c.log || exit 1; done ) \
&& ! grep -q 'lowEffortReasoning' shards/engine/intent/analyzer.go \
&& ! awk '/^var builtinLimits = \[\]limitEntry\{/{p=1} p{print} /^\}/{if(p) exit}' shards/engine/providers/limits.go | grep -q '"glm-' && echo "AC3 MET"
```

- [ ] **AC4 — The refresh is explicit, opt-in and offline-safe, and the
  contract says so.** Zero snapshot requests through boot, listing, a
  provider refresh and a run; the endpoint fetches once per call and
  reports each outcome; a refreshed snapshot re-resolves catalogued
  models with no provider traffic; the contract carries the operation,
  the sources, and no inline copy of the old enum.

```bash
( cd shards/engine && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestRefreshedSnapshotReResolvesCataloguedModelsWithoutProviderTraffic' ./providers/ >/tmp/ac16-4a.log 2>&1 ) \
&& ( cd daemon && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestCatalogRefreshIsExplicitAndOfflineSafe|TestListModelsCarriesCatalogFacts' ./server/ >/tmp/ac16-4b.log 2>&1 ) \
&& ( cd daemon && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestNoSnapshotRequestThroughBootListProviderRefreshAndRun|TestAgentEffortNotListedWarns|TestUnknownCatalogBindingWarnsAtBoot' ./boot/ >/tmp/ac16-4c.log 2>&1 ) \
&& grep -q '^--- PASS: TestRefreshedSnapshotReResolvesCataloguedModelsWithoutProviderTraffic' /tmp/ac16-4a.log \
&& ( for t in TestCatalogRefreshIsExplicitAndOfflineSafe TestListModelsCarriesCatalogFacts; do grep -q "^--- PASS: $t" /tmp/ac16-4b.log || exit 1; done ) \
&& ( for t in TestNoSnapshotRequestThroughBootListProviderRefreshAndRun TestAgentEffortNotListedWarns TestUnknownCatalogBindingWarnsAtBoot; do grep -q "^--- PASS: $t" /tmp/ac16-4c.log || exit 1; done ) \
&& grep -q 'catalog-min' contracts/openapi.yaml && grep -q '/api/models/catalog/refresh' contracts/openapi.yaml \
&& [ "$(grep -c 'enum: \[ollama, table, fallback\]' contracts/openapi.yaml)" -eq 0 ] && echo "AC4 MET"
```

- [ ] **AC5 — The record.** The constitution names its one exception
  and the test that holds it; the package docs say what changed and no
  doc says "32k"; Settings shows provenance, refresh on click only and
  every label; specs validate; `task verify` is green as a contract
  change (its log kept).

```bash
grep -q 'models.dev' AGENTS.md && grep -q 'TestNoSnapshotRequestThroughBootListProviderRefreshAndRun' AGENTS.md \
&& grep -q 'models.dev' shards/engine/providers/AGENTS.md && [ -f shards/engine/modelsdev/AGENTS.md ] \
&& grep -q 'modelsdev' shards/engine/AGENTS.md && ! grep -q '32k' shards/engine/intent/AGENTS.md \
&& ( cd agent-jk/ui && CI=1 pnpm exec playwright test tests/model-metadata.spec.ts >/tmp/ac16-5.log 2>&1 ) \
&& grep -qE '^\s+[0-9]+ passed' /tmp/ac16-5.log && ! grep -qE '^\s+[0-9]+ (failed|flaky)' /tmp/ac16-5.log \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate 16-models-dev-catalog 2>&1 | grep -q 'is valid' ) \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate --all 2>&1 | grep -q ' 0 failed' ) \
&& ( CONTRACT_CHANGE=1 task verify >/tmp/ac16-verify.log 2>&1 ) && echo "AC5 MET"
```

One-shot (from the repo root):
```bash
export CGO_ENABLED=1 GOWORK=off PATH="$HOME/go/bin:$PATH"
[ -f shards/engine/modelsdev/bundle/models.dev.json.gz ] && [ -f shards/engine/modelsdev/bundle/meta.json ] \
&& ( cd shards/engine && go test -count=1 -v -run 'TestBundleDigestMatchesMeta|TestBundleIsReproducible|TestIndexAnswersTheMeasuredFacts|TestSnapshotBoundary' ./modelsdev/ >/tmp/ac16-1.log 2>&1 ) \
&& ( for t in TestBundleDigestMatchesMeta TestBundleIsReproducible TestIndexAnswersTheMeasuredFacts TestSnapshotBoundary; do grep -q "^--- PASS: $t" /tmp/ac16-1.log || exit 1; done ) \
&& ( cd shards/engine && go test -count=1 -v -run 'TestBindIsProviderQualified|TestHostTableCoversEveryApilessVendor|TestLookupNeverPromotesCrossToBound|TestCrossMinimumBelowTheFloorIsUnknown' ./modelsdev/ >/tmp/ac16-2.log 2>&1 ) \
&& ( for t in TestBindIsProviderQualified TestHostTableCoversEveryApilessVendor TestLookupNeverPromotesCrossToBound TestCrossMinimumBelowTheFloorIsUnknown; do grep -q "^--- PASS: $t" /tmp/ac16-2.log || exit 1; done ) \
&& ( cd shards/engine && go test -count=1 -v -run 'TestResolveChainOrder|TestResidualTableStaysLocal|TestRemovedRowsStillResolve|TestEnrichmentCarriesFactsAndStampsNoFingerprint' ./providers/ >/tmp/ac16-3a.log 2>&1 ) \
&& ( cd shards/engine && go test -count=1 -v -run 'TestANonOllamaModelIsStillRefusedUntilSelectionLands|TestTierNeverComesFromTheSnapshot' ./modelrouting/ >/tmp/ac16-3b.log 2>&1 ) \
&& ( cd shards/engine && go test -count=1 -v -run 'TestEffortFollowsTheSnapshot|TestAnalystAsksForTheOutputLimit' ./intent/ >/tmp/ac16-3c.log 2>&1 ) \
&& ( for t in TestResolveChainOrder TestResidualTableStaysLocal TestRemovedRowsStillResolve TestEnrichmentCarriesFactsAndStampsNoFingerprint; do grep -q "^--- PASS: $t" /tmp/ac16-3a.log || exit 1; done ) \
&& grep -q '^--- PASS: TestANonOllamaModelIsStillRefusedUntilSelectionLands' /tmp/ac16-3b.log && grep -q '^--- PASS: TestTierNeverComesFromTheSnapshot' /tmp/ac16-3b.log \
&& ( for t in TestEffortFollowsTheSnapshot TestAnalystAsksForTheOutputLimit; do grep -q "^--- PASS: $t" /tmp/ac16-3c.log || exit 1; done ) \
&& ! grep -q 'lowEffortReasoning' shards/engine/intent/analyzer.go \
&& ! awk '/^var builtinLimits = \[\]limitEntry\{/{p=1} p{print} /^\}/{if(p) exit}' shards/engine/providers/limits.go | grep -q '"glm-' \
&& ( cd shards/engine && go test -count=1 -v -run 'TestRefreshedSnapshotReResolvesCataloguedModelsWithoutProviderTraffic' ./providers/ >/tmp/ac16-4a.log 2>&1 ) \
&& ( cd daemon && go test -count=1 -v -run 'TestCatalogRefreshIsExplicitAndOfflineSafe|TestListModelsCarriesCatalogFacts' ./server/ >/tmp/ac16-4b.log 2>&1 ) \
&& ( cd daemon && go test -count=1 -v -run 'TestNoSnapshotRequestThroughBootListProviderRefreshAndRun|TestAgentEffortNotListedWarns|TestUnknownCatalogBindingWarnsAtBoot' ./boot/ >/tmp/ac16-4c.log 2>&1 ) \
&& grep -q '^--- PASS: TestRefreshedSnapshotReResolvesCataloguedModelsWithoutProviderTraffic' /tmp/ac16-4a.log \
&& ( for t in TestCatalogRefreshIsExplicitAndOfflineSafe TestListModelsCarriesCatalogFacts; do grep -q "^--- PASS: $t" /tmp/ac16-4b.log || exit 1; done ) \
&& ( for t in TestNoSnapshotRequestThroughBootListProviderRefreshAndRun TestAgentEffortNotListedWarns TestUnknownCatalogBindingWarnsAtBoot; do grep -q "^--- PASS: $t" /tmp/ac16-4c.log || exit 1; done ) \
&& grep -q 'catalog-min' contracts/openapi.yaml && grep -q '/api/models/catalog/refresh' contracts/openapi.yaml \
&& [ "$(grep -c 'enum: \[ollama, table, fallback\]' contracts/openapi.yaml)" -eq 0 ] \
&& grep -q 'models.dev' AGENTS.md && grep -q 'TestNoSnapshotRequestThroughBootListProviderRefreshAndRun' AGENTS.md \
&& grep -q 'models.dev' shards/engine/providers/AGENTS.md && [ -f shards/engine/modelsdev/AGENTS.md ] \
&& grep -q 'modelsdev' shards/engine/AGENTS.md && ! grep -q '32k' shards/engine/intent/AGENTS.md \
&& ( cd agent-jk/ui && CI=1 pnpm exec playwright test tests/model-metadata.spec.ts >/tmp/ac16-5.log 2>&1 ) \
&& grep -qE '^\s+[0-9]+ passed' /tmp/ac16-5.log && ! grep -qE '^\s+[0-9]+ (failed|flaky)' /tmp/ac16-5.log \
&& openspec validate 16-models-dev-catalog 2>&1 | grep -q 'is valid' \
&& openspec validate --all 2>&1 | grep -q ' 0 failed' \
&& ( CONTRACT_CHANGE=1 task verify >/tmp/ac16-verify.log 2>&1 ) && echo "ALL ACS MET"
```

## Verified to FAIL (2026-12-07, `main` @ `b122d92`, before implementation)

Each command above was extracted from this file and run against `main`
verbatim; every one exited 1:

- **AC1** — no `shards/engine/modelsdev/bundle/models.dev.json.gz`.
- **AC2** — `go test ./modelsdev/` → `FAIL ./modelsdev [setup failed]`
  (no such package); no PASS lines.
- **AC3** — the three `go test` runs exit 0 with `testing: warning: no
  tests to run`, **0 PASS lines** (first missing: `TestResolveChainOrder`);
  `lowEffortReasoning` still has 3 references in `intent/analyzer.go`;
  `builtinLimits` still holds **15** `glm-` rows.
- **AC4** — 0 PASS lines in all three packages;
  `contracts/openapi.yaml` mentions `catalog-min` 0 times, the refresh
  operation 0 times, and still carries **3** inline copies of
  `enum: [ollama, table, fallback]`.
- **AC5** — dies at its first clause: `AGENTS.md` does not mention
  `models.dev`; `shards/engine/intent/AGENTS.md` still says "32k" (1
  line); `shards/engine/modelsdev/AGENTS.md` is absent.

Corrected during implementation (2026-12-07) and re-run against
`main`: AC2's host-table test is `TestHostTableCoversEveryApilessVendor`
(the code had it as `ApiLess` — renamed to the approved name); AC3's
`TestTierNeverComesFromTheSnapshot` needs routing's types and lives in
`modelrouting`, so it runs there — on `main` both corrected commands
still exit 1 (0 PASS lines; 3 `lowEffortReasoning` references), on the
branch both print MET.

(The first-draft commands of 2026-12-07 were also run and failed: AC1 at
the missing bundle, AC2 at the missing package, AC3/AC4 at missing PASS
lines with 28 hand rows, AC5 at the first `grep`. The review round
rewrote the commands; the record above is for the current ones.)

## Review round (2026-12-07, implementation at `42619d8`)

`zbot-reviewer`, read-only, over the implementation: **0 P0, 2 P1,
22 P2**; verdict "not mergeable as is". Both P1s were re-verified by
running before anything was changed:

- **5.1** — `catalogBindingWarnings` had no production caller: the spec's
  "the warning is reported" was unmet and its test passed against
  nothing (`grep` for callers: the definition alone). Fixed in `da13be5`:
  reported at mount and on every snapshot change; the test now checks
  the call sites in `boot.go`.
- **2.1** — a URL's query leaked into the persisted provenance (run:
  `PROVENANCE SOURCE = "…/api.json?token=SECRET-TOKEN"`) and the
  config-load error quoted the raw URL. Fixed: scheme, host, path only.

P2s fixed in the same commit: 2.2 (a redirect refused even with a
permissive injected client), 2.3 (the cache validated like a document —
a null entry was a panic at first read), 2.4 (no body character, no
server reason phrase in errors), 2.5 (a broken pin is logged and reads
as origin `none`, no digest — the contract says so now), 4.1 (both
warnings re-run when the snapshot changes), 5.2 (Create validates the
catalog name), 5.3 (effort levels bounded), 6.1 (fetched vs current, the
304 note), 6.2 (the live region is the outcome line), 6.4 (a broken pin
is said, not shown as nothing), 6.5 (create omits / edit clears, tested),
7.1 (the valve test fails instead of skipping), 7.2 (the body-leak test
checks the body), 9.1–9.4 (stale comments, duplicated paragraphs, the
table bound).

P2s recorded, not fixed, with the reason:

- **6.3** — the spec said "smallest of N vendors"; the contract carries
  no match count. The spec delta now says "the smallest the catalog
  publishes" rather than growing the contract for a label.
- **6.6** — the readonly "Catalog vendor" field shows the pseudo-value
  "by address" (announced as its value). A presentation nit for the next
  UI pass; the hint beside it says what it means.
- **4.2** — the registry-change path of the effort watcher has no test:
  agent entries have no mutation API, so only the filesystem watcher can
  produce that change, and the registry's own tests cover the feed.
- **2.6** — a cache-write failure after a good fetch answers 502
  `catalog_unreachable` with the error's text (the server has no logger
  to log it with).

## The one-shot (2026-12-07, `4d3d247`)

**`ALL ACS MET`, exit 0, ~14 min.** `task verify` inside it: 269 Playwright
tests, both WebKitGTK parity tests, every module under `-race`, both
conformance runs, hygiene with the ratchet flat (deadcode 0, over-budget
0, nolint 110). AC1–AC4 were MET on every attempt below too; each attempt
died inside verify, and each death was a finding:

1. **A bodyless POST needs the JSON content type.** The CLI-driven
   conformance answered the new scenario 415, not 404: the daemon's
   mutation guard requires a JSON content type on every non-GET, and a
   POST with no body sends none. The suite already had the answer
   (`jsonContentType`, the RequestEditorFn for bodyless mutations); the
   scenario now uses it (`bf82013`). No contract change — the operation
   has no body by design.
2. **The web client can exercise the scenario, so it is not CLI-only.**
   A unit test pins the CLI-only set to what the web client cannot
   call; it can call the refresh (the button). Both clients, a tagged
   Playwright test, and no literal colour in my CSS (`22fc7ed`).
3. **A pre-existing Work-tab test race** (`delegation-tools.spec.ts:159`,
   reproduced on main, 1 of 4): the turns are a native exclusive
   accordion whose `open` is re-applied on every replay update, so the
   test's "open every turn" closed the delegation's turn again by
   timing. Fixed with the pattern the handoff test documents — open and
   click in one retried step (`38f6ba8`).
4. **Six specs read the operator's live daemon.** They imported `test`
   straight from Playwright and skipped the shared fixture that answers
   `/api/ui/preferences` hermetically; their unmocked request went
   through the dev proxy to the live daemon, and when the operator
   collapsed the sidebar five session-panel tests timed out on the rail
   layout. Worse than a false failure: a PUT let through that way writes
   test residue into `~/.zbot/config/ui.yaml`. All six now use the
   helpers (`4d3d247`); 32 of 32 with the sidebar collapsed.

Also on the way: the parity tests wait for Xvfb's socket before GTK
initialises against it (`3d4c435`) — the third attempt's first WebKitGTK
session aborted in `wk_new` right after the display number arrived; the
same test passed three times standalone, and the wait is correct either
way.
