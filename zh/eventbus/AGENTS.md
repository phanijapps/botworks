# eventbus

The harness's publish/subscribe bus (constitution rule 4: every step,
delegation, tool call, hook decision and compaction emits here so it
persists to the Timeline Tree and streams to every client). Stdlib only —
`purity_test.go` enforces it.

Entered zh with the memory shard (04): alaya emits `AlayaToolInvoked`
through it. The engine adapter holds the bus and publishes every
Timeline event on it; nothing in zh imports an engine.
