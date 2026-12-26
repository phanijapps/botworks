---
id: openspec.changes.optimize-agent-execution-and-context.baseline
title: S01 local turn baseline
type: note
area: openspec
status: active
summary: Matched Quick Chat and Agent Session latency, allocations, phase distributions and token counts for synthetic workloads.
tags: [openspec, chat]
updated: 2026-12-25
---
# S01 local turn baseline

## Reproduction

Run from the repository root with Go 1.27.5, cgo and the existing module dependencies installed.

```sh
(cd daemon && GOWORK=off go test ./boot -run '^TestTurnFixture$' -bench BenchmarkTurn -benchtime=30x -benchmem -cpu=1 -count=1)
(cd agent-jk && GOWORK=off go test ./wardtools -run '^TestTurnShellPhases$' -bench BenchmarkTurnShell -benchtime=30x -benchmem -cpu=1 -count=1)
```

The base revision was `5da36242a398b675ce4a1f151b99598cd8af1edb`. The first run used the uninstrumented tree and the initial fixture with `-run '^$' -bench BenchmarkTurnReference`. The paired run used the S01 working tree with the observer disabled and enabled. The streamed and forced-retry cases were added for the paired run. The initial run took place separately and establishes a reference, so compare the paired runs for observer overhead.

Linux amd64, Intel Xeon Gold 6140 at 2.30 GHz, one Go scheduler CPU, ordinary builds without the race detector. The JSON adapter used encoding/json on this Go version. Each workload has one warmup and 30 measured turns. The script has fixed inputs and no random seed. Each sub-benchmark starts with a fresh temporary database and loopback HTTP server. Sessions are fresh, the service and connection can warm up, and the provider has no cache. Session seeding and correctness checks are outside the timer. The mock returns 100 input and 10 output tokens per successful round, irrespective of request size. These counters verify aggregation and cannot estimate live inference cost.

## What the timers cover

Direct sends resolve the session, acquire the exchange lock, append the user row, read the history window and build the request. Streaming measures the first reasoning and content callbacks separately from completion. JSON fallback emits the established delivery callbacks without recording a first stream fragment.

Agent-backed sends start the engine, drain its events and replay stored rows. The agent's history read includes the execution replay before tail selection. The driver records each generation, including budget checkpoints and final calls. The shell facade resolves a capability, prepares the process, waits and handles output before the tool row and event. The separate Bash benchmark includes real process launch and wait. No live provider, ward vault, configured skill ranker or memory service is used here.

The observer is local and opt-in through `domain.WithTurnObserver`. The outer send or standalone goal owns one terminal report. Each turn gets a random opaque ID, with numeric execution, round and tool identifiers scoped to that turn. The first 256 phase observations are retained. Totals continue beyond that limit. A phase with no calls is unavailable. A usage field with no reports is unknown. Partial totals carry the number of reporting attempts. The generic adapter uses a bounded, transient response read for presence information. When that information is unavailable, only unambiguous nonzero counts are recorded.

Wall time is measured independently from overlapping phases. Phase percentiles use the per-turn sum for that phase. The first signals measure time from admission. Percentiles use nearest ranks 15 and 29 of 30. All latencies below are in microseconds. Byte and allocation figures are arithmetic means per turn. Request sizes use the existing context estimator's input, including tool definitions, and are distinct from network bytes or heap allocations.

## Workloads and outcomes

`plain` is synchronous Quick Chat. `stream` returns reasoning and two content fragments. `chat_retry` reaches six tools, refuses a stray call and retries once. `agent` is a no-tool Agent Session. `one`, `many` and `loop` make one, four and six sequential calls. The loop repeats the same command and evidence. `large` supplies 100 KiB before existing output bounds. The history fixtures seed 1,000 alternating rows. `slow` waits 20 ms in a controlled tool. `cancel` stops the run inside the tool and `failure` returns HTTP 400. The last two are interrupted and failed respectively. All other cases complete with the expected answer.

The correctness run checks the provider request for the question, historical facts and ordered tool evidence with observers both off and on. The timed runs check the terminal status, answer, row and call counts. No timing target is used for correctness.

## End-to-end latency

| Workload | Original p50/p95 | Disabled p50/p95 | Enabled p50/p95 | Median change |
| --- | ---: | ---: | ---: | ---: |
| plain | 1111/1177 | 1137/1206 | 1144/1735 | 0.6% |
| stream | — | 1119/1896 | 1142/1705 | 2.1% |
| chat_retry | — | 6629/8542 | 6530/8283 | -1.5% |
| agent | 1795/2676 | 1959/3139 | 1992/4578 | 1.7% |
| one | 3034/4242 | 3797/5748 | 3282/5535 | -13.6% |
| many | 6281/7833 | 7070/10286 | 6260/8118 | -11.5% |
| large | 4019/6561 | 4092/7273 | 4672/7780 | 14.2% |
| history | 9150/10518 | 9988/12190 | 10431/13581 | 4.4% |
| chat_history | 6560/11086 | 7777/8934 | 8082/8777 | 3.9% |
| loop | 8430/12003 | 9460/13184 | 7759/10233 | -18.0% |
| slow | 27973/30361 | 24515/27570 | 28911/30532 | 17.9% |
| cancel | 2100/3289 | 2322/3978 | 2006/3040 | -13.6% |
| failure | 1460/2341 | 1626/2266 | 1358/1995 | -16.5% |

## Work and allocations

All cache counters were unavailable. The failure returned no usage. The request estimate is cumulative across all attempted rounds.

| Workload | Rounds | Tools | Retries | Request B | Estimated tokens | Input/output | Disabled B/op | Enabled B/op | Disabled allocs | Enabled allocs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| plain | 1 | 0 | 0 | 36 | 44 | 100/10 | 31010 | 34283 | 520 | 535 |
| stream | 1 | 0 | 0 | 36 | 44 | 100/10 | 95602 | 100646 | 517 | 530 |
| chat_retry | 8 | 6 | 1 | 8131 | 2969 | 800/80 | 248194 | 258285 | 3249 | 3287 |
| agent | 1 | 0 | 0 | 1827 | 641 | 100/10 | 123773 | 129646 | 1163 | 1191 |
| one | 2 | 1 | 0 | 4230 | 1474 | 200/20 | 233047 | 244262 | 2142 | 2183 |
| many | 5 | 4 | 0 | 14495 | 4993 | 500/50 | 588686 | 612465 | 5218 | 5305 |
| large | 2 | 1 | 0 | 53409 | 17867 | 200/20 | 1417957 | 1427501 | 2183 | 2222 |
| history | 1 | 0 | 0 | 19227 | 6441 | 100/10 | 3618878 | 3625892 | 13470 | 13493 |
| chat_history | 1 | 0 | 0 | 8695 | 2931 | 100/10 | 1956075 | 1959324 | 10477 | 10487 |
| loop | 7 | 6 | 0 | 23884 | 8187 | 700/70 | 846578 | 873017 | 7469 | 7586 |
| slow | 2 | 1 | 0 | 4230 | 1474 | 200/20 | 232939 | 244267 | 2143 | 2183 |
| cancel | 1 | 1 | 0 | 1827 | 641 | 100/10 | 141597 | 152063 | 1395 | 1421 |
| failure | 1 | 0 | 0 | 1827 | 641 | — | 112559 | 118221 | 1001 | 1029 |

## Phase distributions

Each populated cell is p50/p95 in microseconds for 30 observed turns. A dash indicates an unavailable phase. Zero means the elapsed interval rounded down to less than one microsecond.

| Workload | admit | lock | history | prompt | compact | provider | persist | delivery |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| plain | 37/56 | 0/0 | 155/250 | 1/2 | — | 123/178 | 500/676 | 60/113 |
| stream | 37/49 | 0/0 | 147/175 | 1/2 | — | 127/166 | 494/558 | 57/92 |
| chat_retry | 37/49 | 0/0 | 150/183 | 4/10 | — | 1094/2364 | 3318/3707 | 58/74 |
| agent | 277/555 | — | 118/224 | 31/82 | 49/132 | 206/689 | 806/1799 | 267/814 |
| one | 273/345 | — | 113/161 | 58/90 | 104/170 | 423/1906 | 1461/1805 | 305/608 |
| many | 246/324 | — | 107/133 | 133/192 | 280/396 | 994/2887 | 2998/3594 | 297/475 |
| large | 274/324 | — | 110/139 | 54/73 | 161/210 | 764/1800 | 1601/3552 | 324/633 |
| history | 418/540 | — | 4058/6470 | 57/128 | 393/912 | 1149/3925 | 848/1068 | 252/379 |
| chat_history | 45/64 | 0/0 | 4534/5511 | 311/568 | — | 1569/2428 | 569/716 | 60/89 |
| loop | 229/291 | — | 100/121 | 163/220 | 379/466 | 1258/2998 | 3830/4069 | 283/552 |
| slow | 812/964 | — | 361/392 | 153/215 | 276/379 | 1093/2095 | 3839/4262 | 915/1014 |
| cancel | 232/279 | — | 104/115 | 24/40 | 40/55 | 177/587 | 890/966 | 254/283 |
| failure | 233/290 | — | 100/113 | 26/36 | 42/51 | 129/343 | 427/488 | 184/209 |

| Workload | reasoning | answer | tool | prep | output |
| --- | ---: | ---: | ---: | ---: | ---: |
| plain | — | — | — | — | — |
| stream | 777/918 | 780/921 | — | — | — |
| chat_retry | — | — | 11/16 | 2/5 | — |
| agent | — | — | — | — | — |
| one | — | — | 78/121 | 10/21 | 0/0 |
| many | — | — | 139/183 | 39/64 | 0/0 |
| large | — | — | 106/162 | 10/18 | 8/30 |
| history | — | — | — | — | — |
| chat_history | — | — | — | — | — |
| loop | — | — | 168/201 | 55/73 | 0/0 |
| slow | — | — | 20303/20453 | 10/32 | 0/0 |
| cancel | — | — | 66/86 | 8/18 | 0/0 |
| failure | — | — | — | — | — |

The loopback fixtures omit live recall, skill ranking and process launch. The engine uses completion-only generation. Only the streamed Quick Chat case produces first-fragment timings.

## Real Bash process

The product shell runs a login Bash in a temporary run directory. Wait includes shell initialization, command execution and pipe drain. The separate 30-run distributions use the same units.

| Command | Wall | Setup | Start | Wait | Output | B/op | Allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| true | 51045/61489 | 51/80 | 691/1144 | 50456/60206 | 13/21 | 40201 | 84 |
| sleep 0.02 | 77350/87728 | 54/122 | 738/980 | 76506/86680 | 15/18 | 40254 | 84 |

## Interpretation

The agent history fixture spent 4058/6470 µs in the history read compared with 118/224 µs for the no-tool agent. The long-history agent allocated 28 times as many bytes. The repeated-tool loop sent 13 times the request bytes of a single round. The large-output case exercised the existing clipping path.

The real shell spent most of its time in wait, including for the no-op. The controlled slow tool isolates the scripted wait from process costs. The paired run overlapped CLI conformance. Scheduling noise is visible in both directions, particularly for short calls. A negative median change is not evidence of an optimization. The paired medians estimate instrumentation overhead only. The 40–60% latency and 50–75% input reduction hypotheses remain untested until a matched optimized revision is available.
