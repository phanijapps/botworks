# Proposal

## Why

An engine is not a capability. In Karta's own model the engine is the chess
engine — Stockfish and Deep Shredder share no code and think differently;
what they share is UCI, one protocol they both plug into. Karta's UCI is the
engine seam: `zh/domain.AgentEngine` and what it talks to — the event kinds
on the Timeline, the rows in the store, hooks, allowlists, grants, the
capability shards. A second engine with different inner workings is possible
only if engines are replaceable units behind that seam.

Today the one engine lives *inside a capability shard*,
`shards/engine/eino`, and three packages in that shard — the engine piece,
the intent piece, the recovery piece — name its concrete type
(`*compose.Slot[*einoengine.Adapter]`,
`shards/engine/enginepiece/enginepiece.go:56–59`,
`intentpiece/intentpiece.go:39,53`, `recoverypiece/recoverypiece.go:41,55`).
The composer, `daemon/boot`, names the concrete adapter in 22 places. The
engine-isolation rule is written as a package path ("no eino import outside
`shards/engine/eino/`", go-rules 5.1).

**This is the mini proposal that comes before any second engine:** take the
engine out of the shards, make the rules about *engines* rather than about
one package, and let the composer hold the seam instead of a type. A path
move and a slot type — **no behaviour change**, proven by every existing
test passing unchanged.

## What Changes

- **A new top-level `engines/`** (module family `zbot/engine/*`).
  `shards/engine/eino` moves to **`engines/eino`**, its own module
  (`zbot/engine/eino`), code unchanged; its 110 test files move with it and
  pass unchanged.
- **The engine's own piece moves with it**: `shards/engine/enginepiece` →
  `engines/eino/piece`. It is the only code that calls the engine's
  constructor; it belongs to the engine. After the move **no shard imports
  an engine.**
- **The seam becomes the slot's type.** The intent and recovery pieces
  consume `*compose.Slot[domain.AgentEngine]` and hand `domain.AgentEngine`
  to the recipes — the compiler decides what else must change, which is the
  point: only the composer's mount glue and the recipes that need the
  concrete adapter (which keep it, by assertion, for now).
- **The rules become about engines.** Go-rules 5.1: *Eino is imported only
  under `engines/`.* A new rule 6.6: *an engine imports `zbot/zh`, the
  capability shards and itself — never the daemon, the product, or another
  engine; no shard imports an engine.* Both gate-enforced
  (`scripts/gates.sh`), with the engine module's own `boundary_test.go`.
- **Workspace, tasks and documents follow the move**: `go.work`,
  the Taskfile's build/test/lint loops gain `engines/*/`, the root
  `AGENTS.md` map, the layout record and go-rules say `engines/`.

**Not in this change.** Renaming or splitting the remaining
`shards/engine` — after the move it holds only capabilities (store,
registry, providers, hooks, compaction, intent, sysprompt, the resource
index, the two consumer pieces…), so the name is wrong; that is a separate,
also mechanical change and the owner's naming decision. Consolidating the
composer's 22 concrete references into one engine-specific wiring file per
engine (with build tags) — that belongs to the second engine's change.
Building the second engine.

## Capabilities

### New Capabilities

- `engines`: engines live under `engines/`, each its own module; only
  engines import Eino; an engine imports the kernel, the shards and itself;
  no shard imports an engine; the composer mounts engines behind the seam;
  moving an engine changes no behaviour.

### Modified Capabilities

- `shard-engine`: "A shard imports zh and itself only" gains "and never an
  engine"; the Eino framework moves from the shard's allowance to the
  engines'.
- `composition-root`: the composer may also import `zbot/engine/*`; the
  closure check names it.
- `dev-agent-tooling`: the reviewer's engine-isolation check is stated as
  the gate enforces it — Eino only under `engines/`, no shard imports an
  engine — and the roster files that carry the rule say so.

## Impact

**Code.** A path move of 81 source files + 110 test files + `AGENTS.md`
(`git mv`, import path `zbot/shard/engine/eino` → `zbot/engine/eino`,
module path, `go.mod` with `replace` directives to `../../zh` and
`../../shards/engine`); `engines/eino/piece` (moved, imports adjusted);
two slot-type changes in `intentpiece` and `recoverypiece`; the matching
glue in `daemon/boot` (`mount.go:109,164–177,262–290`) and the recipes
that assert the concrete adapter; one test path in
`daemon/server/steer_handlers_test.go`. No logic changes.

**Gates.** `scripts/gates.sh`: rule 5.1's exception becomes `^engines/`; a
new `ENFORCED_ENGINES` loop (standalone resolution + closure = `zbot/zh`,
`zbot/shard/*`, `zbot/engine/<itself>`); the shard loop refuses any
`zbot/engine/` dependency; 6.3/6.4/6.5 admit `engines/`. `engines/eino/boundary_test.go`
(the shard's `boundary_test.go` pattern). `scripts/hygiene-gates.sh` carries
the module in its list, its deadcode roots and its filter.

**Tasks.** `go.work` adds `./engines/eino`; `build`, `test:*`, `lint:*` loops
cover `engines/*/` as they cover `shards/*/`; `verify` and the gates with
them.

**Docs.** Root `AGENTS.md` (Repository Map, the Verification bullet's "eino
isolation"); `shards/engine/AGENTS.md` (the engine leaves);
`engines/eino/AGENTS.md` (moved, header updated);
`docs/architecture/goal-repository-layout.md`; `docs/development/go-rules.md`
(5.1, 6.6).

**Contract.** None.

## Decisions for you

"approved: 18" takes the defaults.

- **The directory name: `engines/`** at the top level, one directory per
  engine, each its own Go module (`zbot/engine/<name>`).
- **The engine piece goes with its engine** (`engines/eino/piece`) rather
  than staying in the shard as a generic mount.
- **The composer keeps its concrete references for now**, behind assertions
  in the recipes that need them — the smallest safe step; the per-engine
  tagged wiring file comes with the second engine.
- **Follow-up, your naming:** what the remaining `shards/engine` becomes
  (`harness`? split into per-capability shards?). Not decided here.
