---
id: docs.testing.quality-score
title: Quality score
type: narrative
area: testing
status: active
summary: A qualitative 1–10 baseline for repository legibility and verification, with the evidence and the limitation behind each score.
tags: [quality, testing]
updated: 2026-12-23
---
# Quality Score

This is a qualitative 1–10 baseline for repository legibility and verification, not a test report.

| Area | Score | Evidence and limitation |
| --- | ---: | --- |
| Documentation freshness | 6 | [Runtime map](../architecture/technical.md) and current indexes separate code-backed guidance from legacy material; no recurring freshness check is documented. |
| Generated artifacts | 7 | [OpenAPI](../../contracts/openapi.yaml) has a codegen/drift check; the [schema snapshot](../reference/db-schema.md) is reproducible but not part of that check. |
| Context engineering | 7 | [Scoped instructions](../../agent-jk/ui/AGENTS.md) and [capability discovery](../../engines/einohand/help.go) give local context; a reader can still follow obsolete historical claims without checking the index. |
| `AGENTS.md` quality | 6 | The [constitution](../../AGENTS.md) points to enforced boundaries and scoped guidance, but it is long and repeats details that can drift from this map. |
| Tests and gates | 8 | [Backend verification](reliability.md) runs race tests, dependency gates and real-binary conformance; UI and desktop need explicit runs. |
| Dead-code hygiene | 8 | The [ratchet](../../scripts/hygiene-gates.sh) has a zero dead-code budget and treats measurement failures separately. That does not measure every kind of legacy surface. |
| UI quality and evidence | 5 | Contrast and [workspace interaction tests](../../agent-jk/ui/tests) cover the shell. The [CSS budget decision](../../PLANS.md) remains open. |

Re-score when evidence changes. Carry forward the limitation alongside the
score; a current test run is stronger evidence than a prior score.
