# Baseline

## Observed local run

The selected research session's persisted execution records were read locally,
without copying prompts, source content, paths, or identifiers here. The root
execution lasted about 103 minutes 29 seconds and reported 817,239 input and
46,626 output tokens. The three research children lasted approximately 27:16,
27:47, and 37:11, respectively. Each began immediately after the previous child
finished. Their reported usage was 1,660,124/51,130, 3,292,672/83,688 and
3,055,284/165,574 input/output tokens. An additional short child lasted 7.8
seconds. These are per-execution provider-reported values, not an estimate of
cost; root and child totals should not be combined without checking provider
accounting. The first useful evidence time and evidence coverage cannot be
reliably established from these aggregate records and remain unknown.

## Offline fixtures

Run from `backend/`:

```
go test -race ./internal/engine/eino -run '^TestGoalExecutionBaseline' -v
```

The three-child fixture uses fake model calls and reports wall time, time to
first completed child, per-child model-call intervals and completed child
usage. It does not call an external provider. On the initial race-enabled run,
three 25 ms model delays ran sequentially; total wall time was about 162 ms,
and the first child completed after about 66 ms. A separate fake-source fixture
simulates two slow source calls, one available and one unavailable; it reports
one of two sources covered. These timing values include machine and race
instrumentation overhead and are not production performance targets. A child
completion is a progress proxy, not necessarily useful or verified evidence.

## Parallel fixture

`go test -race ./internal/engine/eino -run '^TestParallelMakespanAgainstSerialBaseline$' -v`
ran three fake 200 ms child model calls with the same input in serial and
parallel configurations. One local run measured 701 ms serial and 277 ms
parallel (39.6% of serial). The fixture asserts three distinct call IDs,
three approved synthetic handoffs and unchanged completed-call token counts;
it does not establish a production speedup or factual correctness.

Set `delegation.max_parallel_children: 1` in `config.yaml` and restart the
daemon to use sequential sibling delegation. The default is 3, capped at
16; the limit applies per parent. Unknown or potentially mutating child tools
are serialized across the goal, and conflicting ward writes are refused.

## Context composition

The offline `TestContextContributionsMeasureProtectedBatchAndSchemas`
fixture measured an estimated 1,406 tokens total, 255 for fixed instructions
and schemas, and 728 for the protected prefix and latest tool batch plus
schemas. These use the guard's serialized-request heuristic, not a provider
tokenizer. The subsets overlap and must not be summed. The start-of-call
timeline now records these two subset estimates alongside the existing total
and enforced limit. The protected-batch and irreducible-schema regressions
passed with the race detector; each tool remains a single invocation.

## Re-measurement during implementation

The race-enabled offline fixtures on this machine measured serial 713.6 ms and
parallel 278.5 ms (39.0% of serial). Three child model calls retained distinct
attribution and reported 300 input / 30 output tokens in total in both modes.
The 25 ms serial fixture measured 184.0 ms wall time and 71.6 ms to first child
completion, with three child provider calls. The unavailable-source fixture
made two source attempts in 113.3 ms and retained one of two available sources.
Child completion is only a progress proxy; fixture measurements do not prove
factual evidence quality or predict real-provider latency. The original local
session did not expose comparable first-result or source-coverage metrics, so
those fields cannot be compared retrospectively.

A subsequent paired measurement on the same fixture recorded 728.1 ms serial
with first child at 261.3 ms, and 277.5 ms parallel with first child at 243.3
ms. Each run made three child model calls, reported 300 input / 30 output
child tokens, and retained 3/3 synthetic handoffs. This first-child measure is
not a verified-evidence metric. The separate unavailable-source fixture retains
1/2 sources; the missing source is not counted as evidence.

The user-visible first result remains a proxy in the fixture: the test records
first completed child handoff, not the moment an independent fact was verified.

The fixture delay was later reduced from 200 ms to 120 ms to keep the full
suite within its runtime budget. With matching inputs in both modes, a fresh
race-enabled run measured 482.8 ms serial (first child 179.2 ms) and 210.1 ms
parallel (first child 174.3 ms), a ratio of 43.5%, with unchanged three calls,
300/30 child tokens, and 3/3 synthetic handoffs.
