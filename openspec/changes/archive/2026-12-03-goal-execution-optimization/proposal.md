# Goal execution optimization

## Why

The observed multi-claim research run issued three supposedly parallel delegations, but they ran one after another, inherited the orchestrator's model, and spent long periods in repeated retrieval and oversized contexts. Karta needs observable, bounded, goal-directed execution across research and other agent work without sacrificing evidence quality or local-first ownership.

## What Changes

- Expose live, attributed time, token and budget telemetry, including queued work and unknown values.
- Complete the earlier intent-contract-v2 plan slice: an observable goal plan with dependencies, acceptance criteria and step lifecycle, without introducing a second competing task vocabulary.
- Bound individual retrieval attempts and steer slow goal and child work toward the remaining acceptance criteria. Do not terminate a model call or agent solely because an elapsed-time threshold was reached; honor explicit user cancellation and explicitly requested limits.
- Replace the implemented default three-minute model-call timeout with progress-aware, goal-preserving steering; report provider wait honestly and do not replay side effects or switch providers silently.
- Coordinate with `preserve-research-session-intent` so steering and continuation retain the original goal and explicit constraints.
- Implement bounded parallel execution for independent delegations with safe attribution, cancellation, ordering, host state and ward-file coordination.
- Implement host-validated per-role model routing using explicit configuration first, then the intent assignment, then existing fallback; show the actual choice and reason.
- Reduce accumulated context, reuse authorized session-local sources with provenance, and show provisional evidence as it arrives. Complete the previously deferred shared-feed-backed handoff transition while preserving its access rules.
- Integrate with `recover-research-synthesis` rather than duplicating its blank-handoff, capability validation and synthesis-only recovery work.
- Evaluate quality, latency, token usage, and cost together on offline reproducible scenarios; do not optimize away required evidence.

## Capabilities

### Modified Capabilities

- `agent-engine`: observable goal plans, budgets, phase telemetry, retrieval and context efficiency, and incremental outcomes.
- `engine-delegation`: bounded parallel children with safe isolation and truthful lifecycle.
- `intent-analysis`: validated job-appropriate model assignments and observable precedence.

## Impact

The daemon contract and generated clients, engine adapter and eventbus, execution state, session UI and local agent configuration surfaces may change. No existing session is replayed automatically and no provider or model is hardcoded; user-pinned choices, explicit tool restrictions, and local-only boundaries remain authoritative. The changes are staged into independently verified slices in `tasks.md`.
