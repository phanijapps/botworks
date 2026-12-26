# Proposal

## Why

Delegated research and context recovery are only partly complete: some successful handoffs fall back to compact receipts, while source and hook authorization cannot yet be proved in every path. The old optimization change became too broad to finish and verify as one unit.

## What Changes

- Finish delivery of complete authorized child write-ups and relevant evidence to the parent in both engine loops, including parallel and nested work, continuation and replay.
- Bind tool, source, recipient and hook authorization to the actual dispatch and the precise evidence disclosed; stop with a useful explanation when proof is unavailable.
- Preserve exact user instructions and source evidence during compaction; if the complete request cannot fit, stop without replaying completed work.
- Distinguish failed or refused work from a successful result whose evidence cannot be authorized. Preserve compact Timeline receipts and child privacy.
- Replace optional or silent compact-only fallback with explicit, tested outcomes; complete review and end-to-end verification.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `engine-delegation`: complete and authorize child-to-parent handoffs, hook review, and continuation.
- `agent-engine`: retain required evidence and instructions across compaction and model admission.

## Impact

Primarily `backend/internal/engine/eino`, `backend/internal/store`, `backend/internal/compaction`, and provider/registry admission seams. Existing API and event contracts change only if implementation requires it; update the OpenAPI contract first if so. No data migration or network service is implied. This change takes over the uncompleted delegation/compaction portion of `goal-execution-optimization` task 6.2; its existing partial implementation is not proof of completion.
