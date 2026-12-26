# Bound delegation context

## Why

A 423 KB delegated answer bypassed Karta’s tool-result reduction and survived compaction in the newest tool exchange, leaving about 118,000 estimated input tokens before Z.ai rejected the request. Keep the complete record, but do not make the parent carry the complete answer at every model call; the provider’s specific rejection reason is not known.

## What Changes

- Pass a bounded child answer, execution outcome, complete host-verified receipt list, hook advisory, and a reference for ranged reads in place of an oversized inline answer. Keep small answers inline and reliable access to the full durable result.
- Apply the same size policy to live handoff and resumed history, including legacy oversized delegation rows. Preserve tool-call/result pairing and keep delivery state distinct from execution status.
- Check the fully assembled model request against a model-aware estimated input budget before dispatch. When it cannot fit, stop with a clear reason rather than sending it or replaying tools.
- Keep the existing compactor and loaded-skill behavior; no new retry policy, compaction engine, API, frontend, or external storage. Tool allowlist setup and execution-status lifecycle are separate issues.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `agent-engine`: Bound delegation results across live and resumed context; add a final request budget guard.
- `engine-delegation`: Durable result lookup by scoped range. Host receipts and hook advisories are owned by `structured-delegation-handoff`, which modifies the fold-back requirement.

## Impact

Eino adapter, delegation result persistence/replay, context-budget policy, provider-limit wiring, tests, and architecture guidance. No OpenAPI changes. Existing sessions stay readable; no backfill. Replaces the currently specified blanket exemption for delegation results, not the receipt guarantee.
