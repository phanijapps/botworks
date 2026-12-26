---
id: docs.testing.rules.rule_05
title: The conformance suite is opt-in
type: rule
area: testing
status: active
summary: The client conformance suite (daemon/apiconformance) is opt-in (ZBOTCONFORMANCE=1, task test:conformance / :product, inside task verify): it builds the real daemon and the real product with cgo and…
tags: [rules, testing]
updated: 2026-12-23
rule_id: "5.6"
legacy_path: docs/ENGINEERING_RULES.md
---
# The conformance suite is opt-in

The client conformance suite (`daemon/apiconformance`) is opt-in
   (`ZBOT_CONFORMANCE=1`, `task test:conformance` / `:product`,
   inside `task verify`): it builds the real daemon and the real product
   with cgo and starts each in a throwaway home, so a plain `go test ./...`
   must never pay for it (the suite's two tests skip when not opted in,
   before any
   build).
   Every manifest id has a Go scenario; every id that lists the web client
   is tagged `@scenario:<id>` in a Playwright title
   (`agent-jk/ui/tests/unit/conformance-coverage.test.ts`). **[test]** (both
   sides fail on an uncovered id)
   *Why:* "same behavior" across clients is a property of every adapter
   passing the same scenarios, not of them reading the same spec.
