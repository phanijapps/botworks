# zh/progress

The goal-run progress tracker (the operator's agentzero algorithm,
Go): scores each tool call to distinguish productive work from stuck
loops, drives nudges, and decides when to reset its scoring window.
The engine separately enforces model-call and tool limits.

## Responsibility

- `Tracker.Record(name, args, err)` — observe one tool call; the score
  updates immediately (diversity +1, success +1, exact-repeat fail -5,
  low-diversity failure windows -3/-8).
- `Tracker.Stuck()` — clearly looping (score ≤ -5 after 10+ calls).
- `Tracker.ShouldStop()` — kill ONLY when stuck + warned + sinking.
- `Tracker.ShouldExtend(max)` + `Extend()` — reset scoring state when
  the score is non-negative and not stuck; limits do not change.
- `Tracker.Nudge(turn, soft, hard)` — the advisory message for this
  step: stuck warning, turn budget wrap-up, failing-call with error
  text, planning nudge.

- `Round.Observe` records already executed results. `Loop.Finish` compares
  at most five round digests within a single exchange or agent run. A repeat
  prompts a correction. Four identical or alternating failures prompt a
  different approach. A fifth confirmed failure ends the run as incomplete.
  Successful reads only receive guidance. Other successes, partial evidence
  and steering break the cycle. Neither raw evidence nor arguments survive
  the round in the tracker.

## Boundaries

- Pure state + scoring: no I/O, no LLM calls, no imports beyond stdlib.
  The agent and Quick Chat adapters consume loop decisions.

## Key entrypoints

`New`, `Record`, `Tick`, `Stuck`, `ShouldStop`, `ShouldExtend`,
`Extend`, `Nudge`, `PlanningNudge`.
