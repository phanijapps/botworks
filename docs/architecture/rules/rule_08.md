---
id: docs.architecture.rules.rule_08
title: zh imports nothing outside zh
type: rule
area: architecture
status: active
summary: The harness (zh/) knows no product and no shard: it imports the standard library and, within zh, only itself.
tags: [boundaries, rules]
updated: 2026-12-23
rule_id: "6.1"
legacy_path: docs/architecture/design/repository-layout.md
---
# zh imports nothing outside zh

The harness (`zh/`) knows no product and no shard: it imports the standard library and, within `zh`, only itself. No third-party `require` in `zh/go.mod` — no exceptions, not even "pure Go, cgo-free" ones: a package that needs a third-party import lives in a shard or in `engines/einohand/lib`.

Enforced by `purity_test.go` in every zh package (plant-falsified: it fails the build on a non-stdlib import, including an intra-`zh` one the stdlib rule cannot see), by zh's empty third-party `require`, and by `task gates` rule 6.1. zh has exactly four packages (`compose domain eventbus progress`); a fifth needs a constitution decision, not a `git mv`.
