---
id: openspec.changes.optimize-agent-execution-and-context.continuity-results
title: S05–S07 execution measurements
type: note
area: openspec
status: active
summary: Local measurements of continuity, request stability and progress recovery against the S04 implementation.
tags: [openspec, chat]
updated: 2026-12-25
---
# S05–S07 execution measurements

The starting commit is `38b069f5`. See [S01](baseline.md) and [S02–S04](context-results.md).
Each run uses 30 measured turns after one warm-up, a single Go scheduler CPU,
temporary SQLite storage and a scripted loopback provider. Go 1.27.5 on Linux
amd64. Tokens estimated from request bytes use the existing guard arithmetic.
The fixture reports 100 input and 10 output tokens per call, independent of
size. Those counts measure accounting and rounds. They cannot establish
provider billing or cache effectiveness.

## S05 continuity

```sh
(cd daemon && GOWORK=off go test ./boot -run '^$' -bench 'Benchmark(Continuity|Context)$' -benchtime=30x -benchmem -cpu=1 -count=1)
```

The repeated fixture returns the same 12,000 bytes on every invocation.
The distinct control changes the evidence on every call. All invocations ran
and each turn finished with its scripted answer. No extra model calls, retries,
summary tokens or continuity failures occurred.

| Fixture | Initial | Final S04 → S05 | Cumulative S04 → S05 | Net estimated savings | Events | Compaction p50 µs | Turn p50 µs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Chat repeated | 74 | 9,820 → 4,745 | 41,964 → 29,784 | 12,180 | 5 | 992 → 1,093 | 10,370 → 9,949 |
| Agent repeated | 641 | 15,777 → 7,656 | 103,673 → 82,357 | 21,316 | 9 | 6,962 → 7,044 | 26,577 → 26,270 |
| Chat distinct | 74 | 9,820 → 9,820 | 41,964 → 41,964 | 0 | 5 | 1,027 → 1,022 | 10,427 → 10,444 |
| Agent distinct | 641 | 15,777 → 15,777 | 103,673 → 103,673 | 0 | 9 | 7,318 → 7,047 | 27,034 → 26,660 |

Exact comparisons include the retained middle of each result. A different
middle, protected replay, a saved location or a truncation notice prevents
folding. The request retains a matching result and every call ID. The
original rows stay available. The strict policy rejected automatic semantic
summaries, including replacement of empty structured messages. Reopening a
session reuses a validated marker as an assistant reference. The earlier
source stays available in chronological order before the correction.

The first implementation accumulated unbounded history and restored partial
tool groups. Review raised both as P1. A bounded older projection and
complete-exchange filtering address them. The local ceiling is 10,000 older
rows or 16 MiB beyond the recent window and lookback. Larger protected
histories fail explicitly. Exact source projection and repeated authorization
checks still cost local work. The small timing differences are noisy.

## S06 request preparation

```sh
(cd daemon && GOWORK=off go test ./boot -run '^$' -bench 'Benchmark(Prefix|Context)$' -benchtime=30x -benchmem -cpu=1 -count=1)
```

Tool definitions are sorted on Quick Chat's outgoing copy. An exchange or
agent run measures its own bound definitions once. A new binding gets a new
size, including child runs. A tool-free final call or checkpoint uses zero.
Dynamic instructions, memory, skills, permissions, ward state, reasoning and
provider replay retain their own scope and placement. The guard, headroom
and observed estimate use the final measured request.

| Distinct fixture | Prompt p50 µs S05 → S06 | Compaction p50 µs | Allocations per turn | Bytes allocated | Turn p50 µs |
| --- | ---: | ---: | ---: | ---: | ---: |
| Chat | 5 → 10 | 1,022 → 1,098 | 4,002 → 3,808 | 2,060,242 → 1,838,097 | 10,444 → 10,648 |
| Agent | 299 → 10 | 7,047 → 6,016 | 15,706 → 10,716 | 9,574,938 → 7,130,055 | 26,660 → 24,188 |

The dedicated prefix probe compares complete serialized messages on adjacent
calls within one turn. It measures identical tool definitions separately.
Review caught cross-session comparisons and a single unschematized tool in
the first probe. The corrected probe resets between sessions, excludes
warm-up, and includes the actual command schema. Its chat fixture deliberately
offers more tools than the timing control.

| Path | Common message bytes | Estimated tokens | Stable definition bytes | Changed tool sets |
| --- | ---: | ---: | ---: | ---: |
| Chat | 3,601 | 1,200 | 1,579 | 1 of 6 pairs |
| Agent | 12,277 | 4,092 | 1,805 | 0 of 10 pairs |

The final chat round withdraws tools. The fixture supplies no cache counter,
so cached input and the hit ratio are unknown. Provider tests independently
cover reported zero, positive counts and absent reports. Neither prefix size
nor local allocation savings proves a remote cache hit.

## S07 and combined controls

```sh
(cd daemon && GOWORK=off go test ./boot -run '^$' -bench 'Benchmark(Stalls|TurnObserved|Continuity|Context|Prefix)$' -benchtime=30x -benchmem -cpu=1 -count=1)
```

The baseline drives the same alternating failures until the scripted model
returns a generic answer. The new path responds to the first repeat and the
fourth round, then stops after the fifth failed batch. Every call still runs
through normal authorization and hooks. No model classifies the results.
The retry controls succeed after three failed attempts. The table counts
recovery decisions separately from S01's provider retry counter, which
tracks the tool-free final-round retry in these fixtures.

| Fixture | Initial | Final before → after | Cumulative estimate | Reported input | Rounds | Tools | Recoveries | Turn p50 µs | Outcome |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| Chat alternating | 74 | 615 → 460 | 2,370 → 1,318 | 700 → 500 | 7 → 5 | 6 → 5 | 2 | 6,270 → 5,333 | Incomplete |
| Agent alternating | 641 | 2,402 → 1,396 | 16,835 → 5,108 | 1,100 → 500 | 11 → 5 | 10 → 5 | 2 | 11,938 → 6,169 | Incomplete |
| Chat recovery | 74 | 504 → 504 | 1,746 → 1,783 | 600 → 600 | 6 → 6 | 5 → 5 | 1 | 5,536 → 5,538 | Complete |
| Agent recovery | 641 | 2,375 → 2,375 | 16,731 → 16,767 | 1,100 → 1,100 | 11 → 11 | 10 → 10 | 1 | 11,834 → 11,918 | Complete |

Net estimated savings were 1,052 and 11,727 on the stalled cases. Guidance
added 37 and 36 estimated tokens on recovery. Each of the 60 stalled turns
recorded one explicit stop. All 60 legitimate retries finished, with zero
false stops. Successful reads can receive guidance but never trigger a stop.
Review caught a mixed failure/read cycle and incomplete evidence comparisons.
The tracker now requires a failure-only cycle, compares the full available
output alongside the error and rules out clipped evidence. Polling, steering,
cancellation, delegation, writes and compaction have targeted tests.

### Combined measurements

| Control | Earlier cumulative estimate | Combined | Earlier p50 µs | Combined p50 µs | Allocations before → after |
| --- | ---: | ---: | ---: | ---: | ---: |
| S01 one agent tool | 1,474 | 1,474 | — | 2,896 | 2,183 → 1,739 |
| S01 four agent tools | 4,993 | 4,993 | — | 5,723 | 5,305 → 3,895 |
| S01 six successful repeated calls | 8,187 | 8,187 | — | 7,464 | 7,586 → 5,472 |
| S01 agent history, 1,000 rows | 6,441 | 15,141 | 10,431 | 11,988 | 13,493 → 16,235 |
| S01 chat history, 1,000 rows | 2,931 | 14,544 | 8,082 | 10,076 | 10,487 → 14,229 |
| S04 chat, repeated | 41,964 | 29,784 | 10,370 | 9,528 | 4,003 → 3,844 |
| S04 agent, repeated | 103,673 | 82,357 | 26,577 | 21,992 | 15,699 → 10,834 |
| S04 chat, distinct | 41,964 | 41,964 | 10,427 | 9,781 | 3,973 → 3,807 |
| S04 agent, distinct | 103,673 | 103,673 | 27,034 | 22,181 | 15,654 → 10,719 |

The S01 history controls previously sent the recent tail. The combined run
sends all 1,000 protected rows within the preparation limit. That preserves
early constraints at a measurable cost. Repeated successful commands still
run six times. All controls completed without additional model calls. The
loopback timings include local storage and serialization and vary with host
load. Production savings depend on the workload and provider.
