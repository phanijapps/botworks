---
id: docs.architecture.rules.rule_15
title: The hygiene ratchet: every count only goes down
type: rule
area: architecture
status: active
summary: A structure rots from the inside.
tags: [rules, boundaries, quality]
updated: 2026-12-23
rule_id: "7"
legacy_path: docs/architecture/design/repository-layout.md
---
# The hygiene ratchet: every count only goes down

A structure rots from the inside. `task hygiene` (scripts/hygiene-gates.sh) measures, over the whole tree (`zh/`, `shards/`, `engines/`, `daemon/`, `agent-jk/`, `desktop/`):

- **dead code** — functions unreachable from any main or test, measured from the workspace root; harness entry points are allowlisted by name, and a name nothing calls is deleted, not allowlisted;
- **over-budget files** — over the 500-LOC budget without a grandfather;
- **suppressed warnings** — `nolint` directives, each a debt to re-justify;
- **markers** — TODO/FIXME/HACK and `Deprecated` symbols past their removal date;
- **panics** outside `main`, tests and generated code, each carrying a one-line reason;
- **`any` fields**;
- **lint** — `golangci-lint` with the one config over every module (0).

Every row is a **ratchet**: the gate fails if a number grows above its recorded baseline, and a measurement that cannot run — a missing module, a missing linter, a tool that did not run — FAILS the gate rather than counting zero.
