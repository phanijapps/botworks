---
id: docs.release.rules.rule_04
title: The brand is generated; identifiers stay
type: rule
area: release
status: active
summary: User-facing names and presentation assets come from branding/brand.json; code identifiers, daemon and CLI names and storage paths do not change with the brand.
tags: [release, rules, brand]
updated: 2026-12-23
rule_id: "release.4"
---
# The brand is generated; identifiers stay

The display brand is generated from the brand manifest (`branding/brand.json`) and used in user-facing code through the generated name and presentation assets. Existing code identifiers, daemon and CLI names and `~/.zbot/` storage paths remain unchanged for compatibility; the rebrand does not authorize an API or data migration. `task brand:check` is in `verify:backend`.

Source: the constitution, "Product Identity".
