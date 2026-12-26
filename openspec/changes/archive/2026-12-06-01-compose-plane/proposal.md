# Proposal

## Why

The rebuild starts with an empty tree and the compose plane is the first
thing in it — the contract every shard will plug into. It is written
fresh, not moved: only what a shard needs to mount, receive a slot, and
unmount cleanly. Nothing speculative survives into it; the old
`internal/compose` is the reference for what the guarantees *are*, not
code to carry over. Dead code does not get moved because it is never
copied.

## What Changes

- A new Go module `zbot/zh` at the repository root (`zh/`), with one
  package: `compose`. Purity-enforced from the first commit (stdlib only).
- The plate's **core**: `Piece` (Name/Needs/On), `Slot[T]` (provide/get,
  one binding at a time, provider identity), `Scope` (reversible
  effects, LIFO teardown, fire-at-most-once disposers), `Plate`
  (Mount/Unmount), reactive activation (a piece sleeps until its Needs
  are provided; re-forms when a provider is replaced), the committed
  view, drain-before-withdraw, inertial transitions, sticky failure.
- **Explicitly NOT in this change**: `Register`, `Boot`, `Wire`,
  `Reconcile`, `Discover`, `Deps[D]` generics, the `Raw any` pattern.
  Each arrives in the proposal whose shard first needs it.
- A test shard that proves the contract: mounts against a provided slot,
  reads the committed value, unmounts with its undo run exactly once.

## Capabilities

### New Capabilities

- `compose-plane`: the plate's core contract — slots, scopes, pieces,
  reactive activation, reversible teardown — in a stdlib-only module.

## Impact

- **Code**: new `zh/go.mod`, `zh/compose/` (~600 LOC + tests). The old
  `backend/` is untouched and keeps building.
- **Boundaries**: `zh/compose` imports stdlib only (`purity_test.go`).
- **Risk**: low — greenfield; the old plate's 28 tests are the
  checklist of guarantees to preserve, not code to copy.
