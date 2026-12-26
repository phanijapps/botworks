# Composition Runtime — Slice 1–5 Summary

Branch `feature/composition-runtime` (worktree `../zbot-compose`), base `caf9128`.
Change: `openspec/changes/add-composition-runtime`. All 18 tasks complete.

## What landed

| Commit | Slice |
|---|---|
| `601e415` | `internal/compose` — the socket plate (stdlib-only, purity-enforced) |
| `303d0f7` | `pieces/registrypiece` — first adoption; `compose.Binding` exported |
| `143e9ce` | `cmd/zbotd/mount.go` — the mount list; `main.go` strangled |
| `a1bc34f` | confluence + bad-file isolation proven against real fsnotify |
| `5be4e21` | reviewer fixes: 3 P1, all P2 (drain ordering, unmount-while-loading leak, landed→schedule gap, atomic close, committed value snapshot) |
| `d3b4489` | `Watch` seam — tests no longer need inotify (~15 → 3 real watchers) |

## The guarantees, as tests (all under `-race`, 200/200 clean)

- **Recovery exactness** — unload one piece → every other piece is as if it never ran.
- **Drain before withdraw** — bindings withdraw FIRST, dependents finish, then other effects, then `own()`.
- **Committed view** — identity AND value frozen at activation; readable through teardown.
- **Sticky failure**, **inertia** (mid-transition changes queue), **confluence** across edit orders.
- **Quiescence** — 40×30-step randomized fuzz; this is what caught the ambient-scope attribution deadlock.

## What the daemon looks like now

```
cmd/zbotd/mount.go   ← the ONE front door: mountAll() → plate, slot, piece
main.go              ← reg := mounted.getRegistry(); everything downstream unchanged
```

Proof it's a reorganize, not a rewrite: `cmd/zbotd` tests are **byte-identical** before/after under `-race` (35 pass / 7 fail — the 7 are the other branch's in-flight work).

## Verification (recorded honestly)

| Gate | Result |
|---|---|
| `task gates:backend` | **OK** |
| `task codegen` | exit 0, zero drift |
| `task lint:backend` | **0 issues**, whole backend |
| `task test:backend` | identical to main under `-race` |
| `task budget:backend` | fails **identically on main** here: `inotify: too many open files`. Pre-existing: kernel cap 128, idle baseline ~120, parallel fsnotify tests. This package adds +2 at peak. |

## For the next agent

- **New piece recipe**: `pieces/<name>/` — import `compose` + the ONE package you wrap. `On(ctx, view, scope)` registers through `scope`; return `own()` for non-plate things. One line in `mount.go`. If it needs a third import, it's two pieces.
- **Obligations the plate does NOT check**: undos must actually undo; per-slot operations must commute; `do` must not call back into the plate (return `after`).
- **Memory/engine jackets**: wait for `goal-execution-optimization` to archive (it owns those surfaces). The pattern is `registrypiece` verbatim.
- **One repo per piece** (D11): the jackets already depend on exactly `compose` + one package. When the first piece leaves, `compose` becomes a versioned Go module and the mount list is the only place that knows which repo provides which slot.
- **UI is never a plugin** (D10). Panels and native SPA components may be.
