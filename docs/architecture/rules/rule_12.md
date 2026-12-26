---
id: docs.architecture.rules.rule_12
title: The daemon is a composer without a product
type: rule
area: architecture
status: active
summary: The daemon may import zh, shards, engines and third-party packages — never a product.
tags: [boundaries, rules, daemon]
updated: 2026-12-23
rule_id: "6.4"
legacy_path: docs/architecture/design/repository-layout.md
---
# The daemon is a composer without a product

The daemon may import zh, shards, engines and third-party packages — never a product. Nothing imports the daemon but a product's main; its dependency closure names only zh, shards, engines and itself.

Enforced by `task gates` rule 6.4: nothing below the product reaches `zbot/daemon`, and the closure check. One code path is the named exception: `daemon/boot` is the one code outside `engines/` that names an engine's concrete type (asserted once per recipe).
