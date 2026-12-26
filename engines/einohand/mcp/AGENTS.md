# einohand/mcp

MCP server/tool discovery and call resolution (`karta mcp list`, `karta mcp tools`,
`karta mcp describe`, `karta mcp call`) over the live run inventory.

## Responsibility
- Pure discovery formatting over `[]domain.Tool` (`mcp_<server>_<tool>` naming).
- Resolving `karta mcp call SERVER TOOL --json {…}` to its inner tool name.
- Filtering an inventory by an agent's optional `mcps:` allowlist.

## Boundaries
Imports `zbot/zh/domain` and stdlib only.
