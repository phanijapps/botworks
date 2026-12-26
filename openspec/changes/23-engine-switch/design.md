# Design

## Context (read at `main` `99a786c`)

- **The composer names the eino engine in 22 places across 8 files**
  (`daemon/boot/boot.go, catalog.go, evidence_review.go, intentwiring.go,
  mount.go, researchpath.go, session_eviction.go, session_state_wiring.go`):
  15 the concrete type, 19 the evidence-review types, `New` ×3, and one
  each of `RunOptions`, `LoopADK`, `LocalModelFallback`,
  `RestrictedModelAdmission`, `EvidenceReviewer`. It calls twenty setters
  that einohand does not have (`SetCapabilities`, `SetWardProvider`,
  `SetDepthCap`, `SetParallelLimit`, `SetLoop`, `SetResolvedCloudModel`,
  `SetPinnedModelPolicy`, `SetModelProposalValidator`, `SetHookRunner`,
  `SetSessionState`, `SetHistoryAdmission`, `SetEvidenceReviewer`,
  `SetCompactorFactory`, `SetLocalModelFallback`,
  `SetRestrictedModelAdmission`, `SetMCPTools`, `SetMCPAdmission`,
  `ActiveWardName` …).
- **The seam is already the slot's type** (18): `mount.go` creates
  `compose.NewSlot[domain.AgentEngine]`; the intent and recovery pieces
  read the seam; the wrapper takes any `AgentEngine`.
- **einohand's `Deps`** (19): `Providers`, `Store`, `Bus`, `Tools`
  (a `domain.Provider`), `Snapshot`, `Hooks`, `InputBudget`, `MaxSteps`,
  `SystemPrompt`, `NewModel`. It has no setters.
- **Build tags are precedent** in the tree (`agent-jk/wardtools/*_unix.go`,
  `desktop`'s `DESKTOP_TAGS`, the UI's `embedui`); `task build:agent-jk`
  already builds with `-tags embedui`.
- **The product binary carries no einohand code today** (`strings … |
  grep -c 'einohand: '` → 0).

## Goals / Non-Goals

**Goals.**

1. The product and the headless daemon each build in two flavours: `eino`
   (the default, byte-for-byte today's behaviour) and `einohand`
   (`-tags einohand`), one engine per binary, neither containing the other.
2. The shared recipe speaks only `domain.AgentEngine` and the seam slot;
   every eino-typed line lives in `engine_eino.go`.
3. Gates, lint, tests and the conformance suite run under both tags.

**Non-Goals.** Any change to either engine; the UI projection of a command
(24: a contract field); the einohand shell and skills (20); the context
view (21); threads and feeds (22); a runtime switch; both engines in one
binary.

## Decisions

### D1. One tagged wiring file per engine; the shared recipe speaks the seam

`daemon/boot/engine_eino.go` (`//go:build !einohand`) and the three files
tagged with it (`session_state_wiring.go`, `session_eviction.go`,
`evidence_review.go`) carry everything that names `einoengine.*`:
`mountEngine` (today's `enginepiece.Deps` + Configure callback, whole),
the routing policies, the compactor and session-state wiring, the evidence
reviewer, the model-proposal validator, the MCP executor's adoption, the
recovery recipe and the droppers. `engine_einohand.go`
(`//go:build einohand`) mounts `einohand.New(Deps{…})` on the seam slot and
leaves the eino-only members nil. Both expose one function to `boot.go`,
`(*mounts).mountEngine(ctx, inputs, kit)`, and fill the same `engineKit`
(`engine_mount.go`): the catalog and the budget always; the ward binder,
the ward re-entry, the active-ward name (eino; a stub naming no ward under
einohand), the model-proposal validator, the
MCP executor's adoption, the recovery recipe and the droppers only where
the engine has them. `progressiveSkills` is a kit field the intent recipe
reads.

*Alternative:* a runtime switch with both engines compiled in. *Rejected:*
the owner's decision — build time, `eino` never bloated. *Alternative:* an
engine registry/factory. *Rejected:* one binary would still carry both.

### D2. What einohand gets, and what it does not

Inputs it takes: the provider store, the store, the bus, the research
capability plane as its `Tools` provider (so `memory_*` / `knowledge_*`
reach it through the same plane), the roster snapshot (agent allowlists
and prompts), the hook runner, the input budget, the model builder. It
does not get: wards (the shell arrives in 20 — a ward-less goal run is a
valid state; ward deletion and eviction answer `unavailable`; a bound
session's runs proceed unhosted; the intent prompt carries no ward step),
session-state feeds (22), the plan tools (22), the evidence reviewer and
synthesis retry (the routes answer `unavailable`, as the first engine's
own "not mounted" states do), MCP admission and history (receipts are
eino's inner workings). A budget the router cannot resolve fails the run
closed (a one-byte ceiling), said once per binding — never "no guard".

### D3. Both builds are measured

`build:agent-jk-hand` / `build:daemon-hand`; `gates` vets `daemon`
under both tags and checks each build's closure carries one engine (the
default never reaches einohand, the hand build never reaches eino);
`check:daemon-hand` lints and tests under the tag (the hygiene ratchet's
lint row is untagged); `verify` runs `test:conformance:product` and
`test:conformance:product-hand`.
The UI is untouched.

### D4. A conformance scenario proves the one-schema run on the hand build

The product conformance suite's research path gets a deterministic
fake-model scenario, `research.one-schema-run` (a build-configuration
scenario with no client half in the manifest, like `wards.unwired`). It
drives the real binary: a research session's goal run against a scripted
loopback model (the intent analysis answered 500 — its failure is a valid
run state). On the hand build it asserts every request that carried a
`bash` tool carried exactly one definition and that the `karta help` round
is a tool row reading as help's answer; on the eino build it asserts the
run completes. The raw command never reaching the transcript is change
24's contract field, not asserted here.

## Risks / Trade-offs

1. **Two builds to keep green** — the cost of "one engine per binary";
   the oracle runs both.
2. **The hand product is early**: refusals read as `bash` cards; the
   ward shell, skills, the view and threads are 20–22. Stated in the
   proposal; `eino` stays the window's build until the owner switches.

## Migration Plan

None: the default build is unchanged; the hand build is new.

## Open Questions

None beyond the proposal's two defaults.
