# Tasks

Capabilities advertise; planes derive. Per commit: the touched units green;
the oracle is "advertised == offered" holding structurally, plus 14's
regression.

## 1. The seam and the publishers

- [x] 1.1 Worktree.
- [x] 1.2 `zh/domain/capability.go` **2026-12-07:** `Capability`, `CapabilityRegistry` (`Publish` replaces by name; `For`; `ProviderFor` is live and de-duplicates — memory and knowledge share one provider), `RenderRoster`/`WithRoster`/`RosterNames`, `WardTools.Provider()`, the optional `CapabilityPublisher`. Tested: exactly the offered names, ungrouped tools under "engine", the marker filled or stripped, a nil registry offers nothing.: `Capability` (Name, Provider, Planes,
  Prompt, Policies) and `CapabilityRegistry`; purity tests cover it; a
  registry object the root hands to the pieces (a plain object, not a
  plate slot — nothing replaces it).
- [x] 1.3 The four publishers **2026-12-07:** tools piece (builtins + the live MCP executor as provider) and memory piece (memory + knowledge, the text moved from the seed file) publish at On; the product's ward provider publishes through the `CapabilityPublisher` relay; `TestMountPublishesEveryCapability`., each from its own shard: tools (builtins),
  memory (memory + knowledge tools, with the model-facing text moved out of
  the seed file), the ward host (the product's ward tools), the MCP live
  roster. A `daemon/boot` test: the mounted product's registry holds all
  four, each with a description.

## 2. The planes

- [x] 2.1 The research inventory **2026-12-07:** `SetCapabilities`; `TestResearchRosterComesFromTheRegistryAndAdvertisesWhatItOffers` — the construction-time provider's tool is NOT offered, a chat-only capability is not offered, the prompt's roster equals the offered set. reads the registry (planes: research);
  `boot.go` stops building `domain.Multi(builtins, alaya)`.
- [x] 2.2 The chat exchange **2026-12-07:** the chat plane iterates the registry's chat plane, binding the ward capability to the sticky host, guards as today; `TestAdvertisedEqualsOffered` (the system message's roster names == the request's tool defs, memory_remember among them, the capability's own text present). reads the registry (planes: chat) for its
  extra tools; `chatplane.go` stops hand-assembling ward + MCP (the ward
  and memory guards keep their per-plane application — follow-up C).
- [x] 2.3 The prompt: **2026-12-07:** `sysprompt.WithToolRoster()` places the marker after Tools; `boot.go` and the lean persona compose with it; the seed file keeps discipline and the delegation brief guidance, loses its lists and the "Coming" paragraph. the Tools section of every exchange renders the
  offered roster from the capabilities' own text, as a dynamic section in
  the Tools position; `tools.md` keeps discipline only and loses its list
  and its "Coming" paragraph.
- [x] 2.4 The guards as tests: **2026-12-07:** `TestChatRememberStoresARecord` — the model's `memory_remember` through the chat plane stores the record (agent/root provenance) and a later recall finds it. `TestAdvertisedEqualsOffered` over both
  planes; `TestChatRememberStoresARecord` (14's floor).

## 3. The record

- [x] 3.1 Specs (`capabilities` ADDED; `system-prompt`, `chat-modes`,
  `composition-root` MODIFIED) validated; the AGENTS.md files that
  describe the root and the planes say "mounts pieces, not lists"; each AC
  verified to FAIL first; the one-shot prints `ALL ACS MET`. **2026-12-07:**
  `ALL ACS MET` (exit 0, 12 min 59 s). On the way the one-shot found the
  WebKitGTK parity binary dying under `-race` (ThreadSanitizer vs. JSC's
  signal-based GC — 2 of 3 runs); the parity command is not under `-race`
  now, the reason beside it; the explainer was regenerated against the
  implemented tree (its boot.go excerpt had carried a retired name from
  the old comment).

## 4. Review and hardening

- [x] 4.1 Read-only `zbot-reviewer` over the change scope; every P0/P1
  fixed, each finding re-verified by running. **2026-12-07** (1 P0, 4 P1,
  9 P2): the P0 — the ward declaration's throwaway tools entered the
  research roster ahead of the sticky guarded plane (policy bypass, no ward
  events, cross-session bleed) — closed with `Capability.PlaneOwned` and a
  test that fails without it (every ward tool twice); the P1s — the roster
  rendered before the engine's extras (now per step, from everything the
  step offers), agent-named runs and children without a roster (every run's
  prompt now carries the marker), the legacy loop sending the literal
  marker (filled where its tools are known), the builtins offered on chat
  against the recorded operator direction (planes declared, not offered
  there), upgraded homes keeping the stale `tools.md` lists (a marker-gated
  rewrite of an unedited copy) — all fixed; the P2s: the roster names
  parsed only from the roster section, each capability's tools read once per
  render, `Publish` with a nil provider harmless, rule 3.1 per command with
  an explicit `race-exempt`, the stale comments, the daemon tests on the
  in-memory driver (20 back-to-back real LadybugDB opens failed 6/20), the
  chat ward binding under test, the spec's local-only caveat and its
  "slot" wording, the proposal's amendments.
- [x] 4.2 `task verify` green after the fixes — the one-shot printed `ALL ACS MET` (exit 0, 13 min 29 s) with the review round's tests inside (the plane-owned regression, the per-step roster, the tools.md upgrade, the chat ward binding, the per-command race gate).
