---
id: openspec.changes.adaptive-agent-execution-and-collaboration.a04-results
title: A04 task-relevant context measurements
type: note
area: openspec
status: active
summary: Matched history controls, narrow report reads, source preservation and fallback measurements.
tags: [openspec, chat]
updated: 2026-12-25
---
# A04 task-relevant context

The [S12 controls](../optimize-agent-execution-and-context/release-results.md)
at `ee6e2869` remain the baseline. The A04 working tree adds a request-only
selection step. No stored conversation or provider API changed.

## Matched measurements

Run from the repository root on Linux amd64 with Go 1.27.5 and cgo.
Each case used a single Go scheduler CPU, ordinary builds, one warm-up
and 30 measured samples. The fixtures use temporary SQLite stores and
a loopback provider. The question and answer are fixed. The original
controls reuse a warm service with fresh sessions. The new cases use
a fresh service and store for each sample. The timers exclude seeding
and verification. Latencies below are nearest-rank p50/p95 in µs.

The first two commands are the S12 revision with the new fixture
[focused_history_test.go](../../../daemon/boot/focused_history_test.go)
copied into the baseline tree. For the baseline only, allow either
zero or 21 focused omissions in the provider check and either zero or
one focused event in the test. The pre-selection version used zero for
both. The first command also runs the original continuity and negative
controls. The last command measures A04.

```sh
(cd daemon && GOWORK=off go test ./boot -run '^Test(TurnFixture|ContinuityAfterReopen|ReleaseRegression)$' -bench '^BenchmarkTurnObserved$/(history|chat_history)$' -benchtime=30x -benchmem -cpu=1 -count=1)
(cd daemon && GOWORK=off go test ./boot -run '^TestFocusedHistory$' -bench '^BenchmarkFocusedHistory$' -benchtime=30x -benchmem -cpu=1 -count=1)
(cd daemon && GOWORK=off go test ./boot -run '^Test(FocusedHistory|TurnFixture|ContinuityAfterReopen|ReleaseRegression)$' -bench '^(BenchmarkFocusedHistory|BenchmarkTurnObserved)$/(chat-(true|false)|history|chat_history)$' -benchtime=30x -benchmem -cpu=1 -count=1)
```

| Case | Estimated input | Change | Request bytes | p50/p95 µs | Heap B/op | Allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Quick Chat narrow | 29937 → 8622 | -71.2% | 89714 → 25768 | 4613/7321 → 4588/7447 | 2387437 → 2003754 | 3677 → 4136 |
| Quick Chat comparison | 29938 → 29938 | 0.0% | 89717 → 89717 | 4431/7780 → 4765/7847 | 2383242 → 2401168 | 3681 → 3796 |
| Agent narrow | 30641 → 9326 | -69.6% | 91826 → 27880 | 5410/8179 → 5026/8293 | 2480468 → 2017959 | 3855 → 4228 |
| Agent comparison | 30642 → 30642 | 0.0% | 91829 → 91829 | 6203/8722 → 5376/9406 | 2481763 → 2490589 | 3865 → 3867 |
| S12 agent history | 15196 → 15196 | 0.0% | 45492 → 45492 | 11559/12516 → 10632/11594 | 3432639 → 3453093 | 16233 → 16236 |
| S12 chat history | 14544 → 14544 | 0.0% | 43536 → 43536 | 10242/10757 → 8859/9905 | 3200952 → 3063889 | 14260 → 15267 |

Every case made one provider request and zero new tool calls. The
provider reported 100 input and 10 output tokens per call, with no
cache information. These scripted values check accounting. The guard's
byte-based estimate measures the change in prepared input. The narrow
cases used fewer heap bytes and more allocations. Timing differences
are small compared with the spread. The results do not establish
production latency or billing savings.

The S12 controls contain 1,000 alternating user and assistant rows.
All are protected text. Neither has optional tool bodies. Repeating
those cases at S12 reproduced the 15,196 and 14,544 estimates exactly.

## Scope and correctness

The fixture includes a reporting instruction, a dated correction,
a supporting report, 25 unrelated reads and a private child row.
The provider verifies the original source, instruction and correction
in sequence, 26 paired tool calls and results, and the absence of
private child content. It refuses an incomplete request. The comparison
also needs the Orchard date. Both paths replay the full transcript and
compare all earlier rows against the pre-send snapshot.

Only a direct lookup with a unique named source qualifies. The user
request and the literal single-file read must agree. The selected
source stays whole above the working target. A later reference or
substantive assistant conclusion protects its source. The newest four
reads keep ordinary previews. The other 21 eligible bodies become
references to original transcript sequences. The replacement leaves
the call and its result paired. No omitted body anchors a duplicate
reference. The compaction event reports counts and estimates only.

Unknown wording, implicit comparisons, duplicate tool identities,
incomplete groups, uncertain file operations, attachments, picks,
provider replay and steering retain their ordinary policy or protected
content. No classifier or summary request is added. The model's hard
input guard still checks the prepared request. A short question with
a small context gets the original representation.

The first version missed implicit comparisons and dependencies in
assistant answers. Review led to positive single-source detection,
pinning references, excluding omitted anchors and preserving the
ordinary short-request path. Tests cover these cases, ambiguous
queries and multi-round protected turns.

The selector currently recognizes a conservative set of English
lookups and completed single-file Bash reads. A named report can
have dependencies that text alone cannot resolve. The selector
keeps uncertain cases under the existing policy. The local fixture
does not prove model compliance.

## Rollback

Use the S12 runtime in an isolated checkout to restore the earlier
selection behavior. No conversion or data migration is needed.
For a per-agent control, the existing input-guard policy disables
optional clearing and keeps hard refusal. Verify the original evidence,
correction and full replay in a disposable copy.
