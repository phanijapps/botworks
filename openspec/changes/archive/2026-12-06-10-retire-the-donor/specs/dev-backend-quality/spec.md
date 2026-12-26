# dev-backend-quality

## REMOVED Requirements

### Requirement: Backend engineering rules document

It required a backend rules document, a green-backend-suite floor and an `internal/` coverage report. Its subject — the donor's `backend/` tree — is gone; the one tree's rules are `docs/development/go-rules.md`, its suites are `task test:*` and its coverage report is `task gates`. The spec is removed with the tree it governed.
### Requirement: Green backend test suite with an engine-seam floor

The donor's test suite and its engine-seam floor left with the donor. The one tree's suites (`test:zh`, `test:shards`, `test:daemon`, `test:agent-jk`, `test:cli`) are the floor now, and the engine seam is enforced by gates 6.x rather than by a report.
### Requirement: Per-package documentation completeness

It measured `AGENTS.md` coverage under `backend/internal/`. The one tree's coverage is gates rule 5.2 over zh, shards, daemon and agent-jk (every package directory carries one).
### Requirement: Behavior preservation for organization refactors

It governed refactors of the donor's tree during its lifetime; that tree is gone and no further refactor of it can happen. Behavior preservation for the one tree is the two conformance runs (`test:conformance`, `test:conformance:product`).
