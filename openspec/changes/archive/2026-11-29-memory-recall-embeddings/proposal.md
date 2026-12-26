# Proposal: memory-recall-embeddings

## Why

The product truth promises "Local fastembed BGE embeddings (bge-small-en-v1.5,
384-dim)" and the whole vector lane exists — the producer (`alaya/embed.go`),
the native vector index, the recall pipeline's vector lane and MMR — but on
the operator's machine it has never run: the model cache under the home is
cold, the daemon attaches the producer only when that cache exists, and it
logs the fact once at start where nobody reads it. Every recall consumer
(goal analysis, the research path, the semantic resource index,
`memory_recall`, `knowledge_about`) runs on BM25 + the graph lane alone,
and the golden harness cannot tell: its fixtures are BM25-dominated
(known limit F-30) and it embeds with a deterministic fake, so "embeddings
broken" and "embeddings on" score the same. Operator, 2026-11-30: "go with
memory_recall plan" — slice 1 of three.

## What Changes

- **`zbot daemon setup`** — the explicit, user-run setup step: it runs
  `zbotd --setup`, which fetches TWO artifacts once under the home — the
  ONNX Runtime library (Microsoft's NuGet package, digest-pinned) and the
  embedding model (Hugging Face `BAAI/bge-small-en-v1.5`, a digest per
  file) — smoke-embeds, and prints paths and sizes (setup time, as the
  spec requires; the daemon still never downloads at runtime). `task
  setup:alaya` runs the same. fastembed-go's own downloader is bypassed:
  its bucket no longer serves the models.
- **The state becomes visible** (CONTRACT_CHANGE=1, additive; 0.2.0 →
  0.3.0): `/healthz` carries `memory.embeddings` — `producer` on|off, a
  closed `reason` code (`cold_cache` | `init_failed` | `no_model`), the
  `model`, the `pending` count. `zbot daemon status` prints it; Settings →
  Advanced gets a "Semantic recall" card with the command to run when off.
- **A complete cache, not a non-empty directory**: the warm check verifies
  the five files fastembed actually opens; the fetch stages, verifies every
  digest, smoke-embeds, then moves into place; a partial download is cold
  — the producer stays off and health says so.
- **The backfill drains**: at start the worker ticks at once and keeps
  ticking while a tick found a full batch, then settles to its cadence; a
  batch the model rejects is embedded one by one (no poison pill).
- **The shutdown handshake**: `Close` stops the worker and waits for the
  batch in flight before closing the driver; the embedder and reranker are
  read under the system lock; the model itself is never closed at
  shutdown (a recall may be mid-embedding).
- **The harness tells the truth**: an opt-in real mode
  (`task test:alaya:recall:real`) runs the REAL model and enforces
  vector-discriminating fixtures (paraphrases with no stem overlap),
  failing closed when the cache is cold; the plain run stays on the fake
  (budget-safe); the F-30 characterization becomes a negative proof.
- **Two lane defects the real model exposed, fixed**: the vector index
  returned rows in insertion order (the lane had never ranked — F-30's
  real cause), and MMR swamped the fused relevance with a raw cosine.
  With the fixes the real model scores the paraphrases nDCG@10 0.938 and
  the core cases 0.877 (was 0.829).

## Capabilities

- `alaya-recall` — the producer's setup, cache check, backfill and
  shutdown; the harness's real mode and vector floors.
- `api-contract` — health carries the memory producer state.
- `cli` — `zbot daemon setup`; `daemon status` reports the state.
- `settings-shell` — Advanced shows the state.

## Impact

- Code: `backend/alaya/{embed.go,store.go}`, `backend/alaya/internal/recalleval`,
  `backend/internal/server` (health), `backend/cmd/zbot` (setup, status),
  `backend/cmd/zbotd` (wiring, the health provider), the generated clients,
  `frontend/src/features/settings/advanced/RuntimeInfoCard.svelte`.
- Contract: `contracts/openapi.yaml` (`Health.memory`, optional) + codegen.
- The operator's machine: `zbot daemon setup` downloaded ≈16 MB of
  runtime and ≈127 MB of model under `~/.zbot/data/cache/`; the daemon
  then embedded its 110 active records in about ten seconds.
- Not in this slice: the reranker (D-MR2 — fastembed-go v1.0.0 has none),
  the TUI (no health call yet), the model (D-MR1 — stays bge-small-en-v1.5).
