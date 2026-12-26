# Proposal

## Why

Change 14 found one gap and, in its fix, named the pattern that produced
it. In Quick Chat the model called `memory_remember` and the daemon answered
`error: unknown tool "memory_remember"`: the persona's Tools section
advertises the memory tools, the research plane offers them, the chat plane
does not. Nothing could notice, because **four independent lists describe
"what tools exist" and nothing ties them together**:

| # | The list | Where it lives | Who writes it |
|---|---|---|---|
| 1 | the implementation — each capability's tool provider | `tools.BuiltinProvider`, `alaya.System.ToolProvider`, the ward host's `Tools()`, the MCP executor | the shard |
| 2 | the root's wiring, once per consumer | research: `boot.go` `domain.Multi(builtins, alaya)`; chat: `chatplane.go` (ward + MCP, hand-built); delegations: per-agent `spec.Tools` allowlists | the composition root, by hand |
| 3 | the prompt — a seeded section file that lists the tools the model is told it has, plus a "Coming (not yet available)" paragraph | `seedassets/prompts/tools.md` | a file |
| 4 | guards and allowlists, applied differently per plane | `NewWardGuard`, `NewMemoryGuard`, `FilterTools(toolAllow)` | the root again |

Every new capability must be threaded through every plane *and* the prompt
file; every new plane must re-list every capability and re-apply every
guard. That is "engine seeding", and it is the root knowing all of it — which
it cannot, as the operator put it: plugins should be independent and
advertise their capabilities.

The plate already holds the seed of the answer twice — the tools piece's
live `ExecutorSlot` + `Specs func()` roster (07) and `registrypiece` for
skills — each as a one-off. This change generalizes it: **capabilities
advertise; planes derive.**

## What Changes

1. **A capability seam in `zh/domain`** (pure, stdlib): a `Capability` —
   `Name`, the `Provider` of its tools, the `Planes` it is for (research,
   chat, delegation, …), the model-facing `Prompt` fragment its piece owns,
   and `Policies` it declares — and a `CapabilityRegistry` that holds the
   published set. The piece that implements the tools writes what the model
   will read about them.
2. **The four providers publish**: the tools shard (builtins), the memory
   shard (memory + knowledge tools), the ward host (ward tools, from the
   product), the MCP roster (the live `Specs`). Each publishes from its own
   shard at mount — never from the root.
3. **Every plane derives two things** from the registry: its **roster**
   (capabilities whose planes include it) and the **Tools roster section of
   its prompt**, rendered from exactly the capabilities offered in that
   exchange — as a dynamic section, the way Task Analysis and Skills already
   are. "Advertised == offered" becomes structural: the thing 14 wanted to
   test for cannot be violated. The static `tools.md` goes back to what the
   spec calls it — tool discipline — without the hand-kept list; the
   "Coming" paragraph is rendered from capabilities whose piece is not
   mounted, or omitted: a product decision the spec makes once (omitted).
4. **The root mounts pieces, not lists**: `boot.go` no longer builds
   `domain.Multi(builtins, alaya)`; `chatplane.go` no longer hand-assembles
   ward + MCP. They read the registry. The research plane and the chat
   plane are the two consumers this change moves.
5. **The regression 14 found is the acceptance floor**: the chat exchange
   offers every memory tool its persona names; a `memory_remember` through
   the chat plane stores a record.

Out of scope, named as follow-ups so the shape is known: **(B)**
delegations — per-agent allowlists become capability filters (the registry
is the source; today's `spec.Tools` lists stay as they are; children's
prompts DO get the roster of what they offer — that part landed in 15);
**(C)** the guards as declared policies applied uniformly by the consumer
(the `Capability.Policies` field exists for it; today's guards keep their
per-plane application); **the TUI** as a third consumer; the final
chat round, which offers no tools and still carries the roster (pre-
existing, unchanged).

## Impact

- `zh/domain/capability.go` (the seam; purity tests cover it); the registry
  (a plain object the root creates and hands to the pieces — not a plate
  slot; nothing publishes a replacement for it); publishers in
  `shards/tools`, `shards/memory/alaya`, the ward host (`agent-jk`), the MCP
  roster; consumers in `shards/engine/eino` (the research inventory), the
  prompt composer (`shards/engine/sysprompt`), `daemon/chat` (the lean
  exchange's extra tools); `daemon/boot` creates the registry and stops naming
  tools; the seed asset loses its list. Specs: `capabilities` ADDED;
  `system-prompt`, `chat-modes`, `composition-root` MODIFIED. No contract
  change (tool calls flow as they do today). The operator's data does not
  change.

## Amendments (2026-12-07, during implementation and the review round — each from running)

- **Plane-owned capabilities.** The ward capability's provider is a
  declaration (names and descriptions from a throwaway host); the review
  found it entering the research roster AHEAD of the engine's sticky,
  guarded ward plane — the unguarded copy executed (a P0). A `PlaneOwned`
  flag now makes the registry's plane provider skip it; the engine's ward
  seam supplies the run's host's tools, the chat plane binds them to its
  sticky host. Proven by a test that fails without the flag (every ward
  tool offered twice).
- **The roster is rendered where the offer is known**: inside each ADK step
  from plane + the engine's extras + the skill tool (the first cut rendered
  from the plane alone, before the session-state tools existed); in the
  legacy loop where its tools are; and every run's prompt carries the marker
  (an agent's body — an agent-named root or a delegated child — gets it
  appended), so "advertised equals offered" holds for children too.
- **The builtins are not on the chat plane** — the recorded operator
  direction (no clock/echo on the lean surface), now the builtin
  capability's own declaration rather than the root's wiring; the first cut
  had offered them everywhere.
- **Upgraded homes**: an unedited pre-15 `tools.md` (the hand-kept list and
  the "Coming" paragraph) is rewritten once under a marker, as the honesty
  and effort seed upgrades do; an operator-edited copy is left alone.
- **The capability text is code.** The tool guidance moved from a seeded,
  operator-editable prompt file into the pieces' Go source — the point of
  the change (the piece that implements the tools writes what the model
  reads) and a loss of operator editability of that text; `tools.md` stays
  editable for discipline.
- **Local-only chat sessions** advertise `memory_remember` and refuse it at
  call time (the memory guard), as before for MCP memory tools; the research
  plane drops the write instead. Follow-up C unifies the two postures.
- **The parity test is not under `-race`** (ThreadSanitizer and WebKitGTK's
  signal-based GC abort each other — 2 of 3 runs died inside WebKit's main
  loop); rule 3.1 now checks per command and requires an explicit
  `race-exempt: <reason>` above an un-raced `go test`.
