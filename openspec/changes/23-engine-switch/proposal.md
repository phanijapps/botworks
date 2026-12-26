# Proposal

## Why

The second engine exists (`engines/einohand`, 19) and nothing can use it:
the composition root (`daemon/boot`) names the eino engine's concrete type
in 22 places across 8 files and calls twenty eino-only setters on it; the
product binary built from `main` carries no einohand code (measured:
`strings agent-jk/bin/agent-jk | grep -c 'einohand: '` → 0). The owner's
decision stands: engines are chosen at **build time**, one per binary, no
config switch, `eino` never bloated. The owner has asked to use einohand;
this change is what makes that possible.

## What Changes

- **One tagged wiring file per engine in `daemon/boot`** — the shape
  `plan.md` (19) §8 v3 names: `engine_eino.go` (`//go:build !einohand`)
  keeps today's mount and Configure sequence whole (the twenty setters,
  the catalog and routing restore, the session-state and compactor wiring,
  the evidence reviewer, the model-proposal validator); `engine_einohand.go`
  (`//go:build einohand`) mounts `einohand.New(Deps{…})` on the seam slot
  with the same inputs it can take (the provider store, the store, the
  bus, the research plane as its capability provider, the roster snapshot,
  the hook runner, the input budget) and nothing it cannot: the eino-only
  recipes (evidence review, history admission, local-model fallback,
  restricted admission, the compactor) are not run; the routes that depend
  on them keep answering the documented `unavailable`.
- **The shared recipe speaks only the seam.** The eino-typed parameters of
  `wireSessionModel` / `wireResearchPath` / `recoveryRecipe` /
  `intentRecipe` move behind the tagged files: each build hands the shared
  code a `domain.AgentEngine` and a small `engineExtras` struct (the
  eino build fills it; the einohand build leaves it nil and the callers
  skip what is nil).
- **Build targets, both measured:** `build:agent-jk-hand` and
  `build:daemon-hand` (`-tags einohand`); `task gates`, `lint:daemon` and
  `test:daemon` run under both tags; the conformance suite runs against
  both product binaries (`test:conformance:product-hand`).
- **Nothing user-facing changes in the UI in this change.** The UI reads
  `tool_call.tool` — for einohand that is the inner name of an executed
  verb, or `bash` for a refusal; the command's own text on the card (the
  owner's transparency rule) needs a contract field and is change 24.
- **The switch is a build, not a setting:** `config.yaml`'s `engine_loop`
  is an eino-build key (ignored, with a boot-time notice, under einohand);
  `engine` keeps its value either way.

## Capabilities

### New Capabilities

None (the `engines` capability of 18 and `einohand-engine` of 19 already
state the rules this change obeys).

### Modified Capabilities

- `einohand-engine`: the engine is selected at build time by the
  `einohand` tag; the eino build never contains einohand code and the
  einohand build never contains eino code.
- `composition-root`: the recipe mounts the engine the build selects, from
  one tagged wiring file per engine; the shared recipe speaks `AgentEngine`.
- `agent-engine`: the eino-only obligations (the ADK spine, exact-evidence
  replay and re-authorization, approved rereads, summary admission, the
  reclaim pass) are scoped to the eino build.
- `config-plane`: `engine_loop` is read by the eino build only.

## Impact

**Code.** `daemon/boot`: two new tagged files; the eight files that name
the eino type today stop doing so outside `engine_eino.go`. `Taskfile.yml`:
the `-hand` targets and the both-tags gates/lint/tests. No change to either
engine. No contract change.

**Specs.** Four capabilities modified.

**Docs.** `daemon/boot/AGENTS.md` (the two wiring files); the root
`AGENTS.md` (the map's engines lines say how each is built; the
Verification section names the `-hand` targets); `docs/product/
product-context.md` records that the product ships as two builds.

**Gates.** `scripts/gates.sh` vets the daemon under both tags (a build
that does not compile is a failure) and checks each build's dependency
closure carries one engine — the default never reaches einohand, the hand
build never reaches eino — with a positive control (a closure that found no
engine measured nothing).

## Decisions for you

"approved: 23" takes the defaults.

- **The hand build is a first product build, not yet your daily one:** its
  UI shows `bash` on refusal cards and inner names on executed verbs; the
  command text on the card, the einohand shell (ward) and skills arrive
  with 24, 20 and 20. Default: build it, run the oracle on it, keep `eino`
  as the build the window launches until you say otherwise.
- **Conformance on both builds is in this change** (the "no mishaps"
  standard): the suite's research path gets a deterministic fake-model
  scenario so a one-schema run is proven on the hand build too.
