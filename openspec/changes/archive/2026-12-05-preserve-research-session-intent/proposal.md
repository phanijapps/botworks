# Proposal

## Why

A follow-up in a research session is treated as a fresh goal, so it can trigger another analyst call and replace the displayed task analysis with the follow-up, a bypass, or a failure. The first decision is still in the Timeline, but neither the active session state nor the new run reliably carries it as the session's original purpose.

## What Changes

- Give each research session a durable original goal and, when available, its original successful intent analysis; preserve the provenance and distinguish an unavailable analysis from a fabricated one.
- Ensure the first substantive research request is not incorrectly bypassed as trivial: audit the actual admission/router inputs and bypass reasons, fix misclassification, and make the resulting analysis or truthful failure observable.
- Carry the original goal, constraints and current acceptance criteria into progress-aware steering of slow work, without restarting intent analysis or treating elapsed time as failure. Coordinate with `goal-execution-optimization`.
- Treat an ordinary message sent after a research run as a continuation of that session by default: carry the original goal and trusted intent as bounded context alongside the new instruction, without another intent-model call solely for the continuation.
- Keep the latest per-run analysis/status and audit trail separate from the original session intent. A bypass or failure must not overwrite the session's original intent; reconnect and restart restore both accurately.
- Show the session's original intent and the current run's state distinctly, including when analysis was unavailable. A user starts a separate research session for an unrelated goal; automatic topic detection and automatic intent replacement are outside this slice.
- Revalidate any resources actually used against current policy. Do not replay original plan steps, stale model assignments, tool calls, or completed research. Existing running-session steering, budget extension, and synthesis-only recovery retain their separate semantics.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `intent-analysis`: separate durable original session intent from per-run analysis and define continuation, legacy recovery, prompt, and UI behavior.
- `api-contract`: add backward-compatible session intent state and provenance while preserving the existing latest-analysis field.

## Impact

The intent wrapper, research send path, SQLite session/attempt storage, session-state endpoint and generated Go/TypeScript clients, Svelte session store and Task Analysis surface, tests, and product/architecture documentation change. Existing sessions and event history are preserved; no network service or live model is required by unit tests. This changes the existing specification that every nontrivial root run receives a new analysis and that the latest terminal event is the only analysis shown.
