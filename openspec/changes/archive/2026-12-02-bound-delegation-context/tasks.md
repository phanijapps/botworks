# Tasks

## 1. Pin the incident and protect handoff

- [x] 1.1 Add a fake-model scenario with a 423 KB latest child result, a mixed present/missing receipt set, and a SubagentStop advisory. Assert what reaches the next parent request, exact exchange pairing, and the full original durable record. Replace the regression that currently requires uncapped fold-back; retain ordinary offload, skill, and compaction regressions.
- [x] 1.2 Structure the fold-back and persist occurrence-scoped replay metadata with the raw row, including PostToolUse visibility. Cover configured/default cap, small output, UTF-8 boundaries, normal agent tools and dispatch alias, and failure paths without raw fallbacks.
- [x] 1.3 Apply the same projection to resumed/restarted history. Exercise a fresh adapter reading the same SQLite state and a pre-change oversized row with no visibility metadata. Assert no tool re-execution and no raw result reinsertion in either path.
- [x] 1.4 Expose bounded range reads for eligible results. Test exact byte reconstruction, repeated call IDs, post-block and legacy denial, wrong session/execution, no-tools planes, missing rows, and bounded read outputs. Test structured child text as well as plain text; no secondary serialization may reinsert the body.

## 2. Add final request preflight

- [x] 2.1 Resolve the per-model limit through existing catalog wiring and apply the configured ceiling and output reserve. Keep budget accounting framework-neutral; measure the final prepared payload, including tools and late additions, at the ADK provider boundary for root and child stream/generate calls.
- [x] 2.2 Preflight summary requests using the summarizer's own model; keep existing compaction and hook behavior. Cover fitting requests, post-compaction overflow, over-budget receipts, oversized summary input, generic provider 400, and no additional tool runs. Assert a durable attributed failure for preflight rejection and no provider call in that case.

## 3. Document and verify

- [x] 3.1 Update engine/package guidance that promises uncapped delegation and architecture documentation for projection, replay, reader scope, legacy treatment, and budget rejection. Update any affected scoped constitution rule; do not change the HTTP/SSE contract.
- [x] 3.2 Run focused fake-provider and SQLite tests, strict OpenSpec validation, backend test/lint/gates/budget checks, and inspect the diff for preserved receipt, hook, and Timeline semantics.

## 4. Review and hardening

- [x] 4.1 Run the read-only `zbot-reviewer` over the bounded handoff, authorization/replay, request preflight, and constitution boundaries; fix every P0/P1 and fix or record P2s.
- [x] 4.2 Re-run `task verify` green after the fixes with the dev stack stopped; record the regression and review results before sign-off.
