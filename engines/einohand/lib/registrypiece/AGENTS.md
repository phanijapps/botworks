# registrypiece

The config registry (`shards/engine/registry`; 07 copied this piece here because the kernel's registry lives in the engine shard since 05) as a compose piece — the first
real adoption of the socket plate and the proof that an existing subsystem
becomes turn-on/turn-off-able with a jacket, not a rewrite.

- **On**: `registry.New()` → `LoadAll(Dirs)` → `Watch(ctx, Dirs)` → publish
  the live `*registry.Registry` on the slot. Per-file load errors go to
  `Log` (never fatal — the registry isolates bad files by design). Any
  step after the watcher starts closes it on failure, so a failed `On`
  leaves nothing behind.
- **Off**: the scope withdraws the slot binding (dependents are notified
  and drain first); the piece's own undo closes the watcher. The last
  snapshot stays readable for anyone still holding the pointer — that is
  the registry's existing contract, unchanged.
- **Needs**: nothing. It is a root provider; everything that reads config
  asks for the `"registry"` slot.

Imports `compose` + `registry` only — never other pieces, never
`cmd/zbotd`. The wrapped package is untouched.

Tests run against a real temp config tree and a real fsnotify watcher.
Each test unmounts its piece in `t.Cleanup`: the kernel allows few inotify
instances per user and a leaked one fails later tests with "too many open
files" — which is exactly the leak this piece exists to prevent.
