---
id: openspec.changes.optimize-agent-execution-and-context.context-results
title: S02–S04 context measurements
type: note
area: openspec
status: active
summary: Execution history reads, working budget candidates and repeated tool evidence compared with the S01 baseline.
tags: [openspec, chat]
updated: 2026-12-25
---
# S02–S04 measurements

Base commit `b34a26ae` contains [S01](baseline.md). The subsequent measurements were taken on the same Linux amd64 host with Go 1.27.5, one Go scheduler CPU and temporary databases. Timing and allocation runs use 30 samples. Model responses are scripted over loopback. The durations include local I/O and fixture costs. Comparisons across runs are sensitive to scheduling and background work.

## S02 execution-scoped history

The agent previously materialized the session replay through the goal and filtered it in Go. The new query selects the execution before the goal, reads at most 401 rows in descending sequence, and reverses them. Only an overflow triggers trimming to the first user row in the last 400. The existing unique session/sequence index serves the query, with no new schema or index. The chat window still follows its own summary and exchange rules.

```sh
(cd engines/einohand && GOWORK=off go test ./lib/store -run TestExecutionTailPlan -v -bench BenchmarkExecutionHistory -benchmem -benchtime=30x -cpu=1)
```

A temporary SQLite fixture interleaves one child row per five prior rows, followed by a goal and a later row. The reference used the original Replay query before implementation. Per-operation heap bytes are allocated bytes, not peak RSS. Query times are p50/p95 in microseconds for 30 reads.

| Prior rows | Rows before/after | Time before | Time after | B/op before/after | Allocations before/after |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 100 | 102/80 | 367/608 | 328/548 | 152048/140931 | 974/788 |
| 1000 | 1002/401 | 2687/3042 | 1241/1725 | 1703120/598932 | 9080/3680 |
| 10000 | 10002/401 | 36909/40476 | 1212/1702 | 23275788/598932 | 90088/3680 |

The separate S01 1,000-row agent workload retained 19,227 request bytes and 6,441 estimated input tokens. Median history time fell from 4,058 to 1,299 µs, median wall time from 10,431 to 4,694 µs, and allocated bytes from 3,625,892 to 1,282,687. The runs took place under different system loads. The differential tests compare full rows and provider messages for parent and child executions, including truncated tool exchanges and empty eligible tails.

## S03 working targets

The soft target supplements the existing 50% trigger and 30% target. The model's limit already excludes the output reserve. Both paths count the final request and apply the selected guard. Explicit guard-only and disabled policies retain their behavior. Unresolved limits keep the existing fallback. Windows smaller than the declared reserve fail before dispatch.

The candidates use the same 12,000-byte result on six Quick Chat or ten agent tool calls. The 128,000-token input ceiling is unchanged. Each cell shows cumulative estimated tokens and compaction events per turn.

| Workload | S02 policy | 16,384 | 32,768 | 65,536 |
| --- | ---: | ---: | ---: | ---: |
| chat | 86229 / 0 | 74384 / 2 | 86229 / 0 | 86229 / 0 |
| agent | 236468 / 0 | 153555 / 6 | 212779 / 3 | 236468 / 0 |

The standard policy uses 16,384 for chat and 32,768 for agents. These candidates reduced cumulative estimates by 13.7% and 10.0% respectively while keeping the newest four results. At 16,384 the agent saved more input but needed six clearing passes. The larger target is available through the policy seam. The target is best effort when protected or unread material alone exceeds it.

## S04 repeated evidence

Eligible shell and file results over 8 KiB receive a bounded head and tail preview after a later assistant message. The saved row stays intact. The host checks a live shell reference against the original scope and file contents. A stale or unverified location is withheld. The preview discloses the omitted bytes of the saved result and retains truncation and exit notices. File contents and commands are never replayed to generate the preview.

```sh
(cd daemon && GOWORK=off go test ./boot -run 'TestEvidenceRounds|TestTurnFixture' -v -bench 'Benchmark(Context|WorkingTargets)' -benchtime=30x -benchmem -cpu=1 -count=1)
```

The measurements below use the default policy at each slice. Each workload reached the expected answer, with identical tool counts and ordered evidence. The correctness run compares each unread result with the saved body. Each script made one generation per tool plus the final answer. The input estimates use serialized messages and definitions, divided by three with framing headroom. Tool tokens are separately measured from the provider-facing tool bodies across rounds, rounded up per request. The mock reports fixed counts and has no cache.

| Workload | Rounds | Initial | Final S03 → S04 | Cumulative S02 → S03 → S04 | S04 vs S03 | S04 tool tokens | Events S03 → S04 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| chat | 7 | 74 | 16678 → 9820 | 86229 → 74384 → 41964 | 43.6% | 39720 | 2 → 5 |
| agent | 11 | 641 | 30491 → 15777 | 236468 → 212779 → 103673 | 51.3% | 87385 | 3 → 9 |
| output10 | 5 | 641 | 14666 → 7812 | 38301 → 38301 → 24593 | 35.8% | 19712 | 0 → 3 |
| output100 | 5 | 641 | 66912 → 20875 | 168917 → 168917 → 76844 | 54.5% | 71958 | 0 → 3 |
| output1000 | 5 | 641 | 66914 → 20876 | 168922 → 168922 → 76846 | 54.5% | 71959 | 0 → 3 |

| Workload | Preparation p50 µs S03 → S04 | Wall p50 µs S03 → S04 | B/op S03 → S04 | Allocations S03 → S04 |
| --- | ---: | ---: | ---: | ---: |
| chat | 559 → 963 | 9839 → 9774 | 2437365 → 2056527 | 3685 → 3974 |
| agent | 4772 → 6496 | 26067 → 24576 | 10717907 → 9567011 | 13972 → 15651 |
| output10 | 873 → 1621 | 9142 → 9610 | 2314115 → 2612654 | 5499 → 6189 |
| output100 | 2704 → 4614 | 16671 → 15932 | 9754875 → 9770899 | 5534 → 6206 |
| output1000 | 3228 → 4513 | 18063 → 18416 | 13362188 → 16983603 | 5543 → 6232 |

Preparation here is the observed compaction phase, including the final agent meter. The four-tool output fixtures generate 10,000, 100,000 or 1,000,000 bytes per call. The engine's existing 48 KiB presentation cap explains the near-identical estimates for the latter two. The initial tool execution and hook review precede the projection. Revalidating evidence and preparing excerpts cost local CPU time. The 1 MB case allocates more memory and takes longer locally despite the context savings. The synthetic measurements do not establish a live-provider speedup.

## Combined comparison with S01

The matched 1,000-row agent turn had 1494 µs median history time, 7274 µs wall time and 1295100 allocated bytes. S01 observed 4,058 µs, 10,431 µs and 3,625,892 bytes. The provider input remained 6,441 estimated tokens. The short chat and no-tool agent retained their S01 estimates of 44 and 641. The six-tool loop retained 8,187 estimated tokens. Small results and evidence the model has yet to read stay intact in these workloads.

The context-heavy fixtures were added after S01, so their reference is the S02 policy. Cumulative input fell by 51.3% on the six-tool chat and 56.2% on the ten-tool agent relative to that policy. These reductions do not establish savings for all conversations, and the synthetic model cannot assess live inference quality or latency.
