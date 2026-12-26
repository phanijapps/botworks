## Implementation review (G2)

Changes requested: no P0s, four P1s, two P2s. The reviewer confirmed repository boundaries, the bounded response cache, and the existing request-budget tests.

| Severity | Finding | Disposition |
|---|---|---|
| P1 | A pending name-only chip lookup left old dossier/evidence controls live, and fallback retained the old trail. | Name-only navigation clears the old dossier, evidence, timestamp and trail at start. It shows the pending name and reuses the lookup response for the fallback list without another GET. A held lookup from an open dossier proves this on the empty fallback path. |
| P1 | Refresh could leave selected evidence for a removed edge, or leave a timestamp after a 404. | Reconcile the selection against new rows; clear selection and timestamp when dropping the dossier. Playwright covers both a removed edge and a 404. |
| P1 | Evidence-close focus could follow an unrelated ArrowRight or stale row index. | Save the invoking row's ID only on activation. Resolve the current row after close, falling back to the header. A two-neighbour interaction in the busy fixture proves ArrowRight on a different row does not replace the invoker. |
| P1 | Crossing the layout breakpoint aborted and repeated an in-flight relationship GET. | `RelationshipEvidence` holds the read outside the aside/sheet branches. Playwright holds the response during the resize and asserts that the new sheet renders it with one GET. |
| P2 | History needed a workspace Refresh to recover from an error. | `Retry history` reloads only history. Playwright asserts two history GETs and one recall GET. |
| P2 | Referenced records in the dossier bypassed the 12-item page cap. | Page referenced records locally as well. The busy fixture covers 12 then 3 records with one dossier GET. |

## Confirmation (G2b)

Ready for sign-off. The reviewer confirmed all four P1 and both P2 fixes and found no new P0/P1s. Two optional test permutations are deferred: an exact alias after a prefix-only hit, and a refresh that reorders neighbors before evidence closes. The current regressions pin the original failures (old dossier and trail during lookup, and focus redirected by ArrowRight); both permutations were checked by reading the implementation, not by running a browser test.

Final `task verify` passed with 208 Playwright tests, a 29.1 s backend suite budget, and zero Svelte-check errors (one pre-existing warning).
