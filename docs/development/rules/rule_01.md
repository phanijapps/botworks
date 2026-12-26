---
id: docs.development.rules.rule_01
title: No hand-written non-test Go file exceeds 500 LOC
type: rule
area: development
status: active
summary: No hand-written non-test .go file exceeds 500 LOC.
tags: [rules, go]
updated: 2026-12-23
rule_id: "1.1"
legacy_path: docs/ENGINEERING_RULES.md
---
# No hand-written non-test Go file exceeds 500 LOC

No hand-written non-test `.go` file exceeds **500 LOC**. **[gate]**
   *Why:* past ~500 LOC a file starts owning several reasons-to-change.
   Why not smaller: the budget exists to force a conversation, not automatic
   splits — a file over budget is either split along a natural seam or added
   to the grandfather list with a recorded cohesion verdict and a remediation
   task.
   *Scope:* excludes generated code only (`daemon/server/apigen/`,
   `daemon/apiclient/gen.go` — by path). Setup tools under `*/tools/*` ARE
   measured (they are code too); rule 4.1 is what exempts them. Four grandfathers, each with its verdict in
   `scripts/gates.sh` (the LadybugDB driver core and its store, the
   in-memory driver fake that ships as production, the memory contract).
   *Enforced:* `scripts/gates.sh` rule 1.1 (and the hygiene ratchet's
   over_budget row, rule 7).
