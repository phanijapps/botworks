# Proposal

## Why

The goal doc's founding sentence: "Two trees coexist until the new one
runs the full conformance suite against a real daemon — that day the
donor is deleted." That day. The product binary (`agent-jk`, with its UI)
and the headless daemon (`zbotd`) both pass the client conformance suite
(21 and 20 scenarios, the ward scenarios inverting exactly); the CLI's
own conformance-driven tests pass against the product; every shard,
the daemon and the product build and test standalone with rule 6.x
enforced; the deadcode allowlist is at its floor. The donor is now
891 tracked files nothing in the new tree imports — except the one thing
that was never the donor's to own: the vendored LadybugDB driver and its
extensions, parked under `backend/third_party/` because that is where the
donor's `go.mod` could reach them.

This change deletes the donor and, in the same stroke, gives the new tree
the three things it still borrowed from it: the vendored driver's home,
the lint config, and the gates' framing (which measured the donor first
and the new tree "beside" it). It also archives changes 01–09 — their
deltas become the specs — and re-points every document, skill, roster
and task that names the donor as a live path.

## What Changes

- **`third_party/` at the top level** (gitignored, as today): the vendored
  `go-ladybug` driver and `ladybug-ext` extensions move out of
  `backend/third_party/`. `go.work` lists `./third_party/go-ladybug`; the
  three `replace` directives (memory shard, daemon, product) point there.
  The vendoring tool (`backend/tools/lbug-setup` — it imports the driver,
  so it must live in a module that requires it) moves to
  `shards/memory/tools/lbug-setup`; `task setup:alaya` runs it from there,
  vendoring into `third_party/ladybug-ext`. A fresh clone still needs
  `task setup:alaya` once before any module builds — true today, now
  without the donor.
- **`golangci.yml` at the repo root** (was `backend/.golangci.yml`); every
  lint task and the hygiene ratchet use it.
- **`backend/` is deleted** — 891 tracked files: the donor's copies of
  every package the new tree now owns, its two binaries (`zhd`, `zbotd`),
  its CLI (moved in 09), its test suites, its `AGENTS.md`.
- **`scripts/backend-gates.sh` → `scripts/gates.sh`**, re-scoped: no
  `cd backend`; the donor-only rows retired (the LOC grandfather list of
  donor paths; the rename-seam allowlist's `backend/` entries — the seams
  themselves go with the tree; the donor's deadcode count); rules 1.1
  (LOC), 2.2 (ctx), 5.3 (codegen drift: apigen + the daemon's client +
  the TS schema), 5.5 (the CLI), 5.7 (retired names: archives + rule
  texts only) and 6.1–6.4 enforced over the new tree alone.
  `scripts/hygiene-gates.sh`: no `cd`; deadcode baseline 8 → 0 (the
  donor's count) — the ratchet goes DOWN.
- **Taskfile**: the donor tasks go (`build`, `lint:backend`,
  `test:backend`, `gates:backend`, `budget:backend`,
  `test:conformance:donor`, `test:alaya:ladybug`, `test:alaya:recall*`,
  `dev:backend`); `fmt` and `verify` cover the new tree; codegen's donor
  apiclient step ends (the donor's suite is gone with it).
- **Changes 01–09 archived** (`openspec archive`): their deltas merge into
  `openspec/specs/`. The long-standing rule-5.7 red (04's `tasks.md`
  naming "chitta" in its own falsification record) resolves under
  `archive/`.
- **Specs naming the donor**: MODIFIED deltas where a live requirement
  names `backend/` or `internal/` paths (`agent-conventions`,
  `dev-workspace`, `cli`, `dev-agent-tooling`, `domain-model`);
  `dev-backend-quality` (the donor's quality rules — LOC grandfathers,
  its runtime budget) is REMOVED with the tree it governed; the rules
  that still apply live in `go-rules.md`.
- **Docs and tooling** re-pointed: root `AGENTS.md` (the Repository Map
  loses `backend/`; Verification loses its donor bullets; "two trees
  coexist" is replaced by the fact), the goal doc, `go-rules.md` (the
  donor-only rules retired; 6.x all enforced), `README.md`, the
  `.agents/skills/*` that name `backend/internal/…`, the `.pi/agents/*`
  and `.codex` rosters, `openspec/config.yaml`, `docs/*`.

### Decision — retire now, on the suite's evidence

09 recorded the condition as "a release cycle." The operator approved
retirement on the evidence the suites produce — both binaries pass the
conformance suite; the deadcode allowlist is at its floor; every boundary
is enforced — rather than wait a cycle with nothing left to measure.

### Decision — the vendored driver is NOT committed

The LadybugDB driver (31 MB) and its extensions (4.6 MB) stay
gitignored, vendored by `task setup:alaya` from the module that requires
them — the memory shard. Committing 36 MB of third-party source would
make the repo its mirror; the constitution's local-first rule is about
`~/.zbot`, not the repo, but the donor's choice (vendor once per machine)
was right and stays.

### NOT in this change

`desktop/` (the Wails shell — a webview over the embedded UI, if wanted
at all). Any feature.

## Impact

- Deleted: `backend/` (891 files). Moved: `third_party/*`,
  `tools/lbug-setup`, `.golangci.yml`; `backend-gates.sh` → `gates.sh`.
- Every module's `go.mod`/`go.work` touched (replaces); every lint task
  and the hygiene ratchet (config path); the Taskfile loses ~10 tasks.
- Specs: 01–09 archived; five specs MODIFIED, one REMOVED.
- Risk: low per step, wide in total — a deletion with a hundred
  re-points. The oracles already exist: `task verify` (which this change
  makes meaningful: it will cover the whole repository), the conformance
  suites, the module builds on a fresh clone after `setup:alaya`.
