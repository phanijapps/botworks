# retire-the-donor Specification

## Purpose

TBD - created by archiving change 10-retire-the-donor. Update Purpose after archive.

## Requirements

### Requirement: One tree

`backend/` SHALL NOT exist. No file outside `openspec/changes/archive/`
and the dated records (the change summaries, the handoff log, the
founding docs, the gate scripts' dated notes) SHALL name `backend/` as
a live path, and no Go
file SHALL carry a `"backend"` string literal (a path segment waiting to
be joined). The vendored LadybugDB driver, its engine library and its
extensions SHALL live under `third_party/` (gitignored) and SHALL be
produced once per machine by `task setup:alaya`, from nothing.

#### Scenario: The donor is gone

- **WHEN** `git ls-files backend` runs
- **THEN** it lists nothing

#### Scenario: A fresh clone builds after setup

- **WHEN** on a fresh checkout `task setup:alaya` has run once (a shallow
  checkout of the pinned upstream driver commit, its engine download at
  the pinned release, the extension copy the vendoring tool discovers
  from the engine itself, the embedding model)
- **THEN** `third_party/go-ladybug` and `third_party/ladybug-ext` exist,
  zh, every shard, the daemon and the product build standalone
  (`GOWORK=off`), and the memory shard's real-LadybugDB suite passes

### Requirement: `task verify` covers the whole repository

`verify` SHALL run only tasks of the one tree — no donor build, lint,
test, budget or suite — and SHALL be green. The gates SHALL measure the
one tree alone and fail closed; the hygiene deadcode baseline SHALL drop
by the donor's count.

#### Scenario: No donor task remains

- **WHEN** `verify`'s task body is read
- **THEN** none of `lint:backend`, `test:backend`, `gates:backend`,
  `budget:backend`, `test:conformance:donor`, `test:alaya:ladybug`,
  `dev:backend` appears, and no `scripts/backend-gates.sh` exists

### Requirement: Every change is archived

Changes 01–09 SHALL be archived with their deltas merged into
`openspec/specs/`; the retired-names rule SHALL be green.

#### Scenario: The archive holds the history

- **WHEN** `ls openspec/changes` runs
- **THEN** only `archive/`, `README.md` and this change remain, and
  `openspec/specs/` carries `compose-plane`, `daemon`, `agent-jk`,
  `clients`, `composition-root` (and the rest 01–09 delivered)
