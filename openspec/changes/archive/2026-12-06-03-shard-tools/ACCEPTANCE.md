# Acceptance Criteria — 03-shard-tools

- [ ] **AC1 — Boundary holds.** `cd shards/tools && ! go list -deps -test ./... | grep '^zbot/' | grep -vE '^zbot/zh(/|\.|$)|^zbot/shard/tools(/|\.|_test|\[|$)'` — nothing outside zh and itself, on the full `-test` closure (root package, sub-packages and the external test package included; this is the same allow-regex the enforcing gate uses).
- [ ] **AC2 — Green, race.** `go test -race -count=20 ./...` → ok; `go vet ./...` clean.
- [ ] **AC3 — No dead code, copied not moved.** `deadcode -test ./... | grep -c unreachable` = 0, and the shard is **under 2,000 LOC** (donor was ~3,800).
- [ ] **AC4 — Proves the thesis.** A consumer piece obtains `.Tools()` through the slot in a test file that **imports nothing from `zbot/shard/tools`**: `shards/tools/consumer_test.go` has zero import lines naming the shard — `! grep -E '^\s*_?\s*"?zbot/shard/tools' shards/tools/consumer_test.go` — and names only `zbot/zh/{compose,domain}` types (`grep -cE '"zbot/zh/(compose|domain)"' shards/tools/consumer_test.go` ≥ 2). (A doc comment may *name* the shard to say it is not imported; the ban is on imports.)
- [ ] **AC5 — Ward tools are not here.** No ward **code**: no Go file imports a ward or agent-jk package — `! grep -rnE '"zbot/[^"]*(ward|agent-jk)' --include='*.go' shards/tools/` — and no ward directory (`! ls shards/tools | grep -qi ward`). Prose may *mention* wardtools to explain its absence; the ban is on imports and directories.

One-shot:
```bash
cd shards/tools && ! go list -deps -test ./... | grep '^zbot/' | grep -vE '^zbot/zh(/|\.|$)|^zbot/shard/tools(/|\.|_test|\[|$)' && go test -race -count=20 ./... >/dev/null && go vet ./... && \
[ "$(go run golang.org/x/tools/cmd/deadcode@latest -test ./... | grep -c unreachable)" = 0 ] && [ "$(find . -name '*.go' ! -name '*_test.go' -exec cat {} + | wc -l)" -lt 2000 ] && cd ../.. && \
! ls shards/tools | grep -qi ward && ! grep -rnE '"zbot/[^"]*(ward|agent-jk)' --include='*.go' shards/tools/ && echo "ALL ACS MET"
```
