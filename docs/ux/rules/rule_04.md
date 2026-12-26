---
id: docs.ux.rules.rule_04
title: No request the person did not ask for
type: rule
area: ux
status: active
summary: Async panes drop answers that are not the latest, and a workspace request budget keeps a visit to what the operator chose.
tags: [frontend, rules, session]
updated: 2026-12-23
rule_id: "ux.4"
---
# No request the person did not ask for

Feature folders hold pure derivations in `*-rules.ts` (unit-tested): a search debounces and aborts the previous request, and every async pane drops an answer that is not the latest. A visit to a workspace surface costs only the requests the person asked for — the Memory view's request budget is pinned exactly by a Playwright test, and a count that rides on mount is refused by it.

Source: the UI constitution, "FSD Import Rules"; the budget test in `tests/memory-browse.spec.ts`.
