---
id: docs.release.rules.rule_03
title: Linear history, fast-forward only
type: rule
area: release
status: active
summary: Work lands on main by fast-forward; pushing is the operator's decision, never the agent's.
tags: [release, rules]
updated: 2026-12-23
rule_id: "release.3"
---
# Linear history, fast-forward only

Work happens on a branch and lands on `main` by fast-forward only — no merge commits, no force-pushes. A commit message describes what changed and why, and carries nothing of the operator's runtime data. Pushing to the remote is the operator's decision and is never done unasked.

Source: the operator's working direction, observed since the knowledge-graph work.
