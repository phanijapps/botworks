---
id: docs.architecture.design.core-beliefs
title: Core beliefs
type: design
area: architecture
status: active
summary: These are the priorities behind Karta’s design and engineering decisions.
tags: [reference, memory, wards, providers, contract, frontend]
updated: 2026-12-12
---
# Core beliefs

These are the priorities behind Karta’s design and engineering decisions.

1. **Local state belongs to the user.** Keep conversation history and shared
   memory in local stores, and keep user-owned wards outside the daemon home.
   Be explicit about the separate trust boundary of providers and tools.
2. **Make work inspectable.** Persist execution history; let clients replay
   and follow it through the same contract.
3. **Keep dependencies one-way.** Put interfaces in the harness, bind
   implementations in the composition root, and enforce the graph with tests.
4. **Discover from the running system.** Show enabled capabilities, models and
   controls where the user needs them, rather than promising them in text.
5. **Keep guidance close to the evidence.** Start at [the constitution](../../../AGENTS.md),
   then follow the relevant topic or scoped guide. Generate structural views
   from their source; label design history as history.

[Design (`../../DESIGN.md`) links each choice to the code that implements it.
