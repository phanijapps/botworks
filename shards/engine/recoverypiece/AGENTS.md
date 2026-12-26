# recoverypiece

Research-run recovery as a compose piece — the synthesis service, the
independent evidence reviewer and the guards that let a stalled or failed
research run be completed truthfully.

A CONSUMER piece like intentpiece: Needs the engine, memory and registry
slots, reads them through the committed view, hands them to the root's
Configure recipe. **Unlike the pieces before it, it has a real Off**: the
synthesis service runs worker goroutines, and the piece's undo is
`Service.Shutdown` — cancel in-flight recoveries, wait for the workers,
bounded by a 5s grace, with a `Log` seam for a worker that did not drain.

- **On**: read live providers → Configure (the root's recipe) → publish the
  `*synthesis.Service` on the `"recovery"` slot. A failed Configure or
  publish runs Shutdown, so a failed On leaves no goroutine behind.
- **Off**: the scope withdraws the binding; Shutdown drains.

**The recipe applies the engine's recovery-facing setters** — history
admission, evidence reviewer, local-model fallback, restricted admission.
Three of those are the engine's post-publication setters the engine's
piece (`engines/eino/piece`)
review flagged; applying them inside a piece that `Needs` the engine is
exactly the ordered wiring that forward condition asked for.

The piece deliberately does NOT take the HTTP server: the root wires
`server.SetSynthesisService` etc. AFTER mount, so the piece never reaches
into the transport layer.

`Deps[D]` is generic: the recipe receives the root's own typed struct.

Tests: sleeps until every need is live; **after unmount the service reports
`Closing()`** (Shutdown ran); failed Configure publishes nothing; re-forms
against a replaced provider with a fresh service.
