# intentpiece

The intent-analysis middleware as a compose piece — **the first piece that
Needs other pieces.**

Goal runs never go straight to the engine: they go through `intent.Wrapper`,
which analyses the goal first (routing, wards, memory recall, the research
intent) then drives the engine. This piece builds that wrapper and publishes
it on the `"goal_engine"` slot.

- **Needs**: the `registry`, `memory` and `engine` slots. The piece sleeps
  until all three are live, and tears down and re-forms if any is replaced
  — the reactive dependency the plate exists for, now exercised for real.
- **On**: reads the three live providers THROUGH THE COMMITTED VIEW
  (`compose.Value`) and hands them, typed, to the root's `Configure` recipe
  (`intentpiece.Live`). Publishes the wrapper. A failed Configure or publish
  runs the recipe's undo, so a failed On leaves nothing behind.
- **Off**: scope withdraws the binding; the recipe's undo runs after.

**Why a Configure callback.** The 170-line recipe (analyzer, completer,
persona, wards, recall, resource-index hooks, research intent) is wiring and
stays in the composition root (`cmd/zbotd/intentwiring.go: intentRecipe`).
This piece owns the lifecycle. Same seam as `engines/eino/piece` — and
this piece reads the engine through the `domain.AgentEngine` slot, never
naming it (18).

Imports compose + intent + alaya + registry + engine/eino (the types the view
yields). Never another piece, never cmd/zbotd.

Tests prove the consumer semantics with real provider values: sleeps until
every need is live, re-forms against a replaced provider (reading the live
value through the view), failed Configure publishes nothing, unmount runs
the recipe's undo.
