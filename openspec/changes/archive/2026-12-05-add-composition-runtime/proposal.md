# Proposal

## Why

The DeepSeek Harness study (`.review/deepseek-harness`, paper arXiv 2608.25512 —
"A Programming Paradigm for Spatiotemporal Composability") formalizes what Karta
currently improvises: dynamic composition where removing a component completely
reverts its effects (temporal composability) and where components declare and
reactively resolve dependencies (spatial composability). Karta's filesystem
control plane already hot-reloads, but teardown correctness rests on per-package
diligence; provider/engine swaps and the upcoming parallel children need
drain-before-withdraw and provider-identity semantics that are today hand-rolled
per call site. A Go-native composition runtime turns those into structural
guarantees — and lands cleanly while the goal-execution work proceeds on other
surfaces, because it is additive-only.

## What Changes

- New `backend/internal/compose` package (stdlib-only, `domain`-like purity):
  the Cordis paradigm's core discipline in Go, minus the platform parts Go
  cannot host.
- **Revertible effects**: one registration primitive that pairs every context
  mutation with its inverse; inverses compose LIFO; nested effects compose onto
  parents; disposal fires at most once.
- **Reactive coeffects**: typed dependency keys; provision is itself a
  revertible effect; every change is classified (activating / deactivating /
  neutral) against each consumer's declared requirements.
- **Fiber lifecycle**: an inertial state machine (inactive → loading → active →
  unloading, plus failed) with a committed view per fiber, provider-identity
  (not value) change detection, and dependent drain before any inverse runs.
- **Declarative reconciliation**: desired-state entries reconciled to live
  fibers with least-disruptive per-field dispatch and no imposed load order.
- **Property-test oracles** transcribed from the paper's metatheory: recovery
  exactness, provider-consumer ordering, guaranteed quiescence, and confluence
  (reconciliation order cannot change the endpoint).
- **One bounded adoption**: the registry as a single piece on the plate —
  `On` loads, watches and publishes it; `Off` stops the watcher and
  withdraws the binding, dependents drained first. Hot-reload itself stays
  the registry's own (unchanged) mechanism; the delta on `config-registry`
  is the plate's guarantees around it: a failed load leaves nothing,
  unmount stops the watcher, and the quiescent state is confluent across
  edit orders.
- Package `AGENTS.md` per the constitution; go-rules gates apply.

**Explicitly out of scope** (recorded so the boundary is deliberate): hot module
replacement / binary plugin loading (Go cannot evict modules), isolation realms
and interception metadata (multi-tenant plugin ecosystems; single-user product),
engine and memory provider selection-by-config (follow-up changes once this
runtime lands), and any OpenAPI contract change.

## Capabilities

### New Capabilities

- `composition-runtime`: reversible registration, typed dependency resolution,
  component lifecycle, and declarative reconciliation as engine-agnostic
  guarantees any daemon subsystem can adopt.

### Modified Capabilities

- `config-registry`: hot-reload gains the reversibility guarantee — a reload
  (or a failing reload) leaves no partial registrations, and the quiescent
  state equals a cold load of the final config tree, in any edit order.

## Impact

- **Code**: new `backend/internal/compose/**` (+ tests, + AGENTS.md); adoption
  touches `internal/registry`'s reload path and its wiring in `cmd/zbotd`.
  No `internal/engine`, `internal/chat`, `internal/server`, store, or frontend
  files — the in-flight `goal-execution-optimization` (engine/contract/session
  surfaces), `delete-wards`, `preserve-research-session-intent`, and
  `recover-research-synthesis` changes are untouched by every slice except the
  final registry adoption, which none of them owns.
- **Contract**: none. No `contracts/openapi.yaml` change, no client
  regeneration, no SSE event additions in this change.
- **Behavior**: zero user-visible change until the adoption slice; even then,
  the registry's externally observable reload behavior stays the same — the new
  guarantee is internal completeness (no leaked registrations after a reload
  or failed reload).
- **Docs**: `backend/internal/compose/AGENTS.md`; a short architecture note
  referencing the paradigm's source (paper + harness checkout) and the
  obligations the runtime does not check (inverse correctness, per-key
  commutativity) so the next agent inherits the fine print.
