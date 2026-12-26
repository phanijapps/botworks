# Acceptance Criteria — 02-kernel-domain

- [ ] **AC1 — Pure.** `cd zh && go test -count=1 -run TestPurity ./domain/ ./compose/` → `ok` — the purity tests (first-path-segment rule, tests included) are the check; a shell grep on `go list` misfires on `pkg.test` and versioned stdlib paths.
- [ ] **AC2 — Green.** `cd zh && go test -race -count=20 ./... && go vet ./...` → ok.
- [ ] **AC3 — Copied by reference, measured — at THIS change's close.** `wc -l zh/domain/*.go | tail -1` is **under 1,600 LOC** (donor 2,531) AND `deadcode -test ./...` over `zh/` reports 0. *Amended 2026-12-05:* the ceiling was set before the closure was measured; the tools shard's real closure is ~300 LOC. The ceiling stands as the gate (it catches over-copying); the measured number is the finding. Later proposals grow `zh/domain` only by what their shard names, each with its own deadcode-0 check.
- [ ] **AC4 — Nothing ahead of demand.** `ls zh/` shows exactly `compose`, `domain` (and `go.mod`) — no `eventbus`, no store/registry/providers/config. *Amended 2026-12-05:* the original listed `eventbus` on the assumption the tools shard needs it; measured, it imports nothing from the bus. The bus is copied by 05, when the engine publishes to it. Adding it now to match the old text would be the exact over-copy this AC exists to prevent.
- [ ] **AC5 — Old tree untouched.** `git diff <base>..HEAD --stat -- backend/` empty.

One-shot:
```bash
cd zh && go test -count=1 -run TestPurity ./domain/ ./compose/ >/dev/null && go test -race -count=20 ./... >/dev/null && go vet ./... && \
[ "$(wc -l domain/*.go | tail -1 | awk '{print $1}')" -lt 1600 ] && [ "$(go run golang.org/x/tools/cmd/deadcode@latest -test ./... | grep -c unreachable)" = 0 ] && cd .. && \
[ "$(ls zh | grep -v go.mod | sort | tr '\n' ' ')" = "compose domain " ] && [ -z "$(git diff $(git merge-base HEAD origin/main)..HEAD --stat -- backend/)" ] && echo "ALL ACS MET"
```
