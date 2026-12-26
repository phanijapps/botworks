# Design

## Context

Facts read in the code at `main` `8b413a5`:

- **Who imports the engine package** (`zbot/shard/engine/eino`): `daemon/boot`
  (12 files), one test in `daemon/server`
  (`steer_handlers_test.go`), and three packages inside the shard:
  `enginepiece` (constructs it), `intentpiece` and `recoverypiece` (consume
  it through the plate's slot).
- **The consumer pieces only bind and read the slot**: `Slots.Engine
  *compose.Slot[*einoengine.Adapter]`, `Live.Engine *einoengine.Adapter`
  (`intentpiece.go:39,53,69,85`; `recoverypiece.go:41,55,76,89`); they hand
  `live.Engine` to the composer's recipes untouched.
- **The composer owns the slot's creation**: `m.engine =
  compose.NewSlot[*einoengine.Adapter](p)` (`daemon/boot/mount.go:109`),
  passes it to the pieces (`:265,283`), reads it back typed (`:177`) and
  configures it in `mountEngine` (`:164–165`). Its 22 references to the
  engine package are the concrete type (14) and the evidence-review types
  (19), `New` (3), `RunOptions`, `LoopADK`, `LocalModelFallback`,
  `RestrictedModelAdmission` (1 each).
- **The engine module today**: `zbot/shard/engine` holds 21 packages besides
  the engine and `boundary_test.go` at its root (rule 6.2: the closure is
  `zbot/zh` and itself, standalone, `GOWORK=off`).
- **The gates**: rule 5.1 exempts `^shards/engine/eino/`
  (`scripts/gates.sh:80–83`); `ENFORCED_SHARDS="tools memory engine"` (`:199`)
  with the standalone-resolution and closure loop (`:201–218`); Taskfile
  loops over `shards/*/` for build (`:29`), test (`:122`) and lint (`:141`).
- **The documents**: root `AGENTS.md` names `shards/engine` three times;
  `docs/development/go-rules.md` twice (5.1 at `:145–147`);
  `shards/engine/AGENTS.md` opens with "the Eino adapter (the ONLY code that
  imports eino)".

## Goals / Non-Goals

**Goals.**

1. Engines out of shards: `engines/eino`, its own module, code unchanged.
2. Rules about engines, gate-enforced: only engines import Eino; an engine
   imports the kernel, the shards and itself; no shard imports an engine.
3. The slot's type is the seam (`domain.AgentEngine`); the compiler decides
   the rest.
4. Every existing test passes unchanged — the proof the move was a move.

**Non-Goals.** Renaming or splitting the remaining shard; consolidating the
composer's concrete references; build tags; the second engine; any logic,
contract or behaviour change.

## Decisions

### D1. `engines/` at the top level, one module per engine

`engines/eino` → `module zbot/engine/eino`, `replace zbot/zh => ../../zh`,
`replace zbot/shard/engine => ../../shards/engine` (the engine depends on
the capability shards; never the reverse). `go.work` lists it.

*Alternative:* `shards/engine/engines/eino` (keep it inside the shard
module). *Rejected:* it leaves the engine inside a capability shard and
keeps the module one big dependency tangle — the thing being undone.

### D2. The engine piece moves with the engine

`shards/engine/enginepiece` → `engines/eino/piece`. It is the one package
that calls the constructor (`enginepiece.go:88`); a generic mount would
have to name the constructor anyway. With it gone, **no shard names an
engine** — the new rule is true by construction, not by policing.

### D3. The seam is the slot's type

`intentpiece.Slots.Engine` and `recoverypiece.Slots.Engine` become
`*compose.Slot[domain.AgentEngine]`; `Live.Engine` becomes
`domain.AgentEngine`. The composer creates the slot as
`compose.NewSlot[domain.AgentEngine]` and publishes the adapter into it
(it implements the seam). Recipes that need the concrete adapter keep it by
a single assertion each, in the composer, where the concrete engine is
already named. Nothing else changes unless the compiler says so — and the
list of what it says is recorded in the change.

*Alternative:* generalize all 22 composer references now. *Rejected:* scope;
it is the second engine's change, done once with the tagged wiring file
that change introduces.

*Assumption to verify in task 2.1:* the compose plate accepts an
interface-typed slot (`compose.Slot[domain.AgentEngine]`); if it does not,
that is the one place this change is allowed a small, tested adjustment.

### D4. Rules about engines, not a package

- **5.1** becomes: *"CloudWeGo Eino is imported only under `engines/`; no
  Eino type appears in `zh/domain`."* The gate's exception: `^engines/`.
- **6.6 (new)**: *"An engine module imports `zbot/zh`, `zbot/shard/*` and
  itself — never the daemon, the product, or another engine; no shard
  imports an engine (`zbot/engine/…`)."* Enforced twice: the shard loop
  (`scripts/gates.sh:201–218`) refuses a `zbot/engine/` dependency in any
  shard's closure, and a new `ENFORCED_ENGINES` loop runs each engine
  standalone with the closure `zbot/zh`, `zbot/shard/*`,
  `zbot/engine/<itself>`. `engines/eino/boundary_test.go` is the module's
  own copy of the shard's boundary test, with those three allowances.

### D5. The move is proven by what does not change

`git mv` for every file; the only edits are the package import path in the
five importing directories, the module path, and the slot type. The engine's
whole suite runs with `-race` before (on `main`) and after: same packages,
zero failures, and the same count of `--- PASS:` lines (recorded on the day).
`contracttest` and both conformance runs are inside `task verify`.

## Risks / Trade-offs

1. **A slot-type change ripples further than expected** (the plate, the
   recipes). Bounded: the compiler lists it; D3's single assumption.
2. **The hygiene ratchet measures modules by list.** `scripts/hygiene-gates.sh`
   names its modules, its deadcode roots and its path filter explicitly —
   the move had to carry all three (the first review caught that only the
   allowlist path had moved: the closed-set assertion refused to measure).
   Now carried; an unreachable function planted in the engine is reported.
3. **The remaining shard's name is now wrong.** Accepted for this change;
   the follow-up is named in the proposal.

## Migration Plan

None beyond the move: no config, no store, no contract, no behaviour.

## Open Questions

The follow-up's name for the remaining shard — the owner's.
