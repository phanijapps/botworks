# daemon/mcpprobe

The MCP **probe**: "test this MCP server config" — spawns the server over
its declared transports with a bounded deadline and reports a typed
`domain.ProbeResult` (connect / protocol / call failures, the tools it
offers). Its only caller is the server's MCP config handlers, which is
why it lives here and not in `shards/tools` (03 put the MCP *provider*
path — servers kept connected as tools — in `shards/tools/mcp`; the
donor's separate `mcp-bridge` shard was that split's artifact and is
retired). Implements `domain.Prober` over the Go MCP SDK.
