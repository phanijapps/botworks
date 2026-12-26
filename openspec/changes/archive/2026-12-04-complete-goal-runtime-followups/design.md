# Design

## Context

The former optimization change records partial work and remaining risks in tasks 2.5–2.8 and 4.4. The review transport, synthesis recovery, and queue already have some waiting and persistence behavior; streaming consumer cancellation, chronology/completeness, UI semantics and integrated verification remain open.

## Goals / Non-Goals

**Goals:** Preserve the user's original goal, continue slow work without implicit elapsed-time failure, and bind independent review to authorized current evidence and intent.

**Non-Goals:** Reimplement the separate intent-preservation change or the delegated evidence/compaction change.

## Decisions

- Distinguish observation thresholds, explicit deadlines, work-count limits and cancellation. Audit legacy defaults against the user decision to steer rather than timeout; do not silently switch providers or replay work.
- Persist accepted steering and outcomes with ordered identities. Deliver only at a safe boundary and report dispatch/confirmation according to actual provider evidence. Coordinate with `preserve-research-session-intent` for authoritative intent.
- Bind review to host-issued source receipts, ward and agent policy, current instructions, and the evidence packet at admission and verdict commit. Exclude legacy records without reauthorization; never label model judgment verified.
- Make streaming consumer cancellation propagate even when a provider produces no further chunks, without blocking the reporting or delivery path.

## Risks / Trade-offs

- [Cancellation and backpressure race] → use bounded, cancellation-aware stream ownership and deterministic silent-provider tests.
- [Steering chronology or source identity cannot be proven] → fail closed on review, retain work and report an incomplete assessment.
- [Old settings treated as explicit user limits] → test compatibility and distinguish explicit configuration from inherited defaults.

## Migration Plan

Preserve existing event/config compatibility. Update `contracts/openapi.yaml` before any contract changes, regenerate clients, and record migration semantics in product and architecture documentation.
