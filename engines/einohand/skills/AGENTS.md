# einohand/skills

FreeHand skill discovery tools (`karta skill list` and `karta skill search`)
executed on einohand's inner capability seam.

## Responsibility
- `NewListTool`: lists session skill rows (name, description, path).
- `NewSearchTool`: ranks session skill rows with `registry.Search` (BM25 over
  name, description, and semantic fields) and returns the top eight.
- `NewLoadTool` (`load.go`): `skill_load` — a skill's instructions, whole,
  under a header. Admitted as the listings admit (no person-only, no
  shadowed, a clash's winner only); read only under the root the caller
  supplies for its source, links resolved, a regular file, verified against
  the row's hash; whole or refused at 48 KiB; at most three loads and 128 KiB
  an exchange; refused when it would not fit the headroom on the context
  (`WithHeadroom`). The plan: `docs/architecture/design/skills-decision-model-s1.md`.
- `Propose` (`propose.go`): tier one, a lexical proposer — the skills a
  message may need, offered in the turn, never loaded. `ProposeRanked`
  (`rank.go`): tier two — a `Ranker` judges tier one's best eight, and only
  its scores above 0.4 are offered; with no ranker, or one that fails or is
  too slow, tier one's own order stands. `Systemone` is the one ranker, over
  Ollama's `/v1/systemone`; its base URL must be loopback, because it reads
  people's messages. The plan: `docs/architecture/design/skills-decision-model-ux.md`.

## Boundaries
Imports `zbot/zh/domain`, the registry and `bashtool` (the refusal codes) — never the engine's driver.
