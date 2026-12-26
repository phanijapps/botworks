## Why

A delegated India fact-check produced four drafts without a single search, then the parent ran out of input context before synthesis. Runtime completion currently looks too much like evidence-backed completion. Karta should make tool availability and the quality of the handoff visible without inserting whole reports into the parent prompt.

## What Changes

- Inherit the immediate parent's permitted tool plane by default; explicit child allowlists only narrow it. Correct the shipped research example; do not silently change user-authored empty allowlists.
- Return bounded structured JSON containing execution status, task outcome, actual model, summary and optional scoped full-response reference, advisory next steps, and artifact receipts. Preserve full responses locally even for children with no file tools.
- Reuse the existing delegation call and scoped reader. Surface the handoff and model in Timeline live and replay. A missing capability, unverified answer, or unknown model stays visible rather than being inferred away.

This first slice does not introduce a request schema, new programmatic tool runner, parallel scheduler, enforced workflow graph, or synthesis-only resume. Budget-aware synthesis and recovery follow in a separate slice; this one supplies their durable inputs.

## Capabilities

### New Capabilities
- `delegation-handoff`: Return-only JSON handoff, scoped response reference, and evidence-aware outcomes.

### Modified Capabilities
- `engine-delegation`: Narrow tool inheritance and merge structured handoffs with existing ward receipts and stop-hook behavior.

## Impact

Engine adapter, registry examples, existing SQLite delegation projections and reader, Timeline contract and UI. Depends on the local `bound-delegation-context` change; do not duplicate that change's persistence or range reads. No installed configuration changes or reruns are required to develop or test the proposal.
