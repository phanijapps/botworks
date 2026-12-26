---
id: docs.testing.rules.rule_02
title: Every package ships a test
type: rule
area: testing
status: active
summary: Every package in the tree ships at least one test.go; that it exercises the public entrypoints is the reviewer's + suite's job, not the gate's.
tags: [rules, testing]
updated: 2026-12-23
rule_id: "4.1"
legacy_path: docs/ENGINEERING_RULES.md
---
# Every package ships a test

Every package in the tree ships at least one `_test.go`; that it
   exercises the public entrypoints is the reviewer's + suite's job, not
   the gate's. Exempt (documented, and exactly the gate's list): thin
   `*/cmd/*` mains (via their `AGENTS.md`), `*/tools/*` one-shots (the
   vendoring tool), generated `*/apigen`, the `contracttest`
   test-infrastructure package (its suite runs in consumers' tests), the
   reference fakes `shards/engine/memtest` + `wardtest` (non-test files
   other packages' tests import), the product's root `zbot/agent-jk`
   (main's class; its subpackages are covered), and `daemon/mcpprobe`
   (exercised only through the daemon).
   **[gate]** (`go list` test-file existence) **+[reviewer]** (entrypoint
   coverage)
