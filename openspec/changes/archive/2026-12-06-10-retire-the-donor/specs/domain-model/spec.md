# domain-model

## MODIFIED Requirements

### Requirement: Domain purity

The domain package SHALL contain types and interfaces only, import no other internal package, and depend on nothing outside the Go standard library.

#### Scenario: Purity check

- **WHEN** the domain package's imports are inspected
- **THEN** no `zbot/shard/...`, `zbot/daemon/...` or `zbot/agent-jk/...` package and no third-party module appears, only stdlib

#### Scenario: Purity enforced by test

- **WHEN** `go test ./domain/...` runs in `zh/`
- **THEN** `purity_test.go` fails if the domain package gains another zh package's import or a third-party import

### Requirement: AgentEngine seam

`domain.AgentEngine` SHALL remain the single engine seam (Name, RunGoal, Resume, Cancel) with engine implementations selected by configuration and isolated in `shards/engine/<name>/`; only the active engine's package imports its framework. `GoalRequest` SHALL carry an optional qualified model reference (`provider/model-id`) that implementations use for model resolution; implementations that cannot resolve a model SHALL fail the run with guidance rather than inventing a default.

#### Scenario: Engine integrates via the seam

- **WHEN** an engine implementation is selected by configuration
- **THEN** every consumer depends only on the domain seam and the implementation's framework imports stay inside its package

#### Scenario: Goal run streams events

- **WHEN** a goal run executes
- **THEN** every agent step, tool call, and lifecycle transition reaches consumers as a TimelineEvent through the seam

#### Scenario: No model resolvable

- **WHEN** RunGoal is called with no model and no agent-level model
- **THEN** the run fails fast with guidance to select a model

### Requirement: Trusted host operations on the seam

The seams SHALL expose trusted host operations that are never
agent-facing: distiller writes carrying host-stamped provenance,
embedding writes, and query embedding injection.

#### Scenario: Distiller write is not a tool
- **WHEN** a future distiller writes observations through the seam
- **THEN** provenance is host-stamped (`source: distiller`) and no agent-facing tool exposes the operation

#### Scenario: Consumers depend only on the seam
- **WHEN** a package outside the alaya capability needs to save or recall memories
- **THEN** it does so against the `domain.MemoryStore` / `domain.KnowledgeGraph` interfaces without importing the alaya implementation package

#### Scenario: Domain purity holds
- **WHEN** domain purity checks run over `zh/domain`
- **THEN** the new seam types introduce zero imports from other internal packages and no storage-driver types leak into the interfaces
