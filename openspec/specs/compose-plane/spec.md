# compose-plane Specification

## Purpose

The compose plane: the contract a shard plugs into. Slots carry values
between pieces that never import each other; scopes make every
registration reversible; the plate runs each piece's lifecycle.

## Requirements

### Requirement: Reversible registration

Every registration a piece makes SHALL go through a `Scope` and return a
disposer that fires at most once. A scope's disposers SHALL run newest-first
when the scope closes and SHALL NOT touch any other scope's effects.

#### Scenario: Disposal is once-only and LIFO

- **WHEN** a piece registers A then B and is unmounted
- **THEN** B's undo runs before A's, and each runs exactly once

### Requirement: Typed slots with provider identity

A `Slot[T]` SHALL hold at most one binding. Providing an already-bound slot
SHALL fail without disturbing the existing binding. Each provision SHALL
carry a fresh provider id, so a binding re-provided with an equal value
SHALL still count as a change.

#### Scenario: Equal value, new provider, counts as a change

- **WHEN** a slot's binding is withdrawn and re-provided with an equal value
- **THEN** consumers of that slot re-form against the new provider

### Requirement: Reactive activation

A piece SHALL activate only once every slot in its `Needs` is provided, and
SHALL deactivate when any of them is withdrawn. A piece whose needs are
unmet SHALL remain dormant without error.

#### Scenario: Dormant is not a failure

- **WHEN** a piece needs a slot nothing provides
- **THEN** it stays dormant and the plate reports no failure

### Requirement: Committed view and drain before withdraw

While loaded, a piece SHALL read its needs through the bindings it activated
against — the frozen values, stable through its own teardown. A provider
SHALL withdraw its bindings before any of its other undos run, and those
undos SHALL run only after every dependent has finished unloading.

#### Scenario: A consumer drains before its provider undoes

- **WHEN** a provider with a loaded dependent is unmounted
- **THEN** the dependent completes unloading before any of the provider's
  non-binding undos run

### Requirement: Inertial transitions, sticky failure

A piece SHALL run at most one transition at a time; a change arriving
mid-transition SHALL apply after it lands. A failed `On` SHALL undo
everything it registered and SHALL NOT be retried until its needs change.

#### Scenario: A failed load leaves nothing behind

- **WHEN** a piece's On registers an effect then returns an error
- **THEN** that effect is undone, nothing is published, and no retry
  occurs while the environment is unchanged
