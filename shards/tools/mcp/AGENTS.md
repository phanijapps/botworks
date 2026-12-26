# mcp

The MCP sub-provider of the tools shard: configured MCP servers kept
connected so their tools run live — stdio commands, and since 41 URL
servers over the streamable HTTP transport (`transportFor` picks a
server's dial: its command when it declares one, else its URL — the dial
the settings probe makes). A URL may carry a credential in its query
(Tavily's key does): `scrubEndpoint` keeps the query out of every error
text before it reaches a log line or a tool result, and the server's
identity (`specGeneration`) hashes the endpoint WITHOUT the query — a
rotated key is the same server, a changed host or path is a new one. The
SSE transport is not dialled (the import maps it to the streamable HTTP
URL); HTTP headers on a manifest are not supported. A URL server's dial
is bounded with one owner (`urlClientMu`): dial and handshake by the
start's deadline, the first byte by a call's; it opens no standalone
stream and registers no list-changed handler (server-initiated notices
are not relied on — the next call is the probe). `export_test.go` holds
the test seams.

**Owns child processes.** Each stdio server is a child the MCP SDK
spawned; a URL server is a network session. `Executor.Close` terminates
every session — and every child — and is the piece's undo. The executor's `BaseCtx` is the piece's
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
