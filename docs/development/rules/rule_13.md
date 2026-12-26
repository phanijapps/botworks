---
id: docs.development.rules.rule_13
title: All daemon access through the generated client
type: rule
area: development
status: active
summary: No hand-rolled fetch calls to the daemon and no per-feature API clients; SSE through the centralized Timeline Tree store.
tags: [svelte, rules, contract]
updated: 2026-12-23
rule_id: "development.4"
---
# All daemon access through the generated client

All daemon access goes through the generated client in `src/shared/api/` (regenerated from `contracts/openapi.yaml` via `task codegen`) and the centralized SSE Timeline Tree store. No hand-rolled `fetch` calls to the daemon, no per-feature API clients.

Enforced by the reviewer and the contract drift gate (rule 5.3). Source: the UI constitution, "API Client Rule".
