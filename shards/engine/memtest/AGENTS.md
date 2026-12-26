# engine/memtest

An in-memory `domain.MemoryStore` for the engine's tests. The intent,
recovery, and resource-index code hold the memory CONTRACT; this lets
their tests run against it without importing the memory shard
(rule 6.2).

Faithful where the engine reads it back: `Remember` stores what it is
given (kind, subject, tags, active status); `Revise` is the contract's
SUPERSEDE (old record → superseded, new → active); `Recall` is
active-only unless `IncludeSuperseded`; `History` filters (active, kind,
subject, tags), orders by created-at then id, and pages by cursor with the
contract's default limit — the semantics the resource indexer's
cursor-walking read depends on.

Non-test `.go` by Go's rule: the `intentpiece`, `recoverypiece`, and
`resourceindex` tests import it.
