---
id: docs.development.rules.rule_16
title: Unit tests are plain TypeScript, and a passing suite means zero page errors
type: rule
area: development
status: active
summary: Unit tests run under Node type stripping; every spec imports the shared fixture, which fails a test on any uncaught page error it raised.
tags: [svelte, rules, testing]
updated: 2026-12-23
rule_id: "development.7"
---
# Unit tests are plain TypeScript, and a passing suite means zero page errors

`pnpm test` runs the unit tests first (`node --test tests/unit/*.test.ts` — plain TS under Node's type stripping: erasable syntax only, no parameter properties or enums) and then Playwright. The page-error guard: the shared fixture (`tests/helpers.ts`) records every uncaught exception every page of a test raises and `afterEach` fails the test naming the first — whatever its own assertions said. A passing suite means zero unhandled page errors. Every spec imports `test` from `./helpers`; a spec that imports it from `@playwright/test` skips this guard and the hermetic preferences daemon.

Enforced by the fixture itself. Source: the UI constitution, "Wails Integration Rule".
