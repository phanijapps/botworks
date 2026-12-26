# einohand/agents

Declarative agent definitions, `$<agent>` command parsing/resolution, and
`karta agent list|show` plugin discovery verbs.

## Responsibility
- `ParseCommand`: parses a leading `$<agent> <prompt>` command without
  misparsing dollar amounts (`$100`).
- `Resolve`: resolves an agent definition from the live registry snapshot or
  returns an actionable error listing available agents.
- `NewListTool` / `NewShowTool`: exposes `karta agent list` and
  `karta agent show NAME` on einohand's inner capability seam.

## Boundaries
Imports `zbot/zh/domain`, `zbot/shard/engine/registry`, and stdlib only.
