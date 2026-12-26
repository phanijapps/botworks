---
id: docs.architecture.rules.rule_03
title: The contract drift gate
type: rule
area: architecture
status: active
summary: Contract drift gate: contracts/openapi.yaml must be unchanged in a change that does not declare contract modification (opt-in: CONTRACTCHANGE=1 with the diff recorded in the change); and the genera…
tags: [rules, contract]
updated: 2026-12-23
rule_id: "5.3"
legacy_path: docs/ENGINEERING_RULES.md
---
# The contract drift gate

Contract drift gate: `contracts/openapi.yaml` must be unchanged in a
   change that does not declare contract modification (opt-in:
   `CONTRACT_CHANGE=1` with the diff recorded in the change); and the
   generated bindings (apigen + apiclient + frontend client) must MATCH the
   contract — the gate regenerates via `task codegen`, names a missing
   generated file (a missing file hashes as nothing), and fails on any
   delta. **[gate]**
