# Design

## Context

Karta's seams already give the *static* half of dynamic composition:
`internal/domain` holds the interface seams (`AgentEngine`, `MemoryStore`,
`Compactor`, `HookRunner`), and the filesystem control plane + registry provide
config-driven selection with debounced hot-reload. What is missing is the
*dynamic* half the Cordis paradigm (arXiv 2608.25512; reference checkout at
`.review/deepseek-harness`) formalizes: (a) every registration carries its own
inverse so unloading is complete by construction, (b) dependency changes are
classified reactively against declared requirements, (c) provider replacement
is detected by identity, and (d) reconciliation is confluent — order cannot
change the endpoint. Today each of those is per-call-site diligence.

Constraints that shape the design: constitution simplicity rules (no god
classes, no framework churn), the purity discipline of `internal/domain`
(stdlib-only, enforced by `purity_test.go` and the gates), the eino-isolation
and channel-agnostic boundaries, and the parallel in-flight changes
(`goal-execution-optimization` owns engine/chat/contract/session surfaces;
`delete-wards`, `preserve-research-session-intent`, and
`recover-research-synthesis` own their own). This change must be additive-only
until its single adoption slice, which touches only `internal/registry` and
`cmd/zbotd` wiring — files no in-flight change owns.

## Goals / Non-Goals

**Goals:**

- One stdlib-only package `backend/internal/compose` implementing revertible
  effects, reactive coeffects, an inertial fiber lifecycle, and confluent
  declarative reconciliation — sized for adoption one subsystem at a time.
- Metatheory as test oracles: recovery exactness, ordering, quiescence, and
  confluence are property tests, not prose.
- A single real adoption (registry hot-reload) proving the runtime under the
  existing gates, with no contract or client changes.

**Non-Goals:**

- No UI-shell pluggability (decision D10): the SPA/TUI/desktop shells are
  owned contract clients; only panels and, later, native SPA components are
  pluggable. Whole new UIs arrive as new clients over the contract.

- No HMR / module eviction / binary plugins: Go cannot evict loaded modules;
  config-level reconciliation (already the product's model) is the equivalent.
- No isolation realms or interception metadata (paper §3.2.3): those serve
  multi-tenant plugin ecosystems; Karta is single-user. Revisit only if
  third-party plugins ever load.
- No adoption beyond the registry in this change: engine selection by config,
  memory provider swap, MCP mount reversibility, and parallel-children
  provider tracking are follow-up changes, each reusing this runtime.
- No generic string-keyed service locator: keys are typed; no
  `map[string]any`, no reflection.

## Decisions

### D1 — Effect primitive: single-shot closures, not generators

Paper: effects are iterators (`Maybe(ℑ)` continuations) because TypeScript
generators give step boundaries for free. Go has no generators. Decision: v1
exposes only single-shot effects — the paper's own degenerate case ("a plain
effect function is the degenerate iterator"). Signature:

```go
// Register performs a reversible mutation; do applies it and returns undo.
func (r *Runtime) Effect(do func() (undo func())) Disposer
```

`Disposer` is `func()` plus an internal once-guard (paper Algorithm 1's armed
flag). The runtime keeps a per-owner LIFO stack (the accumulator φ).
Alternative considered: a staged `Next() (undo, more bool)` API to recover
mid-load interruption (paper's L-Divert); deferred — nothing in Karta needs
interruptible multi-step loads yet, and each stage can be its own Effect.

### D2 — Typed keys as fields, not a keyed map

Paper: `Σ : (k:K) ⇀ V k`, a dependent map from key to value type. Go has no
dependent types; the idiomatic equivalent is typed slots. Decision: the
runtime exposes a small typed registry struct whose fields ARE the keys
(provided values + provider uid per slot), with generic helper types for new
keys:

```go
type Slot[T any] struct { /* value + provider uid + mu */ }
func (s *Slot[T]) Provide(uid ProviderID, v T) (Disposer, error)
func (s *Slot[T]) Get() (T, ProviderID, bool)
```

Alternatives rejected: `map[string]any` registry (loses type safety, invites
god-object drift, fights revive/gates), `reflect`-based lookup (same), and
code-generated keys (nothing needs that scale yet).

### D3 — Provider identity by uid, never value equality

Paper Algorithm 5: `fiber.target` is a digest of *provider uids*, so a replaced
provider with an equal value still reloads dependents. Decision: `ProviderID`
is a fresh per-registration id (monotonic counter or nanotime+rand); Slot
records the uid at Provide; the target digest of a consumer is the ordered
uids of its declared keys' providers. Value comparison is never used.

### D4 — Committed view + drain guard

Two structural guarantees from paper Theorem 70: (a) a consumer reads the
bindings it activated against until it finishes unloading — implemented by
resolving declared slots into the consumer's committed view at activation and
serving reads from it; (b) a provider's inverses run only after every notified
dependent is inactive — implemented by the unload path awaiting the dependent
set before invoking the owner's disposer stack. Ordering: mark UNLOADING
(stops counting as provider) → notify dependents → await their quiescence →
run inverses LIFO.

### D5 — Inertia via one goroutine per fiber

Paper §4.4: async hosts are inertial — a transition in flight runs to
completion; mid-flight target changes apply after it lands. Decision: each
fiber owns at most one transition goroutine; refresh computes the target
digest and, if changed and no transition is running, schedules reload or
unload; if a transition is running, the changed target is picked up at
completion (chaining, exactly Algorithm 5's mutual reload/unload recursion).
Failure enters a sticky Failed state (no auto-retry) — the paper's failure
extension.

### D6 — Reconciliation: per-field least disruption, no load order

Paper §5.2.1 dispatch: id/url change → rebuild; config change → hand to
component (diff); disabled → unload; enable → load. Decision: the loader takes
a desired-state entry list and produces per-entry actions; entries load
concurrently; dependencies constrain *activation* (reactive), not loading, so
no topological sort is needed. Confluence is not implemented — it is tested
(the oracle below), which is cheaper than proving.

### D7 — Adoption seam: the registry as ONE piece (as built)

The first adoption wraps the **whole registry** as a single piece:
`On` = `registry.New()` → `LoadAll` → `Watch` → publish the live
`*registry.Registry` on a typed slot; `Off` = the scope withdraws the slot
binding (dependents drain first) and the piece's own undo stops the
watcher. The registry's *internal* reload path (`reloadKindLocked`) is
unchanged — it was never rewired through per-file-kind Effects.

What this buys, proven end to end against real fsnotify: a failed `On`
releases its watcher and binding (nothing partial); the quiescent state is
confluent across edit orders; unmount stops the watcher exactly once; and
the daemon's wiring now has one front door (`cmd/zbotd/mount.go`).

What it deliberately does NOT do (deferred to follow-ups, recorded so the
plan does not overstate): per-file-kind Effects inside the registry so a
single bad file's reload is a plate effect; a `Reconcile`-driven config
tree (the daemon does not call `Reconcile` yet — `Mount`/`Unmount` are
used directly); and the "reconfigure" dispatch (today: unmount + remount).

A `Watch` seam (`func(ctx, dirs) (Stop, error)`) is the piece's one test
injection point: nil means the real fsnotify watcher. Every plate-guarantee
test runs on a recording fake; three tests keep the real watcher because
they ARE about hot-reload. This keeps the package's concurrent inotify
footprint at +2 over idle (sequential tests), against a kernel cap the
rest of the suite already sits near.

### D8 — Metatheory as property tests

The paper's theorems are the test plan: Theorem 68 recovery exactness (unload
one owner → other owners' state equals never-loaded), Theorem 70 ordering
(provider outlives consumer; committed view holds), Theorem 73 progress (fuzz
load/unload with acyclic dependency graphs → termination, no stuck fiber),
Theorem 80 confluence (random edit orders → identical quiescent state; equals
cold load). Property tests run with `-race` and live beside the package.

### D9 — Obligations are documented, not checked

The runtime does NOT verify (paper's own position): that an inverse actually
inverts (the witness `g(δ)=γ`), or that operations on one key commute. These
are author obligations. Decision: `AGENTS.md` states them with concrete
recipes (insert-then-delete, register-then-unregister; serialize or make
order-insensitive per key), and the property tests catch violations in the
adoption targets.

### D10 — The UI boundary: the shell is the host, not a plugin

Ratified: the UI shell (SPA/TUI/desktop frame — navigation, session list,
chat stream, settings, the panel registry itself) is a contract client and
stays owned; it is never a plugin. Pluggability lives in three bounded
layers instead: (a) whole new UIs are just new clients over the contract
(the future messaging channels prove the seam); (b) panels inside the shell
are plugins — sandboxed iframe + bridge API, any language; (c) later, native
SPA components may register from downloaded JS bundles (the browser can
dynamically load code even though Go cannot). Rationale: the host cannot
host itself; making the shell a plugin just relocates the god class into
the frontend. Early corollary: give the shell a component registry before
Tier (c) ever lands, so native plugin components become a registration, not
a rewrite.

### D11 — Pieces are extraction-ready: one repo per piece, later

Ratified direction: each piece may become its own git repository (simple
chat, the research agent, memory, … as separate repos). The jackets are
shaped for that now so extraction is a `git subtree`/module split, not a
rewrite:

- A piece depends on `compose` (the stable plate API), the ONE package it
  wraps, and the types that package's constructor takes (`Deps` mirrors
  `New`'s parameters — store, eventbus, registry, tools, domain settings).
  It never *calls* a third package and never imports another piece. When a
  piece moves to its own repo, it takes its wrapped package and those
  constructor types with it, and keeps `compose` as a published Go module
  (`zbot/backend/internal/compose` today; a versioned module the day the
  first piece leaves). The engine piece is the worked example: `Deps`
  mirrors `einoengine.New` exactly; the root's recipe, not the piece,
  calls everything else.
- The plate API is the stable contract between repos: `Piece` (Name /
  Needs / On), `Slot[T]`/`Binding`, `Scope.Effect`. Adding a capability to
  it is additive; changing an existing signature is a versioned event.
- Sockets are the cross-repo seam: a piece in another repo asks for
  `"registry"` or `"model"` by slot and never imports the provider's
  repo. The mount list in `cmd/zbotd` is the only place that knows which
  repo provides which slot.
- Rule for new pieces, from day one: if it needs a third import, it is two
  pieces.

## Risks / Trade-offs

- [A disposer that doesn't actually invert leaks state silently] → property
  tests assert recovery exactness on every adopted surface; AGENTS.md carries
  the recipe; adoption slices start with the simplest reversible pairs
  (registry registrations are insert/delete pairs, the easy case).
- [Fiber lifecycle deadlock via dependency cycles] → cycles leave consumers
  dormant (paper: predictable from declarations, reported at load); the loader
  rejects config trees whose declared dependency graph is cyclic before any
  transition runs; fuzz tests assert termination.
- [Runtime grows into a god framework] → purity gate (no daemon imports),
  500-LOC file budget applies, slots are typed fields owned by the adopter,
  and the package owns exactly four concepts; anything else lands in the
  adopter.
- [Adoption slice collides with parallel work] → additive-only until the last
  slice; the registry path is owned by no in-flight change; the slice is
  sequenced last and can be split out into its own change if timing shifts.
- [Single-shot effects are weaker than the paper's iterators] → every current
  Karta need (registration/withdrawal pairs) fits single-shot; the staged API
  is a compatible extension (an iterator is effects composed one step apart),
  deferred until a real mid-load interruption requirement exists.

## Migration Plan

No data, contract, or config migration: the runtime is new code, and the
registry adoption preserves observable behavior. Rollback for the adoption is
the pre-adoption reload path behind the existing rollback discipline; the
compose package itself needs no rollback (nothing depends on it until
adopted).

## Open Questions

- Should `Slot[T].Provide` also carry an optional metadata bag for future
  interception-style policy (paper Definition 26)? Deferrable — add when a
  policy consumer exists; slots can grow without breaking adopters.
- Should the reconcile entry type live in compose or in the adopter? Lean:
  compose defines the minimal entry contract; adopters extend. Decided at
  implementation time without spec impact.
