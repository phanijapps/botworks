# shards/tools

The tools shard: the built-in tools and MCP tools composed into one
`domain.Provider` and published on the `"tools"` slot. The first real
shard and the proof the plate works — it imports `zbot/zh` and itself,
nothing else, and a consumer obtains the tools through the slot without
importing this package.

- `core/` — the built-in tool provider (`clock.now`, `echo`) and
  `HasStableBuiltin`. Copied by reference from the donor's `tools/core`.
- `mcp/` — the MCP sub-provider: stdio servers kept connected, child
  processes owned and killed at Off. Needs a `"registry"` slot for the
  manifests. Copied from the donor's `mcpclient` (provider path only).
- `piece.go` — the Piece: composes builtins + the MCP sub-provider via
  `domain.Multi`, publishes on `"tools"`. The binding is a scope effect;
  the undo is the executor's `Close` (every MCP child stopped — the
  constitution's "killed at Off"). Two optional seams for composers (07):
  `ExecutorSlot` publishes the live executor beside the plane (admission,
  the chat plane's MCP-only set), and `Specs func()` is a LIVE roster
  source read on every refresh — a map captured at mount froze the
  roster; the registry's subscribe hook calls `Refresh`, so Settings
  changes start/stop/restart servers.

**Not here, on purpose:** `Retrieval`/`SourceIndex` (the engine's fetch
machinery — 05 copies them where their callers are); `wardtools` (a
product concern — agent-jk); anything skill-related (skills reach the
model through the engine: prompt injection and the `karta_skill` tool —
see the proposal's dated correction); the MCP probe path (the server's).

`core/boundary_test.go` enforces rule 6.2 on the full closure.

**Capabilities (15):** the piece publishes two into the registry at On —
`core.Capabilities()` (the builtins, described) and the live MCP roster
(the executor itself as the provider, so its `Tools()` answers for what it
holds now). A plane reads them; the composition root names none of them.
