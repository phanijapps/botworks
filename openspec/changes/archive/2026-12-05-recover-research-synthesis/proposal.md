## Why

The latest India research run produced two zero-tool handoffs labeled `SUCCEEDED`, one with no answer text. The parent requested 14,000-byte reads against a 4,096-byte maximum, then stopped 77 estimated input tokens over budget before synthesis. Bounded handoffs preserved the local evidence but did not recover the run.

## What Changes

- Make empty or reasoning-only child answers non-success; bound supported child generation and surface trustworthy completion reasons. Preserve explicit tool denial and verify that configured research requirements are enforced.
- Clamp positive oversized delegation reads to one safe chunk, preserve reference scope and hooks, and advertise how to continue.
- On full-request overflow, fail locally with a typed, attributed outcome that names the limiting component and keeps prior work. The **single bounded reclaim pass** that runs before this guard is owned by `retain-session-history-through-compaction`; this change does not add a second recovery path and does not replay completed tools or retry a rejected provider request.
- Allow an explicit synthesis-only retry from durable, approved evidence tied to the selected failed execution, and identify what is missing. The retry invokes no research tools, no delegates, and no history or delegation readers.

## Capabilities

### Modified Capabilities
- `engine-delegation`: Honest outcomes and forgiving, bounded response reads.
- `agent-engine`: Typed local-overflow outcome and explicit synthesis-only continuation, as added requirements beside the budget requirement that `retain-session-history-through-compaction` modifies.

## Impact

Depends on the local `structured-delegation-handoff` and `bound-delegation-context` slices, and on `retain-session-history-through-compaction` for the reclaim pass itself. Touches engine adapter, compaction policy, local recovery data, and the contract and UI where needed for the retry action. No change to `tools: []` semantics, no new delegation request schema, and no generic provider HTTP-error retry. Installed agent corrections are separate from repo changes and must not silently rewrite other agents.
