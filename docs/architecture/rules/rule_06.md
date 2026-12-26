---
id: docs.architecture.rules.rule_06
title: Retired capability names live only in history
type: rule
area: architecture
status: active
summary: The pre-rename capability names live only in the dated rename records and the memory shard's own seams; a new mention needs a deliberate entry in the gate.
tags: [rules, memory]
updated: 2026-12-23
rule_id: "5.7"
legacy_path: docs/ENGINEERING_RULES.md
---
# Retired capability names live only in history

The retired capability names "chitta" and "khosha" (renamed to
   Alaya — rename-chitta-khosha, rename-khosha-alaya) live only in the
   renames' own seams: the legacy directories, the legacy meta table and
   the former config keys they migrate, their tests, the rule texts, the
   dated design records. **[gate]**
   (`scripts/gates.sh` rule 5.7 greps tracked AND untracked files
   for either name minus an explicit allow-list — a new mention needs a
   deliberate entry — and also fails on the mangled change name a blanket
   replace leaves behind, `rename-chitta-alaya`, anywhere outside the
   rule text and the gate itself.)
   *Why:* a rename that silently leaves the old name in a user-facing
   string, a config key or a doc is not a rename; the allow-list keeps the
   exceptions visible instead of scattering them.
