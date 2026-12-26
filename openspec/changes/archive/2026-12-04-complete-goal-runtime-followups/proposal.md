# Proposal

## Why

Closing `goal-execution-optimization` must not hide its unfinished slow-work steering, limits and evidence-review tasks. These are separate from delegation/compaction and need their own trackable completion and verification.

## What Changes

- Finish non-terminating observation, truthful queued/delivered steering and cancellation-aware streaming.
- Audit implicit time/work limits and integrate steering with the saved original intent.
- Complete evidence-review provenance and steering chronology; exclude unprovable legacy sources.
- Re-run integrated review and verification after implementation.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `agent-engine`: goal observation, evidence review and safe continuation.
- `engine-delegation`: slow child work and steering at safe boundaries.

## Impact

Backend engine, shared chat transport, review admission, contracts and frontend event rendering as needed. This carries forward old tasks 2.5, 2.6, 2.7, 2.8, 4.4 and applicable final verification; it does not claim they are complete. Intent preservation has a separate active change and must be coordinated rather than duplicated.
