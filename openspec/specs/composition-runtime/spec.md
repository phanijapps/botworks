# composition-runtime Specification

## Purpose

The engine-agnostic composition runtime: reversible registration, typed
dependency resolution, component lifecycle, and declarative reconciliation as
structural guarantees (the Cordis paradigm's core discipline, realized in Go),
available to any daemon subsystem without coupling it to a plugin framework.

## Requirements

### Requirement: Reversible registration

The runtime SHALL expose one registration primitive through which every context
mutation passes: the caller performs the mutation and returns its inverse; the
runtime SHALL hold that inverse and return a disposer that withdraws exactly
that mutation. A disposer SHALL fire at most once; a second call is a no-op.
Disposers of registrations made by one owner SHALL run in last-in-first-out
order. A registration made while another owner's registrations are live SHALL
compose independently: disposing one owner's registration SHALL leave the
other's registrations intact and functional.

#### Scenario: Disposal is once-only

- **WHEN** a disposer is invoked twice
- **THEN** the underlying inverse runs exactly once

#### Scenario: LIFO within one owner

- **WHEN** an owner registers mutations A then B, then disposes the owner
- **THEN** B's inverse runs before A's inverse

#### Scenario: Independent owners

- **WHEN** two owners each register a mutation and one owner is disposed
- **THEN** the surviving owner's registration still works and its mutation is
  still in effect

### Requirement: Provision is a revertible dependency

The runtime SHALL expose typed dependency keys: providing a key is itself a
reversible registration whose inverse withdraws the binding; reading a key
returns the value of the currently provided binding or reports absence. A key
SHALL resolve to at most one provider at a time; providing a key that is
already provided SHALL be rejected without disturbing the existing binding.

#### Scenario: Withdrawal restores absence

- **WHEN** a provided key's disposer runs
- **THEN** the key is absent afterwards and readers observe the absence

#### Scenario: Double provision is rejected

- **WHEN** a second provider attempts to provide an already-provided key
- **THEN** the attempt fails, the original binding is unchanged, and the
  rejected provider holds no registration

### Requirement: Reactive satisfaction

Each consumer SHALL declare the keys it requires. The runtime SHALL classify
every dependency change against each declaration as activating, deactivating,
or neutral, and SHALL activate a consumer only while every declared key is
provided, and deactivate it when any declared key is withdrawn. A consumer
whose declared keys are not all provided SHALL remain dormant without error.

#### Scenario: Activation on completion

- **WHEN** a consumer declares keys A and B, A is provided, then B is provided
- **THEN** the consumer activates at the moment B becomes provided, not before

#### Scenario: Deactivation on withdrawal

- **WHEN** any one key a consumer depends on is withdrawn
- **THEN** the consumer deactivates, even though its other keys remain provided

#### Scenario: Dormant dependency is not an error

- **WHEN** a consumer's declared key is never provided
- **THEN** the consumer stays dormant and the runtime reports no failure

### Requirement: Provider identity change detection

A change in which key's provider supplies a binding SHALL be detected by
provider identity, not by value equality: a binding re-provided by a different
provider counts as a change even when the new value equals the previous one.
Dependents of that key SHALL be treated as requiring reactivation.

#### Scenario: Equal value, new provider

- **WHEN** a key's binding is withdrawn and re-provided by a different
  provider with an equal value
- **THEN** dependents of that key reactivate against the new provider

### Requirement: Committed view for a consumer's lifetime

While a consumer is loaded, it SHALL read its declared keys through the
bindings it activated against (its committed view), including during its own
teardown, even if a replacement binding becomes available mid-flight.

#### Scenario: Teardown reads stable bindings

- **WHEN** a consumer is unloading and a new provider supplies its key during
  the unload
- **THEN** the unloading consumer's teardown still reads the binding it
  activated against

### Requirement: Dependent drain before withdrawal

A provider SHALL NOT run its own teardown inverses while any loaded consumer
still reads the provider's bindings: withdrawal SHALL first deactivate the
dependents and wait for their teardown to complete.

#### Scenario: Consumer drains before provider inverts

- **WHEN** a provider with a loaded dependent is withdrawn
- **THEN** the dependent completes its deactivation before any of the
  provider's registration inverses run

### Requirement: Inertial lifecycle transitions

Consumer transitions (loading, unloading) SHALL be inertial: once begun, a
transition runs to completion before the next transition starts; a dependency
change observed mid-transition is acted on only after that transition lands.
A consumer whose loading failed SHALL enter a failed state with the error
recorded and SHALL NOT be automatically retried against an unchanged
environment.

#### Scenario: Mid-transition change queues, not races

- **WHEN** a dependency change arrives while a consumer is mid-load
- **THEN** the load completes (or fails) first, and the change is applied
  afterwards

#### Scenario: Failure is sticky without retry

- **WHEN** a consumer's load fails
- **THEN** the consumer reports failed with the error and no automatic retry
  occurs while the environment is unchanged

### Requirement: Declarative reconciliation confluence

A desired state expressed as entries (identity, component, and configuration)
SHALL be reconciled to live consumers with the least disruptive per-entry
action (none, reload, reconfigure, disable, enable). Reconciliation SHALL NOT
require an explicit load order: entries whose dependencies are not yet provided
load concurrently and activate reactively. Two reconciliations of the same
final desired state applied in different edit orders SHALL converge to the
same quiescent set of loaded consumers with the same effective bindings, and
that quiescent state SHALL equal the state reached by loading the final
desired state from scratch.

#### Scenario: Order independence

- **WHEN** the same final desired state is reached by two different edit
  sequences
- **THEN** both converge to the same quiescent consumers and bindings

#### Scenario: Failing entry is isolated

- **WHEN** one entry fails during reconciliation
- **THEN** other entries still reconcile and the failed entry holds no
  partial registrations

### Requirement: Agnostic foundation boundary

The composition runtime SHALL NOT import any other daemon package (no store,
engine, chat, server, eventbus, or registry imports); consumers and adopters
depend on it, never the reverse. The runtime SHALL NOT change any
user-observable daemon behavior by its mere presence.

#### Scenario: Purity is enforced

- **WHEN** the backend gates run over the composition runtime package
- **THEN** no daemon-internal import appears in it
