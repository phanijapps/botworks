# Spec Delta

## Purpose

What the UI's production bundle is built with and what that costs: Vite's
Rust toolchain and nothing else from the JS pipeline, a bundle that stays
within its size, a build time that is budgeted where measurement is
honest, and an interaction suite that owns every unhandled page error.

## ADDED Requirements

### Requirement: The production bundle is built by Vite's Rust toolchain

The UI SHALL build with Vite 8 or later on its Rust pipeline — Rolldown
for bundling, Oxc for transforms and minification, Lightning CSS for
styles — and its dependency tree SHALL carry no esbuild and no Rollup
package. A unit test SHALL read the lockfile and fail when either is
present or when Rolldown or Lightning CSS is missing, so a dependency
cannot bring the JS pipeline back unnoticed. The toolchain's versions
SHALL be declared in `package.json` within their major.

#### Scenario: The tree carries the Rust pipeline only
- **WHEN** the lockfile is read after a frozen install
- **THEN** it names `rolldown` and `lightningcss` packages and no `esbuild` or `rollup` package

#### Scenario: A stray JS-pipeline dependency is caught
- **WHEN** a dependency that brings esbuild or Rollup into the tree is added
- **THEN** the toolchain test fails naming the package

#### Scenario: The build names its toolchain
- **WHEN** `vite --version` runs in `agent-jk/ui`
- **THEN** it reports a Vite 8 or later version and `package.json` declares `vite` in that range

### Requirement: The bundle's size is budgeted

The production build's output SHALL stay within recorded budgets —
JavaScript ≤ 480 kB and CSS ≤ 116 kB across `dist/assets` — measured by a
script that `task check:frontend` runs after the build, so a minifier
change or a growing dependency fails `task verify`. Each budget SHALL
carry, beside its value, the date and the measurements it was set from.

#### Scenario: A build within budget passes verification
- **WHEN** the built JavaScript is at or under 480 kB and the CSS at or under 116 kB
- **THEN** `task check:frontend` succeeds and reports the sizes

#### Scenario: A growing bundle fails verification
- **WHEN** the built JavaScript exceeds 480 kB or the CSS exceeds 116 kB
- **THEN** `task check:frontend` fails naming the asset and its size against the budget

### Requirement: Build time is budgeted by an explicit task, not by verification

`task budget:frontend` SHALL build three times and fail when the median
wall time exceeds 7.0 s, printing all three; the threshold SHALL carry
its date and measurements beside it. `task verify` SHALL NOT enforce a
wall-clock budget for the build: its duration varies with machine load
(measured on one commit: 3.0 and 4.3 minutes for the same suite), and a
gate there would fail for reasons that are not the code.

#### Scenario: A build within the time budget
- **WHEN** `task budget:frontend` runs on a quiet machine and the median of three builds is at or under 7.0 s
- **THEN** the task succeeds and prints the three times

#### Scenario: A slower build is named
- **WHEN** the median of three builds exceeds 7.0 s
- **THEN** the task fails printing the three times and the threshold

#### Scenario: Verification does not enforce time
- **WHEN** `task verify` runs on a loaded machine
- **THEN** it enforces the bundle's size and the build's success, and nothing about how long the build took

### Requirement: The interaction suite fails on any unhandled page error

The shared Playwright fixture SHALL record every uncaught exception every
page raises during a test and fail that test naming the first one, so the
suite's pass means zero unhandled page errors. The guard SHALL be the
suite's own: whether the dev server forwards browser errors to its
terminal is a convenience, never the check.

#### Scenario: A page error fails its test
- **WHEN** a page raises an uncaught exception during a test
- **THEN** that test fails with the exception's message, whatever its assertions said

#### Scenario: The suite passes with zero
- **WHEN** the interaction suite passes
- **THEN** no page raised an uncaught exception in any test

#### Scenario: The dev server's log is not the guard
- **WHEN** the dev server does not forward browser errors to its terminal
- **THEN** a page error still fails its test
