# Delegation concurrency audit

- The ADK tool node is configured sequentially; its parallel mode preserves
  result array order but also runs ordinary and unknown tools concurrently.
  A scheduler must therefore preserve mixed-call ordering and limit only
  independent delegation groups rather than flipping the flag alone.
- Refused unknown tools receive no call ID from Eino's unknown-tool handler.
  Pending occurrences are now matched by both name and arguments under a
  mutex; identical calls remain interchangeable but consume distinct IDs.
- A run's progress tracker is shared by its tool calls. Recording results is
  mutex-protected; scoring and budget reads happen after the tool-round join.
- Ward hosting is session-scoped and mutex-protected, but its transition
  observer formerly read the most recently started child as the session's
  actor. Children cannot perform structural ward transitions, so the root
  now remains the attribution source. Child file writes and shell commands
  still require a shared side-effect gate before concurrency is enabled.
- Each child owns its execution, usage state and delegated-write receipt set.
  Session-feed writers are constructed per run; their last-committed-event
  slot is mutable, so tool calls in the same run also need serialization.
- Tool hooks wrap every actual or refused call. Parallel scheduling must stay
  outside that seam and must not bypass pre/post decisions, deny checks,
  cancellation, or approved-result views. SQLite event insertion order is
  authoritative; event IDs must pair each result with its original call.
- The source reader's attempt accounting and plan transitions are guarded by
  their own mutexes. Those locks do not by themselves isolate arbitrary MCP
  side effects or ward files.

Race fixtures: `TestPendingToolOccurrencesMatchArgumentsConcurrently` and
`TestConcurrentToolResults`, run with `go test -race`. This audit does not
enable parallel execution; the scheduler and its overlapping-child tests
are the next tasks.
