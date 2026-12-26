# einohand-engine

## ADDED Requirements

### Requirement: The engine is selected at build time

The einohand engine SHALL be mounted by the product and the headless daemon
when, and only when, they are built with the `einohand` Go build tag. The
default build SHALL contain the eino engine and no einohand code; the
`einohand` build SHALL contain einohand and no eino code. There SHALL be no
runtime switch and no binary that carries both engines.

#### Scenario: The default build is unchanged

- **WHEN** the product is built without the tag
- **THEN** it behaves as before this change and contains no einohand code

#### Scenario: The hand build carries einohand only

- **WHEN** the product is built with `-tags einohand`
- **THEN** a goal run is driven by einohand — exactly one tool definition
  reaches the model — and the binary contains no eino engine code

### Requirement: The hand build's routes that need eino-only machinery answer unavailable

Routes whose work depends on machinery einohand does not have yet SHALL
keep their contract and answer the documented `unavailable` under the
einohand build: evidence review, synthesis retry, and — because the hand
build hosts no wards until change 20 — ward deletion and eviction. A
research session's ward stays bound in the store and its runs proceed
unhosted; the restart re-entry into the ward is skipped. The intent
prompt SHALL NOT command ward tools the run does not offer. Every other
route SHALL behave as in the eino build.

#### Scenario: Synthesis retry under the hand build

- **WHEN** a client requests a synthesis retry on the einohand build
- **THEN** the response is the contract's `unavailable`, not an error
  from missing machinery

#### Scenario: Ward deletion under the hand product

- **WHEN** a client deletes a ward on the einohand build
- **THEN** the response is the contract's `unavailable`, and the ward's
  files are untouched

#### Scenario: The intent prompt commands only offered tools

- **WHEN** a goal run starts on the einohand build
- **THEN** the prompt carries no ward step (the run cannot enter wards)
