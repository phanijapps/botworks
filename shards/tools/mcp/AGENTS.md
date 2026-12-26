# mcp

The MCP sub-provider of the tools shard: configured stdio MCP servers
kept connected so their tools run live.

**Owns child processes.** Each managed server is a child the MCP SDK
spawned. `Executor.Close` terminates every session — and every child —
and is the piece's undo. The executor's `BaseCtx` is the piece's
lifetime ctx (the plate cancels it at unload), which replaced the
daemon's `context.WithoutCancel`.

**Copied by reference** from the donor's `mcpclient` (1,662 LOC): the
executor, its close, spec resolution and live-identity admission — the
provider path. **Not copied**: the probe path (`Prober`, `GoSDKProber`,
the HTTP transport probe) — that is the server's concern and lands with
the harness's server proposal. `WithCapabilities` was narrowed from
`registry.Snapshot` to `map[string]domain.MCPSpec`, so this package
imports `zbot/zh/domain` and never a registry.

Imports: `zbot/zh/{compose,domain}`, the MCP SDK, stdlib. The shard's
`boundary_test.go` covers the closure.
