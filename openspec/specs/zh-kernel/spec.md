# zh-kernel Specification

## Purpose

The harness's pure contracts: the types every shard may name, with no
behavior that belongs to a shard.

## Requirements

### Requirement: Pure contracts

`zh/domain` SHALL import the standard library only. It SHALL contain
contracts and their pure helpers — never storage, transport, a client,
or a shard's implementation.

#### Scenario: Purity holds

- **WHEN** `go list -deps ./domain` is inspected
- **THEN** it contains only standard-library packages and `domain` itself

### Requirement: Copied by reference, not by weight

A type SHALL exist in `zh/domain` only if a shard's copied code names it
or a later shard's seam requires it. The kernel SHALL NOT carry types
that no copied code references.

#### Scenario: No orphan contracts

- **WHEN** `deadcode -test` runs over `zh/` and the tools shard
- **THEN** no exported `domain` type is reported unreachable
