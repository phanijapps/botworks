# shard-engine

## MODIFIED Requirements

### Requirement: A shard imports zh and itself only
`shards/engine` SHALL import `zbot/zh`, itself, stdlib and third-party
packages — never another shard, never an engine (`zbot/engine/…`), directly
or through an intermediary. Tools, memory and registry reach it only as
slots. The Eino framework is not among a shard's third-party imports: only
engines under `engines/` import it (the `engines` capability).

#### Scenario: The closure is clean

- **WHEN** `go list -deps ./shards/engine/...` is inspected
- **THEN** every `zbot/` path is under `zbot/zh/` or `zbot/shard/engine/`

#### Scenario: The shard names no engine

- **WHEN** `go list -deps -test` is inspected for every shard, standalone
- **THEN** no `zbot/engine/` path appears in any closure

### Requirement: Cross-shard needs are values behind contracts, never imports

The engine's piece (`engines/eino/piece` since 18) SHALL take its tool
plane as a `domain.Provider` value (`Deps.Tools`) and needs no import of
the tools or memory shard for it — an engine may import every shard
(`engines` capability, rule 6.6), this piece simply does not. It SHALL
compose whatever provider it is handed, including an empty one.

> *Amended 2026-12-05 (reviewer P1-5).* The original text required `Needs`
> on the `"tools"` and `"memory"` slots. Two corrections, both from the
> donor's record: (a) the engine takes the provider as a **value by design**
> — the root resolves the engine's ~13 ordered setters and the engine must
> be fully built before anything reads it (`engines/eino/piece/AGENTS.md`, "Why a
> Configure callback"); (b) **memory is not the engine's need at all** — the
> adapter never consumes a `MemoryStore`; the intent/recovery/index pieces
> hold that contract, and 04 made the memory piece a root provider whose
> tool provider implements `domain.Provider` directly. The "any
> combination" guarantee the slot was meant to buy is met at the adapter
> and proven by `TestEngineComposesAnEmptyProvider` (`engines/eino`) — a goal run
> with an empty provider completes and no tool is offered or called
> (plant-falsified). Moving the piece to a real `Needs` remains open as a
> follow-up if the composition root wants engine dormancy.

#### Scenario: The engine composes an empty tool plane

- **WHEN** the engine is built with a `domain.Provider` that offers no tools
- **THEN** a goal run completes, and a hallucinated tool call is refused as
  not offered rather than executed
