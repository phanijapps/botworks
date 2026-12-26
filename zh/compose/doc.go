// Package compose is the plate: the one place where a harness's pieces
// are turned on, turned off, and wired to each other by name.
//
// The model. A piece has three parts — what it adds when turned on (On),
// how to undo that exactly, and which named slots it needs. Pieces never
// import each other. They ask for a slot by name and read whatever is
// behind it. Turning a piece on registers reversible effects through a
// scope; turning it off runs those effects' undos, newest first.
//
// What this package is NOT, on purpose: there is no Register, no Boot,
// no Wire, no Reconcile, no Discover. Each of those arrives in the
// proposal whose shard first needs it. The plate holds exactly what a
// shard needs to plug in — nothing speculative survives into it.
//
// Entry points: New (the Plate), NewSlot (a typed socket), Mount and
// Unmount (a piece's lifecycle), Scope.Effect (one reversible mutation).
//
// Two obligations the plate does NOT check, because it cannot:
//
//   - An undo must actually undo its own effect, and only its own.
//   - Effects on one slot must commute, or be serialized by the caller.
package compose
