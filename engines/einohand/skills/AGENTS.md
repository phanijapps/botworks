# einohand/skills

FreeHand skill discovery tools (`karta skill list` and `karta skill search`)
executed on einohand's inner capability seam.

## Responsibility
- `NewListTool`: lists session skill rows (name, description, path).
- `NewSearchTool`: ranks session skill rows with `registry.Search` (BM25 over
  name, description, and semantic fields) and returns the top eight.

## Boundaries
Imports `zbot/zh/domain` and `zbot/shard/engine/registry` only.
