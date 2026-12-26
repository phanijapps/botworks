# Acceptance Criteria — 04-shard-memory

- [ ] **AC1 — Boundary holds.** `cd shards/memory && ! CGO_ENABLED=1 go list -deps -test ./... | grep '^zbot/' | grep -vE '^zbot/zh(/|\.|$)|^zbot/shard/memory(/|\.|_test|\[|$)'` — the full `-test` closure (root package, sub-packages, external test package; cgo on for the driver).
- [ ] **AC2 — Green, race.** `go test -race -count=20 ./...` ok; `go vet` clean.
- [ ] **AC3 — Copied, not moved; orphan-free where reach is provable.** `deadcode -test` over the shard's own packages reports only names the **harness** calls (the composition root that a later proposal rebuilds): `SetExtensionDir`, `LegacyDirNames`, `Distiller.Run`, `IdleThreshold` — recorded in `shards/memory/AGENTS.md`. *Amended 2026-12-05:* the LOC ceiling (<6,500) was set on the assumption that a "browse/settings surface" could stay in the harness. It cannot — `Browse*` are methods on `System`, the in-memory fakes are production code four callers use, and the recall-floors harness is a gating test. The shard is the engine whole: 10,665 LOC. The ceiling was wrong; the copy is neither padded nor gutted to meet a number.
- [ ] **AC4 — Off is real.** A test proves a failed publish **closes** the opened system (asserts `Closing()`), and a test proves the embeddings piece is **active with status off** on an unprovisioned machine (no network).
- [ ] **AC5 — zh grew by exactly what the shard names, and stayed stdlib-only.** `ls zh | grep -vE 'go\.(mod|sum)' | sort | tr '\n' ' '` = `compose domain eventbus ` — `noclobber` did NOT enter (only config's dependency), and **`textutil` and `typeref` live in the SHARD, not zh** *(decided 2026-12-05 after review)*: textutil imports `golang.org/x/text`, zh is stdlib-only by constitution, and admitting "stdlib plus what we need" is how a boundary dies. Only the memory shard names them (measured), so the by-reference rule puts them there. `zh/domain` carries the **memory contract whole** and the timeline **envelope with one payload** — the engine's 29 kinds and 7 payload fields arrive with 05.
One-shot:
```bash
export CGO_ENABLED=1 && cd shards/memory && ! go list -deps -test ./... | grep '^zbot/' | grep -vE '^zbot/zh(/|\.|$)|^zbot/shard/memory(/|\.|_test|\[|$)' && go test -race -count=20 ./... >/dev/null && go vet ./... && \
[ -z "$(go run golang.org/x/tools/cmd/deadcode@latest -test ./... | grep unreachable | grep -vE 'SetExtensionDir|LegacyDirNames|Distiller.Run|IdleThreshold')" ] && cd ../.. && \
[ "$(ls zh | grep -vE "go.(mod|sum)" | sort | tr '\n' ' ')" = "compose domain eventbus " ] && echo "ALL ACS MET"
```
