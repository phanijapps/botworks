---
id: openspec.changes.optimize-agent-execution-and-context.release-results
title: S12 comparable release evidence
type: note
area: openspec
status: active
summary: Matched S01 and release workloads, local delivery and recovery checks, per-phase distributions, limitations and rollback.
tags: [openspec, chat]
updated: 2026-12-25
---
# S12 comparable release evidence

The release candidate preserved the scripted answers and call counts in all
13 S01 turn cases. Three medians fell and ten rose. No matched workload
met either the 40–60% elapsed-time reduction or the 50–75% estimated
input reduction hypothesis. The largest context increase was in Quick
Chat with 1,000 history rows. The release includes the older evidence
that S01 omitted. The fixed per-call usage reports were unchanged.

The dated Harbor recall completed with one request and no tools. Fresh
research and verification each made one authorized fixture check. The
budget refusal, truncated streams, cancellation and persistent stalls
remained explicit outcomes. These results support the tested behavior.
They do not establish production speed or token savings.

## Reproduction

Baseline `b34a26ae8b5de5d5f2a3ad64b9c8d473d52428c0` contains the S01
observer and both control paths. Release runtime
`930d0835f0673707d4817268a37befece561f55c` includes S02–S11.
The S12 working tree adds test fixtures and this report. The runtime
and public contract are identical to the release revision. See the
[original baseline](baseline.md), [context results](context-results.md),
[continuity results](continuity-results.md) and [delivery results](execution-results.md).

Use separate clean trees with the pinned dependencies available and a
temporary home. Run sequentially from the respective roots. The first
S01 run predates the observer. The comparison here reruns the committed
S01 code, with observation on in both columns. The additional release
cases have no equivalent S01 run.

```sh
# S01
(cd daemon && GOWORK=off go test ./boot -run '^TestTurnFixture$' -bench '^BenchmarkTurn(Observed|Reference)$' -benchtime=30x -benchmem -cpu=1 -count=1)
(cd agent-jk && GOWORK=off go test ./wardtools -run '^TestTurnShellPhases$' -bench '^BenchmarkTurnShell$' -benchtime=30x -benchmem -cpu=1 -count=1)
# S12
(cd daemon && GOWORK=off go test ./boot -run '^TestReleaseRegression$' -count=1 -v)
(cd daemon && GOWORK=off go test ./boot -run '^Test(TurnFixture|QuickChatHarbor|QuickChatUsageAfterClear|QuickChatWiredRecall|ContinuityAfterReopen|ContinuityRepeatedResults|EvidenceRounds|ReadBatchRound|ReadBatchCancel|AgentAnswerPreview|FragmentedToolDispatch)$' -bench '^Benchmark(TurnObserved|TurnReference|HarborRecall|QuickChat|Release|AgentAnswerPreview|ReadBatch|ReadCancellation|Context|Stalls|Continuity)$' -benchtime=30x -benchmem -cpu=1 -count=1)
(cd agent-jk && GOWORK=off go test ./wardtools -run '^TestTurnShellPhases$' -bench '^BenchmarkTurnShell$' -benchtime=30x -benchmem -cpu=1 -count=1)
```

Linux amd64, Intel Xeon Gold 6140 at 2.30 GHz, Go 1.27.5, cgo, one Go
scheduler CPU, ordinary builds with encoding/json. Each timing case has
one warm-up and 30 measured iterations. The scripts use fixed inputs
without a random seed. All services run locally. SQLite and memory fixtures
use temporary stores. The original turn cases, Quick Chat, read batches,
stalls, context and continuity reuse a warm service with fresh sessions.
Harbor, agent preview and BenchmarkRelease recreate their provider and
store per sample. The Harbor provider is in-process. Each shell case
uses a fresh process. The fixtures simulate usage and cache hits without
a provider cache. Results describe these conditions only.

The matched turn cases use the same fixed question, model, scripted
responses, tool commands, history sizes and call limits. S12 adds checks
and measurements. The release run also contains the additional workloads,
which change run order and can affect scheduling. A second run of the
original benchmark command against the unmodified release revision
confirmed identical round, tool, request-size and token totals. Its
wall times are a separate sensitivity check below.

Wall intervals cover the send through the terminal result. Seeding and
verification are outside the timer. For restart cases the database reopen
precedes the timed send. The post-clear case measures only the new send.
Preview timings include the gated subscriber's check before release.
Phase values sum intervals per turn, except first signals measured from
admission. Phases can overlap. Nearest-rank p50 and p95 use observations
15 and 29. Heap bytes and allocations are means per operation.
Estimated tokens are request-size estimates, distinct from the provider's
reported input. Cache hits are a subset of input. A dash denotes unavailable
data. Percentages use (release − baseline) / baseline. Negative changes
indicate reductions. No timing threshold determines correctness.

## Matched turns

| Turn | S01 µs p50/p95 | Release µs p50/p95 | Δ p50 | Δ p95 | Cumulative estimate | Request bytes |
| --- | --- | --- | --- | --- | --- | --- |
| plain | 1041/1121 | 1484/1538 | 42.6% | 37.2% | 44 → 44 (0.0%) | 36 → 36 |
| stream | 1040/1892 | 1484/1539 | 42.7% | -18.7% | 44 → 44 (0.0%) | 36 → 36 |
| chat_retry | 5873/7185 | 6670/8199 | 13.6% | 14.1% | 2969 → 2969 (0.0%) | 8131 → 8131 |
| agent | 1734/2883 | 2012/2065 | 16.0% | -28.4% | 641 → 696 (8.6%) | 1827 → 1992 |
| one | 2853/4393 | 3034/4375 | 6.3% | -0.4% | 1474 → 1584 (7.5%) | 4230 → 4560 |
| many | 6102/8952 | 5739/7552 | -5.9% | -15.6% | 4993 → 5268 (5.5%) | 14495 → 15321 |
| large | 5517/29560 | 4403/7417 | -20.2% | -74.9% | 17867 → 17977 (0.6%) | 53409 → 53739 |
| history | 8997/11651 | 11559/12516 | 28.5% | 7.4% | 6441 → 15196 (135.9%) | 19227 → 45492 |
| chat_history | 6936/8406 | 10242/10757 | 47.7% | 28.0% | 2931 → 14544 (396.2%) | 8695 → 43536 |
| loop | 8068/10875 | 7640/10677 | -5.3% | -1.8% | 8187 → 8572 (4.7%) | 23884 → 25040 |
| slow | 27865/31108 | 28069/30375 | 0.7% | -2.4% | 1474 → 1584 (7.5%) | 4230 → 4560 |
| cancel | 2038/2918 | 2428/3444 | 19.1% | 18.0% | 641 → 696 (8.6%) | 1827 → 1992 |
| failure | 1379/1988 | 1597/1704 | 15.8% | -14.3% | 641 → 696 (8.6%) | 1827 → 1992 |

| Turn | Requests / tools / retries | Reported input / output | Final estimate | Heap B/op | Allocations/op | Observer off p50/p95 µs |
| --- | --- | --- | --- | --- | --- | --- |
| plain | 1/0/0 | 100/10 | 44 | 34282 → 41838 (22.0%) | 535 → 608 (13.6%) | 1079/1155 → 1455/1516 |
| stream | 1/0/0 | 100/10 | 44 | 100664 → 106353 (5.7%) | 531 → 601 (13.2%) | 1058/1793 → 1470/2416 |
| chat_retry | 8/6/1 | 800/80 | 684 | 258293 → 281840 (9.1%) | 3287 → 3372 (2.6%) | 6148/10264 → 6771/8285 |
| agent | 1/0/0 | 100/10 | 696 | 129649 → 100900 (-22.2%) | 1191 → 1054 (-11.5%) | 1679/2501 → 2004/3062 |
| one | 2/1/0 | 200/20 | 888 | 244362 → 163622 (-33.0%) | 2183 → 1750 (-19.8%) | 2835/4425 → 2996/5866 |
| many | 5/4/0 | 500/50 | 1398 | 612467 → 370514 (-39.5%) | 5305 → 3917 (-26.2%) | 5879/7693 → 5724/7688 |
| large | 2/1/0 | 200/20 | 17281 | 1428888 → 1287145 (-9.9%) | 2222 → 1778 (-20.0%) | 3576/5834 → 4337/6709 |
| history | 1/0/0 | 100/10 | 15196 | 3622865 → 3432639 (-5.3%) | 13491 → 16233 (20.3%) | 8769/10145 → 12069/12559 |
| chat_history | 1/0/0 | 100/10 | 14544 | 1959330 → 3200952 (63.4%) | 10487 → 14260 (36.0%) | 6999/8609 → 10217/10902 |
| loop | 7/6/0 | 700/70 | 1737 | 873010 → 535209 (-38.7%) | 7586 → 5502 (-27.5%) | 8733/13372 → 7442/9985 |
| slow | 2/1/0 | 200/20 | 888 | 244270 → 163746 (-33.0%) | 2183 → 1751 (-19.8%) | 26635/30811 → 26833/31252 |
| cancel | 1/1/0 | 100/10 | 696 | 152061 → 123891 (-18.5%) | 1421 → 1299 (-8.6%) | 2099/3414 → 2381/3291 |
| failure | 1/0/0 | — | 696 | 118221 → 89275 (-24.5%) | 1029 → 893 (-13.2%) | 1422/2149 → 1678/1736 |

The failure case returned HTTP 400 without usage. Cancellation occurred
inside the first tool. Both revisions reported those outcomes and neither
produced a successful answer. All other turns returned the expected answer.
The check validates the question, relevant history, tool identity, result
ordering and durable row counts. In the retry fixture the provider asks
for an extra tool after six calls. The answer follows one retry and the
extra call never executes. The mock reports 100 input and 10 output tokens
per successful request. Cache information is unavailable throughout.

The agent history median rose from 8,997 to 11,559 µs. The Quick Chat
history estimate rose from 2,931 to 14,544 tokens. The release reads
older complete exchanges to protect continuity. The 1,000 rows repeat
the same fact, so this workload exposes the cost of retaining repetitive
history. Smaller agent allocations did not imply lower cumulative input.
The 100 KiB case had an unusually high S01 p95. A short local benchmark
cannot distinguish scheduling effects from a sustained speed change.

### Sensitivity to run order

The unmodified release run used the original S01 command. These are
separate observations. The estimates and outcomes matched the S12 run.

| Turn | Release only p50/p95 µs | Combined run p50/p95 µs |
| --- | --- | --- |
| plain | 1472/1563 | 1484/1538 |
| stream | 1449/2287 | 1484/1539 |
| chat_retry | 6572/8011 | 6670/8199 |
| agent | 1971/2157 | 2012/2065 |
| one | 2963/3935 | 3034/4375 |
| many | 5531/7331 | 5739/7552 |
| large | 4294/6109 | 4403/7417 |
| history | 10994/12276 | 11559/12516 |
| chat_history | 9248/10404 | 10242/10757 |
| loop | 7207/9192 | 7640/10677 |
| slow | 28853/29442 | 28069/30375 |
| cancel | 2272/3122 | 2428/3444 |
| failure | 1603/1704 | 1597/1704 |

## Shell process controls

| Shell | S01 p50/p95 µs | Release p50/p95 µs | Δ p50 | Δ p95 | Heap B/op | Allocations/op |
| --- | --- | --- | --- | --- | --- | --- |
| noop | 47989/61056 | 51392/60104 | 7.1% | -1.6% | 40168 → 43354 (7.9%) | 84 → 88 (4.8%) |
| short | — | 53950/64218 | — | — | 43330 | 89 |
| read | — | 57395/66942 | — | — | 43376 | 90 |
| large | — | 70707/81077 | — | — | 524740 | 134 |
| slow | 78629/86545 | 80490/85634 | 2.4% | -1.1% | 40244 → 43370 (7.8%) | 84 → 88 (4.8%) |
| bridge | — | 53842/63148 | — | — | 47765 | 123 |

Only the no-op and 20 ms sleep have S01 counterparts. Process wait
dominates both. The worker process still starts for each invocation.

## Additional cases

| Fixture | Outcome | p50/p95 µs | Requests / tools / retries | Estimate / final | Input / cached / output | Request B | Heap B/op | Allocations/op |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| AgentAnswerPreview/complete | completed | 4134/9451 | 3/1/0 | 1286/272 | 100/—/10 (partial) | 3569 | 271291 | 2340 |
| AgentAnswerPreview/json | completed | 3662/5232 | 3/1/0 | 1286/272 | 100/—/10 (partial) | 3569 | 191174 | 2151 |
| AgentAnswerPreview/truncated | failed | 3848/6189 | 3/1/0 | 1286/272 | 100/—/10 (partial) | 3569 | 266500 | 2278 |
| HarborRecall/recall | completed | 1798/1931 | 1/0/0 | 958/958 | 5000/0/500 | 2776 | 78828 | 818 |
| HarborRecall/stale | completed | 1767/2451 | 1/0/0 | 924/924 | 5000/0/500 | 2675 | 68601 | 787 |
| HarborRecall/missing | completed | 1747/2966 | 1/0/0 | 832/832 | 5000/0/500 | 2398 | 58329 | 742 |
| HarborRecall/fresh | completed | 2464/2662 | 2/1/0 | 2004/1043 | 16000/7000/1100 | 5817 | 103574 | 1095 |
| HarborRecall/verify | completed | 2458/3027 | 2/1/0 | 2005/1044 | 16000/7000/1100 | 5821 | 104028 | 1098 |
| HarborRecall/picked | completed | 1885/3401 | 1/0/0 | 8871/8871 | 5000/0/500 | 26517 | 313858 | 820 |
| HarborRecall/post-clear | completed | 1594/3332 | 1/0/0 | 958/958 | 5000/0/500 | 2776 | 76857 | 775 |
| HarborRecall/budget | completed | 1907/2352 | 2/0/0 | 1946/988 | 10200/6000/550 | 5643 | 94669 | 915 |
| HarborRecall/incomplete | failed | 1600/1875 | 2/0/0 | 1946/988 | 10200/6000/550 | 5643 | 84560 | 824 |
| QuickChat/quick-plain | completed | 3106/5181 | 1/0/0 | 781/781 | 100/—/10 | 2246 | 941504 | 6386 |
| QuickChat/quick-disabled | completed | 1570/2947 | 1/0/0 | 781/781 | 100/—/10 | 2246 | 142424 | 759 |
| QuickChat/quick-history | completed | 11802/15363 | 1/0/0 | 15281/15281 | 100/—/10 | 45746 | 4374224 | 20048 |
| ReadBatch/chat-true | completed | 210298/211262 | 2/4/0 | 1711/1011 | 200/—/20 | 4940 | 134621 | 1815 |
| ReadBatch/chat-false | completed | 209616/212056 | 2/4/0 | 1825/1129 | 200/—/20 | 5283 | 234626 | 2524 |
| Release/restart-chat | completed | 5218/8958 | 1/0/0 | 6295/6295 | 100/—/10 | 18788 | 1729151 | 7050 |
| Release/restart-agent | completed | 5745/10475 | 1/0/0 | 6949/6949 | 100/—/10 | 20750 | 1786741 | 8137 |
| Release/attachment | completed | 1985/3412 | 1/0/0 | 144/144 | 100/—/10 | 336 | 79077 | 1003 |
| Release/fallback | completed | 1729/4849 | 1/0/0 | 44/44 | 100/—/10 | 36 | 64447 | 712 |
| Release/interrupted | failed | 1452/1646 | 1/0/0 | 44/44 | 100/40/10 | 36 | 123713 | 630 |
| Release/delegation | completed | 6201/10362 | 4/2/0 | 4231/1397 | 400/—/40 | 12307 | 434435 | 3685 |
| Continuity/chat | completed | 9538/11437 | 7/6/0 | 29784/4745 | 700/—/70 | 88672 | 1635533 | 3900 |
| Continuity/agent | completed | 22019/25185 | 11/10/0 | 82962/7711 | 1100/—/110 | 247823 | 6726512 | 10868 |
| Stalls/chat | stalled | 5278/7515 | 5/5/0 | 1318/460 | 500/—/50 | 3467 | 195803 | 2556 |
| Stalls/agent | stalled | 6212/8873 | 5/5/0 | 5383/1451 | 500/—/50 | 15663 | 412573 | 4292 |
| Stalls/chat_retry | completed | 5661/6481 | 6/5/0 | 1783/504 | 600/—/60 | 4765 | 211759 | 2765 |
| Stalls/agent_retry | completed | 11800/15079 | 11/10/0 | 17372/2430 | 1100/—/110 | 51050 | 932933 | 9098 |
| Context/chat | completed | 9803/12394 | 7/6/0 | 41964/9820 | 700/—/70 | 125212 | 1831048 | 3864 |
| Context/agent | completed | 22242/24735 | 11/10/0 | 104278/15832 | 1100/—/110 | 311771 | 7171030 | 10753 |
| Context/output10 | completed | 8324/10452 | 5/4/0 | 24868/7867 | 500/—/50 | 74124 | 1827848 | 4343 |
| Context/output100 | completed | 14834/17193 | 5/4/0 | 77119/20930 | 500/—/50 | 230874 | 7784065 | 4404 |
| Context/output1000 | completed | 17913/20699 | 5/4/0 | 77121/20931 | 500/—/50 | 230878 | 14994693 | 4450 |

The three preview cases report usage for one of three requests.
The checkpoint and final answer omit usage. The session-events client
received the first visible fragment at 3281/7957 µs
before the provider could finish. The truncated case delivered a preview
at 3186/4953 µs and committed no final answer.
The JSON fallback returned a complete answer without a preview.
The separate Quick Chat interruption recorded 40 cached tokens within 100
input and retained only the accepted user message. The fallback case
reported no first fragment. The UI tests cover disconnect, replay, a
stale event within the same millisecond and a single reconciled answer.

The recall fixture includes two dated findings and a correction from
June to July. Missing and stale data produced explicit uncertainty.
The offered search skill stayed unloaded. The selected skill is a separate
case with its full instructions. The budget fixture reported 9,500 input
on the first request and 700 on the final synthesis. The projected next
tool exceeded the allowance. Both variants blocked dispatch. The provider
that asked for another tool returned an incomplete outcome.

After clearing, the new answer used 5,000 input and 500 output. Reopening
the store preserved 21,000 historical input and 1,600 output. The separate
exact regression fixture retained 1,530,023 historical input and 68,454
output. Last response and current conversation each recorded 83,855 input,
including 51,712 cached, and 5,218 output. Duplicate completion was refused.

The restart fixtures reopened a database containing a legacy marker,
420 source messages, a private child row, a tool result and a correction.
Both request paths retained the earlier decision, the correction and
the tool's evidence in order. The private child and raw path stayed out.
The attachment sent a reference without exposing the file bytes or changing
the user text. The delegation required a child answer and a successful
wait before the parent could confirm the finding.

The four reads overlapped with a peak of four workers in each session
type. Their controlled delay was 200 ms per read. The cancellation control
measured 1/1 µs from cancellation to worker join
with 1350 B/op and 29 allocations/op.
This is a worker interval. It excludes admission and setup.

### Repeated evidence compared with distinct evidence

| Control | Turn p50 µs | Estimated input | Final estimate | Tools |
| --- | --- | --- | --- | --- |
| chat | 9803 → 9538 (-2.7%) | 41964 → 29784 (-29.0%) | 9820 → 4745 (-51.7%) | 6 → 6 |
| agent | 22242 → 22019 (-1.0%) | 104278 → 82962 (-20.4%) | 15832 → 7711 (-51.3%) | 10 → 10 |

Each 12,000-byte call still occurred. The repeated and distinct inputs
are different workloads. This control shows the cost of repetition and
does not measure a revision change. The distinct case retained the new
evidence. The repeated case preserved durable tool bodies and call IDs.
The stall cases stopped at five failures after corrective guidance.
The recovery cases executed the scheduled remaining calls and completed.
A smaller final request alone cannot offset a missing fact, a repeated
side effect or more cumulative work.

The deterministic negative control compares four distinct tool results
with eight repeated results. The final estimate fell from 8,534 to 7,308
while cumulative input rose from 27,536 to 67,742. The test flagged the
extra calls and higher cumulative cost as a regression. It also rejected
an otherwise identical result with a missing required fact. This deliberate
mismatch exercises the release check outside the matched timing tables.

## Phase distributions

Values are p50/p95 microseconds for observed phases, each with 30 samples.
Absent phases are unavailable. Zero means a measured duration below one
microsecond. The benchmark output includes the sample count per phase.

### S01 turns

| Workload | Phase p50/p95 µs |
| --- | --- |
| plain | admit 34/36 · delivery 53/72 · history 141/158 · lock 0/0 · persist 448/491 · prompt 1/1 · provider 115/136 |
| stream | admit 34/45 · answer 717/1537 · delivery 53/84 · history 140/169 · lock 0/0 · persist 459/531 · prompt 1/2 · provider 112/814 · reasoning 714/1534 |
| chat_retry | admit 34/37 · delivery 49/70 · history 139/151 · lock 0/0 · persist 2978/3227 · prep 2/3 · prompt 4/4 · provider 978/2254 · tool 10/21 |
| agent | admit 250/303 · compact 42/54 · delivery 236/283 · history 106/123 · persist 714/818 · prompt 27/36 · provider 176/640 |
| one | admit 237/288 · compact 92/126 · delivery 271/542 · history 108/132 · output 0/0 · persist 1251/1453 · prep 9/18 · prompt 54/70 · provider 378/1124 · tool 67/89 |
| many | admit 246/355 · compact 273/385 · delivery 294/562 · history 107/133 · output 0/0 · persist 2997/3717 · prep 40/48 · prompt 128/191 · provider 971/2820 · tool 137/176 |
| large | admit 279/708 · compact 181/573 · delivery 327/2709 · history 110/255 · output 9/40 · persist 1647/10582 · prep 10/74 · prompt 55/167 · provider 817/10477 · tool 108/609 |
| history | admit 337/650 · compact 314/598 · delivery 244/298 · history 4216/5688 · persist 760/1076 · prompt 46/79 · provider 1043/3137 |
| chat_history | admit 39/51 · delivery 56/76 · history 3933/5911 · lock 0/0 · persist 513/625 · prompt 275/382 · provider 1423/2105 |
| loop | admit 239/279 · compact 399/465 · delivery 302/333 · history 102/116 · output 0/0 · persist 3985/4339 · prep 57/74 · prompt 176/212 · provider 1305/3115 · tool 176/201 |
| slow | admit 816/970 · compact 248/351 · delivery 910/989 · history 360/393 · output 0/0 · persist 3384/4352 · prep 11/32 · prompt 141/208 · provider 888/1317 · tool 20269/20393 |
| cancel | admit 238/269 · compact 41/53 · delivery 259/296 · history 100/126 · output 0/0 · persist 905/1030 · prep 9/18 · prompt 24/37 · provider 185/320 · tool 67/87 |
| failure | admit 238/256 · compact 42/55 · delivery 188/225 · history 101/120 · persist 436/474 · prompt 27/36 · provider 134/362 |

### Release turns

| Workload | Phase p50/p95 µs |
| --- | --- |
| plain | admit 38/40 · defs 0/0 · delivery 57/69 · history 322/339 · local 937/975 · lock 0/0 · persist 560/593 · prompt 2/8 · provider 130/137 · resolve 0/0 · session 63/70 |
| stream | admit 38/44 · answer 1049/1103 · defs 0/0 · delivery 58/81 · first_delivery 1050/1104 · history 314/346 · local 931/981 · lock 0/0 · persist 553/591 · prompt 2/3 · provider 129/146 · reasoning 1046/1101 · resolve 0/0 · session 64/77 |
| chat_retry | admit 39/52 · defs 6/7 · delivery 54/73 · history 314/344 · local 931/1035 · lock 0/0 · persist 3276/3550 · prep 3/4 · prompt 8/14 · provider 1098/2336 · resolve 0/0 · session 63/80 · tool 3/3 |
| agent | admit 404/421 · compact 4/4 · delivery 244/265 · history 306/326 · persist 729/768 · prompt 0/0 · provider 205/222 · session 37/47 |
| one | admit 406/492 · bridge 47/64 · compact 29/53 · delivery 293/315 · history 308/334 · output 0/0 · persist 1321/1416 · prep 10/23 · prompt 1/2 · provider 433/1288 · publish 57/73 · routing 4/5 · session 37/51 · shell_args 10/22 · tool 72/90 |
| many | admit 398/459 · bridge 47/55 · compact 163/214 · delivery 304/593 · history 307/336 · output 0/0 · persist 2974/3218 · prep 48/74 · prompt 3/4 · provider 1078/1795 · publish 228/263 · routing 18/26 · session 36/49 · shell_args 41/61 · tool 152/207 |
| large | admit 412/750 · bridge 52/78 · compact 358/1218 · delivery 328/553 · history 322/612 · output 8/114 · persist 1562/2198 · prep 11/20 · prompt 1/2 · provider 811/2337 · publish 220/659 · routing 4/7 · session 38/58 · shell_args 11/20 · tool 114/299 |
| history | admit 490/606 · compact 647/1339 · delivery 240/282 · history 4893/6842 · persist 748/896 · prompt 16/61 · provider 1963/4103 · session 38/52 |
| chat_history | admit 39/42 · defs 1/1 · delivery 56/71 · history 3981/5122 · local 8509/9203 · lock 0/0 · persist 580/638 · prompt 2242/3081 · provider 1220/2478 · resolve 0/1 · session 63/75 |
| loop | admit 406/466 · bridge 48/62 · compact 294/430 · delivery 313/391 · history 307/337 · output 0/0 · persist 4133/4482 · prep 75/101 · prompt 5/6 · provider 1508/3933 · publish 340/385 · routing 27/38 · session 36/38 · shell_args 64/95 · tool 204/240 |
| slow | admit 1286/1339 · bridge 57/176 · compact 82/115 · delivery 909/1035 · history 989/1083 · output 0/0 · persist 3093/4374 · prep 13/35 · prompt 3/5 · provider 910/1378 · publish 179/236 · routing 4/13 · session 121/141 · shell_args 12/35 · tool 20301/20533 |
| cancel | admit 401/634 · bridge 47/62 · compact 4/5 · delivery 291/452 · history 308/517 · output 0/0 · persist 985/1490 · prep 10/21 · prompt 0/1 · provider 221/467 · publish 57/89 · routing 4/6 · session 37/67 · shell_args 10/21 · tool 74/110 |
| failure | admit 373/417 · compact 4/4 · delivery 188/212 · history 299/330 · persist 446/477 · prompt 0/1 · provider 156/175 · session 35/47 |

### Additional release turns

| Workload | Phase p50/p95 µs |
| --- | --- |
| AgentAnswerPreview/complete | admit 533/1553 · bridge 45/113 · compact 38/110 · delivery 298/754 · history 330/1093 · output 0/0 · persist 1497/3496 · prep 11/33 · preview 3281/7957 · prompt 47/119 · provider 1098/2809 · publish 60/134 · routing 4/13 · session 85/242 · shell_args 11/32 · tool 75/189 |
| AgentAnswerPreview/json | admit 483/600 · bridge 41/49 · compact 36/52 · delivery 293/427 · history 317/347 · output 0/0 · persist 1470/1593 · prep 10/20 · prompt 44/62 · provider 743/1944 · publish 57/85 · routing 4/5 · session 73/101 · shell_args 10/20 · tool 68/92 |
| AgentAnswerPreview/truncated | admit 502/585 · bridge 43/52 · compact 38/56 · delivery 302/359 · history 325/360 · output 0/0 · persist 1245/1384 · prep 11/16 · preview 3186/4953 · prompt 47/65 · provider 1083/2267 · publish 58/76 · routing 5/5 · session 75/95 · shell_args 10/15 · tool 72/94 |
| HarborRecall/recall | admit 224/259 · compact 8/10 · defs 6/17 · delivery 57/67 · history 329/397 · local 1389/1520 · lock 0/0 · persist 557/609 · prompt 112/139 · provider 3/6 · rank 21/24 · recall 18/33 · resolve 0/0 · session 249/290 |
| HarborRecall/stale | admit 227/259 · compact 8/13 · defs 6/10 · delivery 57/71 · history 337/376 · local 1357/1703 · lock 0/0 · persist 556/623 · prompt 98/389 · provider 3/8 · rank 21/28 · recall 14/26 · resolve 0/0 · session 253/303 |
| HarborRecall/missing | admit 229/245 · compact 7/10 · defs 6/8 · delivery 57/75 · history 337/590 · local 1333/2573 · lock 0/0 · persist 563/603 · prompt 81/124 · provider 3/7 · rank 21/34 · recall 9/19 · resolve 0/0 · session 253/289 |
| HarborRecall/fresh | admit 224/243 · compact 24/49 · defs 7/15 · delivery 54/64 · history 331/361 · local 1366/1442 · lock 0/0 · persist 1018/1163 · prep 0/1 · prompt 107/129 · provider 10/14 · rank 20/22 · recall 18/26 · resolve 0/0 · session 250/267 · tool 0/0 |
| HarborRecall/verify | admit 225/258 · compact 24/37 · defs 6/9 · delivery 54/61 · history 331/364 · local 1367/1638 · lock 0/0 · persist 1015/1064 · prep 0/2 · prompt 109/155 · provider 10/16 · rank 21/28 · recall 18/30 · resolve 0/0 · session 249/287 · tool 0/0 |
| HarborRecall/picked | admit 241/269 · defs 7/9 · delivery 56/90 · history 319/383 · local 1466/2940 · lock 0/0 · persist 546/623 · prompt 159/1176 · provider 21/28 · recall 18/29 · resolve 0/0 · session 266/293 |
| HarborRecall/post-clear | admit 45/127 · compact 9/15 · defs 6/16 · delivery 57/68 · history 334/1055 · local 1179/2916 · lock 0/0 · persist 573/962 · prompt 108/291 · provider 3/5 · rank 21/72 · recall 17/30 · resolve 0/0 · session 71/206 |
| HarborRecall/budget | admit 228/255 · compact 17/41 · defs 6/15 · delivery 56/73 · history 336/451 · local 1381/1726 · lock 0/0 · persist 562/797 · prompt 113/205 · provider 10/17 · rank 21/37 · recall 18/28 · resolve 0/0 · session 253/280 |
| HarborRecall/incomplete | admit 223/246 · compact 17/25 · defs 6/11 · history 329/363 · local 1354/1516 · lock 0/0 · persist 226/257 · prompt 108/140 · provider 11/13 · rank 20/32 · recall 18/36 · resolve 0/0 · session 247/270 |
| QuickChat/quick-plain | admit 35/55 · answer 2661/4744 · compact 7/43 · defs 0/0 · delivery 57/71 · first_delivery 2662/4746 · history 320/356 · local 2455/3941 · lock 0/0 · persist 593/646 · prompt 69/180 · provider 135/1005 · rank 1386/2728 · reasoning 2658/4741 · recall 8/19 · resolve 0/0 · session 60/83 |
| QuickChat/quick-disabled | admit 35/57 · answer 1146/2477 · compact 7/10 · defs 0/0 · delivery 57/80 · first_delivery 1148/2479 · history 316/343 · local 1028/1844 · lock 0/0 · persist 551/618 · prompt 69/139 · provider 131/558 · rank 26/43 · reasoning 1144/2474 · recall 7/18 · resolve 0/0 · session 60/82 |
| QuickChat/quick-history | admit 39/51 · answer 11333/14755 · compact 697/1998 · defs 1/1 · delivery 57/69 · first_delivery 11335/14757 · history 5380/7785 · local 10559/14000 · lock 0/0 · persist 641/979 · prompt 1558/3063 · provider 699/1918 · rank 1834/3327 · reasoning 11329/14752 · recall 15/23 · resolve 0/1 · session 64/74 |
| ReadBatch/chat-true | admit 127/152 · defs 64/107 · delivery 172/224 · history 1056/1111 · local 2936/3235 · lock 0/0 · output 1/2 · persist 4828/5451 · prep 0/1 · prompt 75/115 · provider 687/944 · resolve 0/1 · session 213/239 · tool 801769/802164 |
| ReadBatch/chat-false | admit 958/1349 · compact 132/164 · delivery 840/1035 · history 354/712 · output 1/1 · persist 5614/6380 · prompt 3/4 · provider 964/1427 · publish 715/869 · session 120/127 · tool 801714/802082 |
| Release/restart-chat | admit 55/63 · defs 1/1 · delivery 57/68 · history 2093/3648 · local 3639/6080 · lock 0/0 · persist 618/662 · prompt 400/1304 · provider 1128/3268 · resolve 0/1 · session 83/96 |
| Release/restart-agent | admit 471/562 · compact 243/511 · delivery 235/271 · history 1886/3446 · persist 743/852 · prompt 1/43 · provider 1478/3748 · session 49/66 |
| Release/attachment | admit 38/50 · defs 0/0 · delivery 57/82 · history 316/344 · local 1236/1377 · lock 0/0 · persist 761/824 · prompt 6/7 · provider 320/937 · resolve 0/0 · session 62/82 |
| Release/fallback | admit 48/59 · defs 0/1 · delivery 59/73 · first_delivery 1299/4189 · history 338/409 · local 971/1206 · lock 0/0 · persist 566/640 · prompt 3/8 · provider 318/971 · resolve 0/0 · session 74/87 |
| Release/interrupted | admit 46/54 · answer 1286/1480 · defs 0/0 · delivery 1/2 · first_delivery 1286/1480 · history 327/378 · local 971/1059 · lock 0/0 · persist 209/243 · prompt 2/3 · provider 323/524 · resolve 0/0 · session 72/85 |
| Release/delegation | admit 428/1321 · compact 48/63 · delivery 318/449 · history 650/1379 · output 0/0 · persist 2704/3981 · prep 24/36 · prompt 3/11 · provider 2925/4758 · publish 113/146 · routing 6/8 · session 46/64 · shell_args 24/36 · tool 901/1409 |
| Continuity/chat | admit 39/45 · compact 1047/1415 · defs 7/8 · delivery 56/70 · history 317/364 · local 930/1292 · lock 0/0 · persist 3596/3722 · prep 5/6 · prompt 9/14 · provider 1529/3263 · resolve 0/0 · session 64/73 · tool 54/140 |
| Continuity/agent | admit 433/499 · bridge 56/69 · compact 5688/6874 · delivery 413/743 · history 313/342 · output 1/1 · persist 7981/9450 · prep 114/123 · prompt 10/16 · provider 5665/7140 · publish 1048/2225 · routing 48/58 · session 38/43 · shell_args 113/118 · tool 397/466 |
| Stalls/chat | admit 38/54 · defs 6/15 · history 316/364 · local 925/1197 · lock 0/0 · persist 2476/2964 · prep 2/3 · prompt 9/19 · provider 682/2155 · resolve 0/0 · session 63/79 · tool 2/3 |
| Stalls/agent | admit 395/528 · bridge 49/69 · compact 165/275 · delivery 310/800 · history 308/332 · output 0/0 · persist 3381/4042 · prep 60/82 · prompt 106/149 · provider 1096/2579 · publish 293/423 · routing 22/42 · session 37/56 · shell_args 53/71 · tool 179/242 |
| Stalls/chat_retry | admit 38/48 · defs 6/18 · delivery 54/80 · history 324/357 · local 942/1022 · lock 0/0 · persist 2827/3101 · prep 2/3 · prompt 9/25 · provider 812/1551 · resolve 0/0 · session 63/73 · tool 2/3 |
| Stalls/agent_retry | admit 389/456 · bridge 50/54 · compact 679/916 · delivery 334/393 · history 309/328 · output 1/1 · persist 6557/7010 · prep 108/133 · prompt 55/91 · provider 2478/5104 · publish 597/700 · routing 45/57 · session 37/46 · shell_args 106/132 · tool 296/376 |
| Context/chat | admit 39/51 · compact 994/1640 · defs 7/8 · delivery 56/75 · history 316/347 · local 939/1031 · lock 0/0 · persist 3586/3752 · prep 4/6 · prompt 9/14 · provider 1986/3113 · resolve 0/0 · session 64/83 · tool 44/126 |
| Context/agent | admit 437/547 · bridge 54/70 · compact 5723/6577 · delivery 413/714 · history 314/337 · output 1/1 · persist 7861/9311 · prep 112/126 · prompt 9/14 · provider 5828/7085 · publish 1003/2178 · routing 46/54 · session 38/49 · shell_args 111/124 · tool 377/433 |
| Context/output10 | admit 408/477 · bridge 48/60 · compact 1115/2015 · delivery 328/710 · history 306/339 · output 0/0 · persist 3427/4326 · prep 43/52 · prompt 3/4 · provider 1609/3333 · publish 383/488 · routing 18/24 · session 37/48 · shell_args 42/51 · tool 168/253 |
| Context/output100 | admit 442/545 · bridge 52/62 · compact 4023/4515 · delivery 400/686 · history 320/350 · output 38/113 · persist 4055/6221 · prep 42/52 · prompt 4/5 · provider 3252/4179 · publish 870/3291 · routing 18/24 · session 38/49 · shell_args 42/51 · tool 318/487 |
| Context/output1000 | admit 472/573 · bridge 57/70 · compact 4456/5462 · delivery 456/825 · history 320/394 · output 126/425 · persist 4329/6624 · prep 44/55 · prompt 4/11 · provider 3628/4590 · publish 1182/3166 · routing 19/23 · session 39/49 · shell_args 43/55 · tool 2843/5070 |

### Shell controls

| Workload | Phase p50/p95 µs |
| --- | --- |
| noop | output 11/16 · setup 52/92 · start 453/751 · wait 47341/60219 · wall 47989/61056 |
| slow | output 15/18 · setup 56/92 · start 723/1107 · wait 77798/85598 · wall 78629/86545 |

| Workload | Phase p50/p95 µs |
| --- | --- |
| noop | environment 8/37 · output 18/42 · parse 11/15 · route 0/1 · setup 59/129 · start 637/794 · summary 1/2 · wait 50644/59142 · wall 51392/60104 · workspace 18/34 |
| short | environment 7/25 · output 15/34 · parse 10/14 · route 0/1 · setup 48/73 · start 646/777 · summary 1/2 · wait 53351/63436 · wall 53950/64218 · workspace 15/20 |
| read | environment 8/30 · output 15/33 · parse 10/14 · route 0/1 · setup 50/78 · start 667/757 · summary 1/2 · wait 56876/66104 · wall 57395/66942 · workspace 16/19 |
| large | environment 8/12 · output 1091/2624 · parse 14/18 · route 0/1 · save 702/1312 · setup 48/152 · start 660/760 · summary 369/781 · wait 69121/78763 · wall 70707/81077 · workspace 10/13 |
| slow | environment 9/30 · output 17/40 · parse 11/18 · route 1/1 · setup 55/93 · start 752/901 · summary 1/2 · wait 79867/84879 · wall 80490/85634 · workspace 18/38 |
| bridge | environment 9/18 · output 10/16 · parse 9/13 · route 0/1 · setup 213/286 · shim 160/227 · start 652/767 · summary 1/2 · wait 53007/62275 · wall 53842/63148 · workspace 13/20 |

## Release checks and rollback

Three runs under the race detector covered the turn observer, Quick Chat
recall and budgeting, stored usage, concurrent sessions, ordered reads,
cancellation, realm boundaries, tool fragments, delegation and recovery.
The browser checks for usage, streaming, run control, transcript cursors
and attachments passed 38 cases. The earlier full browser run on S11
had three memory settings failures. Two passed in isolation. The proposal
merge status assertion also failed on the unmodified S10B baseline.
S12 changes only the test fixtures and evidence.



The request meter estimates tokens from serialized context bytes. The loopback provider cannot predict real
model compliance, cache effectiveness, inference latency or cost. The
history and short-chat regressions remain visible. Measure workload-specific
production behavior before treating the synthetic timings as a speed target.

To remove the S12 fixtures, use the unmodified S11 revision in a separate
checkout. To compare the original runtime, build the S01 revision in an
isolated checkout and use a new temporary home. For a product rollback,
stop the affected instance, preserve the current home and use the previous
compatible binary with its matching pre-upgrade backup. Check schema and
attachment compatibility before switching. Never use the benchmark's
temporary database as a replacement for user data. Verify replay, preserved
usage and one accepted send in a test copy before resuming normal work.
