# Acceptance Criteria — 01-compose-plane

Run from the repository root after the last task. Done = all five pass.

- [ ] **AC1 — Pure and green.** `cd zh && go test -race -count=50 -timeout 600s ./...` → `ok`, and `go vet ./...` → clean.
- [ ] **AC2 — No dead code.** `cd zh && go run golang.org/x/tools/cmd/deadcode@latest -test ./... | grep -c unreachable` → `0`.
- [ ] **AC3 — The contract is complete enough to plug into.** `grep -c "^func Test" zh/compose/*_test.go | awk -F: '{s+=$2} END{print s}'` ≥ 25, and these test names exist: `TestRecoveryExactness`, `TestDrainBeforeWithdraw`, `TestQuiescence`, `TestCommittedView*`, `TestFailureIsSticky*`.
- [ ] **AC4 — Nothing speculative.** `! grep -rnE "func (Register|Boot|Reconcile|Discover)\(|type Wire\[|Deps\[" zh/compose/` succeeds (none of the deferred primitives exist).
- [ ] **AC5 — The old tree is untouched.** `git diff <base>..HEAD --stat -- backend/` is empty.

One-shot:
```bash
cd zh && go test -race -count=50 -timeout 600s ./... >/dev/null && go vet ./... && \
[ "$(go run golang.org/x/tools/cmd/deadcode@latest -test ./... | grep -c unreachable)" = 0 ] && cd .. && \
! grep -rnE "func (Register|Boot|Reconcile|Discover)\(|type Wire\[|Deps\[" zh/compose/ && \
[ -z "$(git diff $(git merge-base HEAD origin/main)..HEAD --stat -- backend/)" ] && echo "ALL ACS MET"
```
