# piece (engines/eino/piece)

The agent engine (the Eino adapter) as a compose piece — the third brick
on the plate, and the first that is a **hub**, not a leaf.

- **On**: `einoengine.New(deps)` → `Configure(eng)` → publish the engine
  on the seam-typed slot (`*compose.Slot[domain.AgentEngine]`). Configure is the **fallible, ordered
  prefix** (SetLoop; the catalog and budget the root needs back). The root
  applies seven more non-fallible setters after publication and before the
  listener starts, so the only slot reader today — the root — never sees a
  half-configured engine. Configure is for setters and construction only.
- **Off**: the scope withdraws the binding; consumers drain first. The
  adapter holds no resource whose release at Off matters for a boot/shutdown
  mount, so the piece has **no own-undo, and says so**.

**Two forward conditions, recorded so they are not discovered late:**
1. The first piece that `Needs("engine")` would mount against whatever
   state the engine has at that moment. Move the seven post-publication
   setters into Configure before that piece lands.
2. Before any Reconcile-driven remount of this piece, Off needs an own-undo
   (`Adapter.Shutdown(ctx)`: cancel `a.cancels` and wait, close host
   guards), and `Deps` must take the registry by slot rather than capture
   `reg.Snapshot` as a value.

**Why a Configure callback, not 13 setters in On.** The engine is
configured through ~13 ordered setters, several depending on values derived
mid-sequence (the model catalog, the input budget). That procedure is
wiring, and wiring belongs to the composition root (`cmd/zbotd`). This
piece owns the *lifecycle*; the root owns the *recipe*. Re-enacting the
setters here would just relocate `main.go` into a jacket — a god class by
another name. The seam keeps the piece file honest about what it is.

Imports `compose` + `engine/eino` (+ the three types `New` takes) only.
Never other pieces, never `cmd/zbotd`. The engine package is untouched.

Tests build real dependencies (providers store, SQLite store, eventbus);
nothing dials a model, because construction and the setters never make a
network call.

Since 18 this package lives with its engine (`engines/eino/piece`, package
`piece`): it is the one code that calls the adapter's constructor, so it
belongs to the engine, not to a capability shard. It publishes the engine
on a `*compose.Slot[domain.AgentEngine]` — the seam — and the consumer
pieces (`shards/engine/intentpiece`, `recoverypiece`) read the seam without
naming the engine.
