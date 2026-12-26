## Implementation review (G2)

No P0s. Review confirmed the default-case 423 KB handoff/replay, durable occurrence scope, model and summarizer preflight, and repository boundaries. It requested the following changes before task 4.1 sign-off.

| Severity | Finding | Disposition |
|---|---|---|
| P1 | A range reply blocked by PostToolUse could replay its raw bytes. | Persist and replay the range reply's post-hook view; never issue a read reference to a range reply. `TestBlockedDelegationAndRangeStayBlockedOnReplay` drives a blocked range through the live model and then reopens the database. |
| P1 | Legacy rebuild could bypass the persisted model view. | Both loops project persisted views; the legacy transient overlay no longer overrides delegation rows by provider call ID. The same test runs a fresh legacy turn and checks both blocked outputs. |
| P1 | Raising the ordinary result cap could bring all 423 KB into context. | Delegation preview cap is the lower of the configured positive cap and a 12 KiB maximum. `TestBoundedDelegationSurvivesRestart` uses a 512 KiB ordinary cap and 200k estimated input budget so the provider guard cannot hide a projection failure. |
| P1 | Roster changes could let generic reduction clear the delegation envelope. | Truncation recognizes delegation by invocation; clear derives exact exclusions from history's calls. `TestOlderDelegationFromRemovedAgentSurvivesGenericClear` asserts the retired view is preserved and an old ordinary tool result actually clears. |
| P1 | Replay could preserve unmatched calls after interruption. | Omit partial batches and orphan results from provider history, not audit storage. The restart regression seeds a two-call intent and only one raw result, with no projection; neither reaches the provider, and the audit row remains. |
| P2 | Failed fold-back raw rows gained receipts, unlike their earlier rendering. | Keep the previous raw failure text and advisory, with any receipts only in its model view. Covered by `TestFailedDelegationPreservesAuditRendering`. |
| P2 | Trigger conversion lived in the adapter and the cap comment was stale. | Share estimate headroom and trigger conversion inside `internal/compaction`; update config and engine guidance. |

## Confirmation (G2b)

Task 4.1 approved: all five P1 and both P2 findings resolved; no new P0/P1 in the fold-ins. The legacy replay test detects bypass of the persisted view, but does not independently exercise a populated transient overlay with a reused delegate call ID. That narrower invariant was checked by inspection (both overlay paths exclude delegation views), not a separate revert test. The trigger move is an ownership fix, not a behavior change.

Final `task verify` passed: 208 Playwright tests, zero backend lint issues, and 29.2 s backend suite total. No live model API call was needed for the regression.
