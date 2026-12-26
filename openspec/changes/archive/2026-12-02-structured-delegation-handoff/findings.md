## Implementation review (G2)

No P0s. Sign-off was withheld pending two P1 and four P2 findings. Dispositions:

| Severity | Finding | Fold-in |
|---|---|---|
| P1 | Publishing after a failed Timeline append could leave a live-only receipt. | Commit the model projection and completion event in one SQLite transaction before broadcasting either. A forced trigger abort proves there is no live handoff or readable reference, and replay returns the same safe persistence error as the live parent. |
| P1 | Model resolution before tool admission could hide a blocked or failed child in a plain error. | Create the execution and check required tools first. An admitted child with a failed model lookup now uses the regular terminal handoff with a null model. Test both branches with an unavailable provider credential. |
| P2 | Whitespace and alternative path spellings could produce inaccurate or duplicate write receipts. | Use the ward resolver's canonical path for write stamps, existence checks and deduplication. Exercise a padded `outputs/./observed.md` path. |
| P2 | A post-hook block suppressed observed writes along with the response. | Stamp observed writes before filtering their tool reply. The handoff remains subject to its own post-hook; the test blocks the write reply yet confirms the approved handoff identifies the write. |
| P2 | Model-facing draft guidance was embedded in Go. | Load it from the shipped write-once `delegation-handoff.md` registry prompt. The test verifies child-only prompt injection. No constitution exception. |
| P2 | The architecture prose interrupted its research-agent citation. | Restore the citation and move the new prose into its own subsection. |

## Confirmation (G2b)

The read-only reviewer signed off on task 3.1: both P1s and all four P2s were resolved, with no new P0/P1 findings in the fold-ins.

Final `CONTRACT_CHANGE=1 task verify` passed after the implementation fixes: 211 Playwright tests, zero backend lint issues, and a 29.8 s backend suite total. Strict OpenSpec validation, `git diff --check`, and daemon/frontend smoke checks passed.
