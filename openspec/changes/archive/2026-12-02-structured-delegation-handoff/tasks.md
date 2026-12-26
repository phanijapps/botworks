## 1. Tool inheritance and evidence

- [x] 1.1 Correct the shipped research agent's tool configuration and document the installed-example fix without automatically rewriting installed agents. Thread immediate-parent tool policy through both delegation paths and apply child narrowing to builtins, ward shell/files, live MCP, and any available programmatic mechanism.
- [x] 1.2 Add required-tool admission and post-run evidence outcomes. Test inherited search and ward CLI, nested restrictions, no-tool refusal before inference, tool failures and prose-only replies, and a writing-only child. For a programmatic path, test the mounted capability if it exists; otherwise document its absence without advertising it.

## 2. Return and display the handoff

- [x] 2.1 Define bounded return-only handoff and optional Timeline detail in `contracts/openapi.yaml`; regenerate Go and TypeScript bindings before implementing emission or consumers. Add no request schema.
- [x] 2.2 Build the approved handoff from child output plus host status, outcome, observed model, artifact receipts and stop-hook advisory. Reuse the scoped full-response persistence and reader; preserve hook denial, range and session boundaries, legacy replay, and size constraints.
- [x] 2.3 Emit live/replay handoffs and show model, outcome, follow-ups and receipts in Timeline. Cover oversized and plain-text responses, malformed/fabricated metadata, model provenance, missing and preexisting artifacts, denied references, and local replay after restart. Update product and architecture docs.

## Review and hardening

- [x] 3.1 Run read-only `zbot-reviewer` over this change only; fix every P0/P1 and fix or record remaining P2s.
- [x] 3.2 Re-run `CONTRACT_CHANGE=1 task verify` green after review fixes; check codegen drift, strict OpenSpec validation, and `git diff --check`.
