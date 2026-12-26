# compose

The plate: the one place where pieces are turned on, turned off, and
wired to each other by name. Stdlib only — `purity_test.go` fails the
build on any other import. The proposal is
`openspec/changes/01-compose-plane`; the record of the guarantees is
its spec, and the tests here are that spec made executable.

## The model

Every piece has three parts: what it adds when turned on (`On`), how to
undo that exactly, and which named slots it `Needs`. Pieces never import
each other; they ask for a slot and read whatever is behind it.

- `effect.go` — the one primitive every mutation passes through.
  `Scope.Effect(do)` runs `do`, holds the `undo` it returns, and hands
  back a `Disposer` that fires at most once. A scope's effects undo
  newest-first and never touch another scope's.
- `slot.go` — `Slot[T]`, a typed socket with at most one binding.
  Providing is itself an effect; each provision carries a fresh
  `ProviderID`, so a re-provision with an equal value still counts as a
  change. A second provider is rejected without disturbing the first.
- `piece.go` — the inertial lifecycle `Sleeping → Loading → Active →
  Unloading`, plus `Failed`. One transition at a time per piece.
  Activation freezes a committed view (the values it activated against)
  readable for the piece's whole life, teardown included. Unload
  withdraws bindings first, drains dependents, then runs other undos.
  Failure is sticky until the needs change.
- `state.go` — the public types: `Piece`, `View` (+ the typed `Value`),
  `State`, `PieceState` accessors.

## Deliberately absent

`Register`, `Boot`, `Wire`, `Reconcile`, `Discover`. Each lands in the
proposal whose shard first needs it. Do not add one "while you're here".

## Author obligations the plate does NOT check

1. An undo must undo its own effect — and only its own.
2. Effects on one slot must commute, or be serialized by the caller.
3. `do` must not call back into the plate; return an `after` hook for
   work that must run once the lock is released.
4. `On` registers everything through its scope so the plate can undo it;
   the returned undo is only for non-plate things.
