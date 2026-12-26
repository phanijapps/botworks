## ADDED Requirements

### Requirement: Session-state events are in the SSE contract

The `post_created`, `follow_granted`, `post_reposted`, `post_pinned`, and `post_closed` timeline event kinds SHALL be defined in `contracts/openapi.yaml` before handlers, with generated Go server types and TypeScript client bindings regenerated, and live and replayed frames SHALL carry the same shape and execution attribution.

#### Scenario: A client receives a repost on live and replay
- **WHEN** a repost is emitted live and the same session is later replayed from the Timeline
- **THEN** both frames validate against the generated `post_reposted` schema and name the acting execution

#### Scenario: Generated bindings have no drift
- **WHEN** `task codegen` runs after the contract change
- **THEN** Go server types and TypeScript client bindings regenerate with zero uncommitted drift
