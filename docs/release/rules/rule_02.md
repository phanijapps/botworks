---
id: docs.release.rules.rule_02
title: Contract first, with an oracle
type: rule
area: release
status: active
summary: An API or SSE change starts in contracts/openapi.yaml, regenerates all three legs, and lands with a conformance scenario; the drift gate refuses an undeclared contract change.
tags: [release, rules, contract]
updated: 2026-12-23
rule_id: "release.2"
---
# Contract first, with an oracle

`contracts/openapi.yaml` is the single source of truth for the daemon HTTP/SSE API. Endpoint changes update the contract first, then `task codegen` regenerates the Go server types, the Go client and the TypeScript client — zero uncommitted drift — then the handlers. Every route has a scenario in `contracts/conformance-scenarios.json` driven by the real binary; a contract change declares itself (`CONTRACT_CHANGE=1` on the gates) or the drift gate (rule 5.3) fails it.

Source: the constitution, Global Rule 2 and Verification.
