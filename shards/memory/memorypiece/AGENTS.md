# memorypiece

Alaya (memory + knowledge core) as a compose piece — the second brick on
the plate, and the proof that a cgo-backed, file-owning subsystem turns
on and off cleanly without touching it.

- **On**: `alaya.Open(dir, Options)` → `ConfigureRecall` → publish the
  live `*alaya.System` on the slot. Any failure closes what was opened, so
  a failed On releases the LadybugDB file lock — a piece that is not
  mounted never holds the database.
- **Off**: the scope withdraws the slot binding (consumers drain first);
  the piece's own undo closes the system. `Close` is idempotent in alaya,
  and a closed system reports itself as closed through `Recall`.
- **Needs**: nothing. A root provider. The bus arrives through `Options`,
  not a slot, so the piece stays a leaf.

Imports `compose` + `alaya` + `domain` only. Never other pieces, never
`cmd/zbotd`. The alaya package is untouched; consumers keep receiving the
concrete `*alaya.System` and just resolve it through the slot.

**Deliberately not in On**: `alaya.SetExtensionDir` is a package global.
A piece must not mutate process-level state it cannot undo, so the
composition root sets it before the plate mounts anything.

Tests use an `Open` seam (nil = `alaya.Open`) so every guarantee is proven
against `alaya.OpenInMemory` — no cgo, no LadybugDB download. Close is
observed through behavior (Recall reports closed), because the slot
publishes the concrete type and `Close` cannot be intercepted.
