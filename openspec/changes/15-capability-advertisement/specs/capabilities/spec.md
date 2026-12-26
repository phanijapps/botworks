# capabilities

## ADDED Requirements

### Requirement: A piece that provides tools publishes a capability

A capability SHALL be a pure value in `zh/domain`: a name, the provider of
its tools, the planes it is for, the model-facing description its piece
owns, the policies it declares, and whether the tools are plane-owned
(bound per plane instance — a session's host — so the provider is a
declaration a plane never executes directly). A piece that provides tools SHALL
publish its capability into the plate's capability registry at mount — from
its own shard, never from the composition root.

#### Scenario: The four providers publish

- **WHEN** the product is mounted
- **THEN** the registry holds a capability for the builtins, for the memory
  and knowledge tools, for the ward tools and for the live MCP roster, each
  published by the piece that implements it, each carrying the description
  the model will read

#### Scenario: The seam stays pure

- **WHEN** `zh/domain`'s tests run
- **THEN** the capability types import nothing outside the standard library,
  as every zh package must

### Requirement: Planes derive their roster and their prompt from the registry

A plane (the research run, the chat exchange) SHALL build its tool roster
from the capabilities whose planes include it, and SHALL render the tool
roster section of its prompt from exactly the capabilities it offered in
that exchange. A model SHALL never be told of a tool it lacks, nor given a
tool it is not told of.

#### Scenario: Advertised equals offered, structurally

- **WHEN** any plane composes an exchange — a research run, a delegated
  child, an agent-named run, the chat exchange
- **THEN** the tool names in its prompt's roster section equal the tool
  names it offers, for every plane, without a test having to check

#### Scenario: The regression 14 found

- **WHEN** the user asks the chat to remember, the model calls
  `memory_remember`, and the session is not local-only
- **THEN** the chat exchange offers the tool and the record is stored
  under the agent's provenance (a local-only session keeps the memory
  guard: the call is refused, as the research plane drops the write)

### Requirement: The root mounts pieces, not lists

The composition root SHALL create the capability registry, hand it to the
pieces that publish and the planes that derive, and mount the pieces; it SHALL NOT assemble a tool provider for any plane by
naming capability tools itself.

#### Scenario: The root names no tool list

- **WHEN** `daemon/boot` is read
- **THEN** no plane's tool roster is built there by naming a shard's tools;
  the planes read the registry (the one relay — a product's ward provider
  publishing its capability — passes the product's account through)

#### Scenario: A plane-owned declaration never executes

- **WHEN** a capability is plane-owned (the ward tools, bound to a
  session's host)
- **THEN** the registry's plane provider excludes it, and a plane offers
  the tools bound to the host it owns — the engine's guarded ward plane
  per run, the chat plane's sticky host — never the declaration's

### Requirement: The prompt's tool roster is a dynamic section

The system prompt's static Tools section SHALL be tool discipline only; the
roster of tools offered to an exchange SHALL be rendered into the prompt as
a dynamic section from the capabilities offered, in the assembly position
Tools has today. Capabilities whose piece is not mounted SHALL be omitted,
not advertised as coming.

#### Scenario: A capability's description is its piece's

- **WHEN** the memory shard changes what it says about `memory_remember`
- **THEN** every plane's prompt says the new thing at its next exchange,
  and no other file changes
