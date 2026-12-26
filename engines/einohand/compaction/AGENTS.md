# einohand/compaction

Engine-side bridge over `shards/engine/compaction`: measures Eino messages +
tool schemas, plans request-only tool-result clearing, and runs the input guard.

## Responsibility
- `RequestBytes`: measures serialized Eino messages + tool definitions.
- `Clear`: maps Eino messages to `compaction.Message` and applies a
  `compaction.Cleaner`, mutating only the live slice and returning stats.
- `Check`: consults a `compaction.ContextPolicy` before sending to the model.
- `ResolvePolicy`: delegates per-agent compaction mode resolution to
  `shards/engine/compaction.ResolveMode`.

## Boundaries
Imports Eino schema (`github.com/cloudwego/eino/schema`), `zbot/zh/domain`,
and `zbot/shard/engine/compaction` only.
