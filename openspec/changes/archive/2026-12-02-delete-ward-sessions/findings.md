## Implementation review (G2)

No P0s. The reviewer confirmed transaction rollback, scope, shell confirmation, and persistent-session protection. It requested the following fold-ins.

| Severity | Finding | Disposition |
|---|---|---|
| P1 | Unnamed goals and scheduled runs could become ward-bound while live without a deletion lease. | Allocate API goal IDs before admission; the scheduler acquires the shared lease before a firing starts. Both hold through the run drain. `TestUnnamedWardBoundGoalHoldsSessionLease` and `TestScheduledWardBoundGoalHoldsSessionLease` transition a held fake goal into the ward, then assert HTTP 409 and preserved history. |
| P2 | A deletion racing SSE send could commit 200 before the missing target was discovered. | Both SSE handlers acquire and revalidate before committing headers, passing the admitted context to the send. `TestStreamRechecksSessionAfterDeleteWins` exercises that gap and asserts a JSON 404 for each transport. |
| P2 | Stale transcript reconciliation could restore the removed cache. | Per-session deletion generations invalidate both transcript write paths, and the roster epoch prevents resurrection from old lists. Playwright releases held roster and transcript responses after a mocked 204 and verifies a fresh load if the ID is reused. |
| P2 | TypeScript delete helper only bound the ID shape to the contract. | The route, method, path parameter, and success/error types derive from generated paths. |

## Confirmation (G2b)

Task 2.1 approved. All four findings were resolved; no new P0/P1s in the fold-ins. The browser regression detects a stale roster or reconciliation write. It does not independently isolate the full transcript generation check from its roster-membership guard; both checks were verified by inspection. The generated binding is compile-time drift protection, not a runtime test expectation.

`CONTRACT_CHANGE=1 task verify` passed with 210 Playwright tests, zero backend lint issues, and a 29.4 s backend suite total. Strict OpenSpec validation passed.
