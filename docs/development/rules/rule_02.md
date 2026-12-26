---
id: docs.development.rules.rule_02
title: No util, common, helpers or misc packages
type: rule
area: development
status: active
summary: No util/common/helpers/misc packages or files; a file's name names its content (mutateskills.go, not mutatemisc.go).
tags: [rules, go]
updated: 2026-12-23
rule_id: "1.2"
legacy_path: docs/ENGINEERING_RULES.md
---
# No util, common, helpers or misc packages

No `util`/`common`/`helpers`/`misc` packages or files; a file's name
   names its content (`mutate_skills.go`, not `mutate_misc.go`).
   **[gate]** (banned generic path segments) **+[reviewer]** (name QUALITY
   beyond the banned list is judgment, not grep)
