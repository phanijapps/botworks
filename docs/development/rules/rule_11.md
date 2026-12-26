---
id: docs.development.rules.rule_11
title: FSD imports go one way
type: rule
area: development
status: active
summary: app → features → entities → shared; no cross-feature imports, and a layer imports only downward.
tags: [svelte, rules]
updated: 2026-12-23
rule_id: "development.2"
---
# FSD imports go one way

Layer direction, strictly one way: `app → features → entities → shared`.

- No cross-feature imports. What a feature needs from another — the agent roster, a registry link, "Open session" — goes through app callbacks or props.
- Layers only import downward: `app` may import `features`; `shared` imports nothing above it.

Enforced by the FSD-import unit guard (`tests/unit`) and the reviewer. Source: the UI constitution, "FSD Import Rules".
