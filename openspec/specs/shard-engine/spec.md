# shard-engine Specification

## Purpose

The agent engine as a shard: it runs goal runs over tools, memory and
registry that arrive through slots, and owns the policy it executes.

## Requirements

### Requirement: A shard imports zh and itself only

`shards/engine` SHALL import `zbot/zh`, itself, stdlib and third-party
(the Eino framework) — never another shard. Tools, memory and registry
reach it only as slots.

#### Scenario: The closure is clean

- **WHEN** `go list -deps ./shards/engine/...` is inspected
- **THEN** every `zbot/` path is under `zbot/zh/` or `zbot/shard/engine/`

### Requirement: Cross-shard needs are values behind contracts, never imports

The engine piece SHALL take its tool plane as a `domain.Provider` value
(`Deps.Tools`) and SHALL NOT import the tools or memory shard. It SHALL
compose whatever provider it is handed, including an empty one.

> *Amended 2026-12-05 (reviewer P1-5).* The original text required `Needs`
> on the `"tools"` and `"memory"` slots. Two corrections, both from the
> donor's record: (a) the engine takes the provider as a **value by design**
> — the root resolves the engine's ~13 ordered setters and the engine must
> be fully built before anything reads it (`enginepiece/AGENTS.md`, "Why a
> Configure callback"); (b) **memory is not the engine's need at all** — the
> adapter never consumes a `MemoryStore`; the intent/recovery/index pieces
> hold that contract, and 04 made the memory piece a root provider whose
> tool provider implements `domain.Provider` directly. The "any
> combination" guarantee the slot was meant to buy is met at the adapter
> and proven by `TestEngineComposesAnEmptyProvider` (eino) — a goal run
> with an empty provider completes and no tool is offered or called
> (plant-falsified). Moving the piece to a real `Needs` remains open as a
> follow-up if the composition root wants engine dormancy.

#### Scenario: The engine composes an empty tool plane

- **WHEN** the engine is built with a `domain.Provider` that offers no tools
- **THEN** a goal run completes, and a hallucinated tool call is refused as
  not offered rather than executed

### Requirement: Wards are a slot the product may leave unbound

The engine SHALL take wards as a `domain.WardHost` on a `"wards"` slot.
With the slot unprovided the engine SHALL still run goal runs; its ward
tool plane SHALL simply not be offered.

#### Scenario: Any combination — no wards

- **WHEN** a product mounts engine + tools + memory without wards
- **THEN** goal runs complete and no ward tool is offered to the model

### Requirement: The kernel grows only by what the engine names

`zh/{store,registry,providers,config,progress}` SHALL enter `zh` in this
change, copied by reference from the engine's imports; `deadcode` over
`zh/` SHALL remain 0.

#### Scenario: No orphan kernel code

- **WHEN** `deadcode -test ./...` runs over `zh/` and `shards/engine`
- **THEN** no exported `zh` type is unreachable
