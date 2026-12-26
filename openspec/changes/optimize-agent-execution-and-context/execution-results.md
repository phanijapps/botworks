---
id: openspec.changes.optimize-agent-execution-and-context.execution-results
title: S08–S10 shell, tool dispatch and Quick Chat measurements
type: note
area: openspec
status: active
summary: Local execution measurements, concurrency controls and interrupted-stream recovery for S08 through S10.
tags: [openspec, chat]
updated: 2026-12-25
---
# S08–S10 measurements

The starting revision is `31a5ad55`. See [S01](baseline.md) and [S05–S07](continuity-results.md).
The measurements use Linux amd64, Go 1.27.5, a single Go scheduler CPU,
temporary homes and scripted loopback responses. Timing cases run 30
measured samples. Durations include local scheduling and I/O. Parallel
phase sums may overlap. Model usage is fixture data. The measurements
cannot establish production billing or inference speed.

## S08 shell lifecycle

```sh
(cd agent-jk && GOWORK=off go test ./wardtools -run '^TestTurnShellPhases$' -bench 'Benchmark(TurnShell|ShellOutput|ShellLaunch|ShellCancel|ShellNotice)$' -benchtime=30x -benchmem -cpu=1 -count=1)
(cd engines/einohand && GOWORK=off go test . -run '^TestShellLifecycle$' -bench BenchmarkShellDispatch -benchtime=30x -benchmem -cpu=1 -count=1)
```

| Real Bash fixture | Wall p50/p95 µs before | Wall p50/p95 µs after | Setup p50 µs | Start p50 µs | Wait p50 µs | Output p50 µs | B/op before → after |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| No-op | 50,579/58,085 | 41,662/55,621 | 55 → 66 | 614 → 517 | 49,782 → 41,090 | 18 → 23 | 43,178 → 43,153 |
| Short output | 48,154/57,281 | 42,572/51,864 | 56 → 42 | 526 → 423 | 47,491 → 42,174 | 17 → 16 | 43,136 → 43,136 |
| Read | 54,274/62,519 | 49,979/59,846 | 57 → 41 | 529 → 435 | 53,636 → 49,489 | 19 → 15 | 43,200 → 43,200 |
| 6,000 lines | 80,068/90,451 | 66,482/71,883 | 36 → 52 | 589 → 591 | 66,246 → 64,987 | 12,668 → 1,083 | 12,844,751 → 524,828 |
| Intentional 20 ms wait | 79,403/87,293 | 79,295/89,142 | 62 → 63 | 702 → 724 | 78,627 → 78,350 | 20 → 20 | 43,186 → 43,128 |
| Bridged no-op | 43,131/69,496 | 52,833/60,872 | 178 → 249 | 441 → 574 | 42,471 → 52,148 | 12 → 14 | 47,508 → 47,505 |

The baseline added phase observation before changing the output path.
The isolated 6,000-line formatter fell from 7.34 ms to 0.207 ms and from
2,428 to 10 allocations. It now selects contiguous head and tail slices
once, with a total limit of 2,000 lines. Full capture, omission notices
and authorization checks remain in place. Short timings vary with host load.
The login and non-login no-op medians were 47.1 and 1.21 ms in the baseline.
The login shell stays because its profile can establish the user's PATH.
Start measures process creation. Wait includes profile initialization, the
command and pipe drain. Shim preparation measured 129 µs at baseline.
Runtime detection already runs once. Rewriting the run-local shim preserves
client mode changes and avoids trusting stale files.

The controlled agent dispatch with a fake inner shell measured 424 µs
median wall time including persistence. Median parsing was 10 µs, routing
3 µs, warm bridge lookup and each no-op hook below 1 µs, persistence
362 µs and tool publication 53 µs. Intervals overlap. One progress notice
fires after 10 seconds of waiting. The short-call timer cost 971 ns/op
and 429 B/op. Virtual-time tests cover cancellation and blocked delivery.
The revised cancellation test signals readiness from a child, checks its
PID and captured output and measures 392/652 µs p50/p95. The initial
pre-child readiness fixture measured 356/446 µs. The different signals
preclude a matched cancellation comparison.

Native Bash ran locally. PowerShell and WSL launch scripts, command text,
timeout wiring and cleanup were tested without starting their interpreters.
Native Windows, PowerShell and WSL execution were unavailable here.

## S09 independent reads

```sh
(cd daemon && GOWORK=off go test ./boot -run '^$' -bench 'Benchmark(ReadBatch|ReadCancellation)$' -benchtime=30x -benchmem -cpu=1 -count=1)
(cd zh && GOWORK=off go test -race ./domain -run TestToolBatch -count=20)
(cd daemon && GOWORK=off go test -race ./boot -run TestReadBatch -count=5)
```

Four 200 ms reads in one provider round, then a final answer. The
synthetic inner read uses the real command facade and execution loops.
The same call IDs, results, answer, round and token counts survived.
Wall time includes persistence, loopback and delivery.

| Path | Turn p50/p95 ms serial | Turn p50/p95 ms concurrent | Sum of tool durations ms | Peak | Allocations | Estimated input | Reported input |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Chat | 810.406/814.125 | 208.796/212.107 | 801.873 → 801.806 | 1 → 4 | 1,752 → 1,764 | 1,711 | 200 |
| Agent | 812.504/814.520 | 210.650/212.120 | 801.866 → 801.702 | 1 → 4 | 2,510 → 2,512 | 1,825 | 200 |

The synthetic worker cancellation benchmark measured 1/2 µs p50/p95
from cancellation to join, excluding persistence. The synchronous
ordering test withheld each of four results until all workers started,
released them in reverse and checked wire messages, durable rows and
events. A failure in one slot did not discard the other results. The
serialization controls measured 1.333 → 1.332 ms for plain chat,
2.909 → 3.029 ms for one agent shell call and 5.652 → 5.873 ms for
four sequential agent shell calls. These small differences are within
local timing variation.

Only host-owned independent readers can prepare a concurrent operation.
The facade accepts validated agent list/show and attachment list calls
when offered. Agent reads pin a roster snapshot. Attachment listing reads
only the current session. Tool hooks, unknown operations, generic commands,
writes, file materialization, skill work and delegation controls stay
ordered. Each group is capped at four. The caller serializes decisions,
durable records, tool events and the next prompt by ordinal. The measured
speedup applies to independently delayed work. Local registry and SQLite
reads have different costs.

Review found cancellation during admission could start a serial barrier,
and the facade could drop the execution ID. Cancellation checks now guard
both paths. Prepared calls verify the session and copy the execution ID.
Hook frames are published at ordered commit, with the tool duration
captured at worker completion. Race tests cover denial, separate sessions,
budget exhaustion and explicit cancellation.

## S10 Quick Chat preparation and recovery

```sh
(cd daemon && GOWORK=off go test ./boot -run '^$' -bench BenchmarkQuickChat -benchtime=30x -benchmem -cpu=1 -count=1)
(cd daemon && GOWORK=off go test ./chat -run '^TestQuickChat' -bench BenchmarkQuickChatLock -benchtime=30x -benchmem -cpu=1 -count=1)
(cd daemon && GOWORK=off go test ./boot -run '^$' -bench 'Benchmark(QuickChat|TurnObserved|Stalls|Context)$' -benchtime=30x -benchmem -cpu=1 -count=1)
(cd daemon && GOWORK=off go test -race ./boot ./chat ./server -run 'Test(QuickChat|ReadBatch|StreamRechecks|LeanClear|SessionRouting|VaultDeletion|ResearchSessionBusy|SyncPagination|DollarAgent|SendStream|TurnStreaming|TurnJSONFallback)' -count=5)
```

The paired measurements use the same local composer, memory record,
42 fixture skills, scripted reasoning and answer, SQLite and one model
round. Local preparation ends at dispatch. The delivery clock ends after
the first content callback. Prompt includes recall. Times are microseconds.
Each send changed seven database rows, reported 100 input and 10 output
tokens, delivered one answer and made zero duplicate provider calls.
The history case starts with 1,000 records.

| Fixture | Prep p50/p95 | Rank p50 | Recall p50 | Prompt p50 | Delivery p50 | Turn p50/p95 | Allocations | Estimated input |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| quick-plain | 2229/4103 → 2312/4234 | 1266 → 1371 | 8 → 7 | 63 → 61 | 2344 → 2425 | 2720/4998 → 2831/5231 | 6330 → 6323 | 524 |
| quick-disabled | 2179/3357 → 936/1054 | 1231 → 25 | 8 → 7 | 63 → 63 | 2296 → 1075 | 2673/4458 → 1426/2201 | 5948 → 702 | 524 |
| quick-history | 10626/11424 → 10664/14031 | 1760 → 2095 | 16 → 19 | 1648 → 1930 | 11362 → 11459 | 11735/13066 → 11861/15102 | 23012 → 20003 | 15024 |

Ordinary preparation stayed below 300 ms at P95. Its median admission
was 34 µs and uncontended lock time rounded to 0 µs. A synthetic 10 ms
lock hold produced 10,197/10,251 µs p50/p95 of waiting. A paused provider
test delivered the first content while generation remained blocked. A second
stream was refused, a clear was excluded and an independent research session
ran. Cancelling the provider kept only the accepted user row.

The enabled path still scans the live roster. Disabling offers avoids that
scan. The planner reuses the exact description size when no bytes change.
It measures the final payload after any replacement. The long-history
case saved 3,009 allocations. Its wall time varied between runs.
The more heavily loaded combined run measured ordinary local p50/p95
3130/6081 µs. Median session lookup was 71 µs, history 370 µs,
provider resolution and empty definition preparation each rounded to 0 µs,
first reasoning 3,323 µs, first content 3,326 µs, delivery 3,329 µs and
persistence 620 µs. The browser fixture observed 1.5 ms from click to
fetch in one run. This browser measurement uses a mocked stream and a
separate clock from the daemon benchmark.

An ambiguous stream gets one POST and up to four transcript reads with
100, 250 and 500 ms backoffs. The existing timeline wakes recovery on
later durable rows. A session switch triggers a read on return. The
client deduplicates at page commit, preserves clear and deletion epochs
and never treats a partial delta as a persisted answer. Attachment
submissions retain their existing identity. Browser tests use route
mocks, with the Vite proxy pointed at an isolated local fixture.

## Combined controls

The S01 column uses observed median wall time. S07 and S10 use the
corresponding 30-sample controls. Times are microseconds. Estimated
tokens reflect serialization and retained context. The scripted provider
reports fixed usage per round. Variations of highly local workloads are
sensitive to competing processes.

| Fixture | S01 p50 | S07 p50 | S10 p50/p95 | Rounds | Estimated input | Reported input | Allocations |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| plain | 1144 | 1320 | 1291/2172 | 1 | 44 | 100 | 565 |
| stream | 1142 | 1309 | 1288/2130 | 1 | 44 | 100 | 560 |
| agent | 1992 | 1918 | 1803/2866 | 1 | 696 | 100 | 1049 |
| one | 3282 | 2896 | 2805/3841 | 2 | 1584 | 200 | 1744 |
| many | 6260 | 5723 | 5364/6923 | 5 | 5268 | 500 | 3912 |
| history | 10431 | 11988 | 12626/14124 | 1 | 15196 | 100 | 16237 |
| chat_history | 8082 | 10076 | 10007/13279 | 1 | 14544 | 100 | 14232 |
| loop | 7759 | 7464 | 8595/11646 | 7 | 8572 | 700 | 5497 |

The larger histories include continuity evidence. Both history controls
cost more than S01. The alternating failure cases still stopped in five
rounds, at 1,318 chat and 5,383 agent estimated input tokens. All scripted
recovery cases finished. The synthetic independent-read speedups apply
to their measured delay. Short work with dependencies stays serial.

## S10A proportional recall

```sh
(cd daemon && GOWORK=off go test ./boot -run '^$' -bench BenchmarkHarborRecall -benchtime=10x -benchmem -cpu=1 -count=1)
(cd daemon && GOWORK=off go test -race ./boot ./chat ./server -run 'Test(QuickChatHarbor|Recall|ChatViewIncomplete|StreamChatMessageDisconnect)' -count=3)
(cd shards/memory && GOWORK=off go test -race ./alaya -run TestRealmsVectorRecall -count=3)
```

The S10 baseline at 6d29688d and the new path use the same scripted
provider, two dated Harbor records, an offered search skill and
in-memory semantic recall. Ten runs per case, one Go scheduler CPU.
The provider follows the saved-evidence instruction when present.
Its token reports reproduce the supplied counts. Local timings exclude
real inference and network latency. A scripted result demonstrates the
control path and request content. It cannot predict model compliance.

| Recall | S10 | S10A |
| --- | ---: | ---: |
| Requests / tools / search loads | 8 / 9 / 1 | 1 / 0 / 0 |
| Evidence bytes | 278 | 340 |
| Cumulative estimated input | 80,690 | 958 |
| Reported input / cached / output | 83,855 / 51,712 / 5,218 | 5,000 / 0 / 500 |
| Total reported tokens | 89,073 | 5,500 |
| Turn p50/p95 µs | 8,064/10,822 | 1,798/2,722 |
| Allocations | 3,308 | 779 |
| Correct dated answer | July | July |

Fresh research and change verification each used two requests and one
scripted verification. Missing or stale evidence led to an uncertainty
statement. Corrections supersede older facts. Explicit picks still carry
the full file. The memory block keeps authorized active facts, prioritizes
corrections and includes source and date. It has a 6,000-byte evidence
allowance with an omission notice for oversized records.

For a short recall-only question with matching evidence, use a soft
12,000-token turn allowance. Count input once, including cache hits,
and output separately. Estimate missing usage for decisions only.
Project the next context plus 1,500 tokens per optional tool and reserve
the synthesis context plus 1,000 tokens for its answer. Check the actual
prepared request before dispatch. An oversized reply or continued tool
requests can end the exchange explicitly incomplete. The decision is
observable without recording retrieved facts in diagnostics. This policy
does not limit explicit research, picks, attachments or agent runs.

## S10B usage scopes

```sh
(cd engines/einohand && GOWORK=off go test -race ./lib/store -run TestChatUsage -count=3)
(cd daemon && GOWORK=off go test -race ./boot ./chat ./server -run 'Test(QuickChatUsageAfterClear|Recall|ChatUsage)' -count=3)
(cd daemon && GOWORK=off ZBOT_CONFORMANCE=1 go test -race ./apiconformance -run TestChatUsageScopes -count=1 -v)
```

The conformance case uses an isolated loopback provider with eight scripted
delays. Its elapsed time measures the local end-to-end exchange, including
nine managed help calls. The storage case uses an exact 66,740 ms fixture.
The browser fixture presents the same numbers using generated state types.

| Scope | Input | Output | Cached | Uncached |
| --- | ---: | ---: | ---: | ---: |
| Historical at clear | 1,446,168 | 63,236 | 0 | 1,446,168 |
| Current after clear | 0 | 0 | 0 | 0 |
| Last response | 83,855 | 5,218 | 51,712 | 32,143 |
| Current after response | 83,855 | 5,218 | 51,712 | 32,143 |
| Historical after response | 1,530,023 | 68,454 | 51,712 | 1,478,311 |

The last response is absent after clear. The older aggregate in this
fixture has a known direct-chat origin. An unverified legacy root can
include agent work. Its counters remain intact and separate, with
historical direct coverage unavailable until new usage is recorded.
The first new subtotal is partial. Known zero and an omitted counter
are different. Uncached input requires complete input and cache reports.
A separate integration test clears a tracked 16,000-input conversation,
answers the Harbor question in one request and reopens the database.
It reads 5,000 input tokens for the response and current conversation
and 21,000 historically.

## S11 agent delivery

The synthetic single-round agent fixture uses the normal tool-enabled
request. It measures completed exchanges. The median was 1,994 µs
before S11 at `b86c3415` and 2,097 µs afterward. The corresponding
p95 values were 4,068 and 2,178 µs. Both runs used ten iterations and
one scheduler CPU, with 100 input and 10 output tokens reported per
exchange. The sample is too small to infer a speed change.

The gated final-answer fixture forced one tool round, one checkpoint
and one tool-free answer. The generated session-events client read the
first visible prefix while the provider was blocked. A separate browser
fixture held the send response until the preview was visible, then
checked disconnect, reconnect and a single authoritative reply.
The session stream carries bounded, replaceable prefixes. The HTTP
exchange still returns stored rows. No preview is written to history.

Run from the repository root.

```sh
cd daemon
GOWORK=off go test ./boot -run '^$' -bench 'BenchmarkTurnObserved/agent$' -benchtime=10x -benchmem -cpu=1 -count=1
GOWORK=off go test ./boot -run TestAgentAnswerPreview -count=1 -v
cd ../engines/einohand
GOWORK=off go test . ./lib/providers -run 'TestAccountAnswerPreview|TestOrderedToolFragments|TestSurfaceFinalizesWithoutToolsAtStepBound' -count=1
```
