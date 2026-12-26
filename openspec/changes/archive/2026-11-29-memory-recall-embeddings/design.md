# Design: memory-recall-embeddings

## Context

`cmd/zbotd/main.go:163–181` attaches the producer only when
`alaya.EmbedModelCacheWarm(alaya.EmbedModelDir(home))` — a non-empty
directory — and starts `embedWorker` on a 30 s ticker whose first tick
comes 30 s later, 32 records per tick (`embed.go:150–175`). The operator's
cache dir does not exist; the daemon logs "embedding producer off (cold
cache — run `task setup:alaya`)" every start. `System.Close`
(`store.go:155`) closes `embedStop` and closes the driver without waiting;
the tick reads `w.sys.store` unlocked (`embed.go:154,173`); recall reads
`s.embedder`/`s.reranker` unlocked (`recallpipe.go:74,140,231`). The
harness (`alaya/internal/recalleval`) seeds 14 records, 7 queries, embeds
with `deterministicEmbedder` (a character-histogram vector), and
`TestGoldenFloorsAreVectorInsensitive` pins that a garbage embedder still
passes. `/healthz` is `{service, status, version}` (contract, closed
object). `RuntimeInfoCard.svelte` is a hardcoded placeholder waiting for
"a daemon endpoint". `task verify` does not run the recall harness.

## Goals

- On the operator's machine, and on any machine after one explicit command,
  the vector lane runs, the backfill finishes, and the truth is visible in
  health, the CLI and the web.
- The harness fails when the vector lane is off or broken — in real-model
  mode on a warm machine; loudly skipped, never silently passed, elsewhere.
- No race at shutdown.

## Non-Goals

The reranker (fastembed-go v1.0.0 has none; the Rust bindings or a
~2 GB cross-encoder are not worth it here — D-MR2); a multilingual model
(`multilingual-e5-large` is 1024-dim = a new database dimension — D-MR1
stays); the TUI; entity embeddings; ontology and distillation (slices 2–3).

## Decisions (taken as recommended — operator: "go with memory_recall plan", 2026-11-30)

- **D-MR1 The model stays `BAAI/bge-small-en-v1.5`** (384-dim, English;
  the product truth, the database's dimension). A multilingual switch is a
  later change with a reindex.
- **D-MR2 The reranker stays off.**
- **D-MR3 Setup is explicit, never automatic.** The daemon never
  downloads — not once, not on first run. The setup lives in the daemon
  binary — `zbotd --setup [--home]` (G1 P0: `cmd/zbot` may not import
  alaya/config under rule 5.5b, and the CLI is contract-only by spec): it
  resolves the home and loads the config exactly as the daemon's `run`
  does, fetches two artifacts ONCE under the home, smoke-embeds, prints
  paths and sizes, exits 1 with the cause on failure. `zbot daemon setup`
  spawns it as an attached child with `daemon start`'s spec (`--home`,
  `ZBOT_HOME`, `GO_TOKENIZER`) and returns its status; `task setup:alaya`
  runs `go run ./cmd/zbotd --setup`. **The sources are what this network
  actually serves** (G1 P1, found live): fastembed-go's own downloader
  points at a bucket that no longer serves the models (fastembed-go
  issue #14), `github.com/microsoft/onnxruntime` is unreachable, and the
  PyPI/conda packages link the runtime statically into Python — so the
  runtime comes from Microsoft's official **NuGet** package
  `Microsoft.ML.OnnxRuntime/1.16.1` (≈112 MB, every platform inside;
  SHA-256 pinned, the extracted linux-x64 library pinned too) and the
  model from **Hugging Face** `BAAI/bge-small-en-v1.5` (its raw ONNX
  export saved as fastembed's `model_optimized.onnx` plus the four
  tokenizer/config files, each SHA-256 pinned).
- **D-E1 The state rides health.** `Health.memory` is an optional object
  (`embeddings: {producer: "on"|"off", reason, model, pending}`) so an
  older daemon still validates; `reason` is a CLOSED enum (`''`,
  `cold_cache`, `init_failed`, `no_model`) — clients branch on the code
  and phrase the human hint themselves (G1 P1); the server takes the
  provider through a setter (`SetMemoryStatus`, the file's convention;
  nil → omitted, as in most tests); the pending count is memoized for
  5 s in the composition root (time-based expiry, the last value after
  an error). `zbot daemon status` appends `memory embeddings <on (model)
  · N pending | off — <code>; <hint>>`; Settings → Advanced gets a NEW
  card ("Semantic recall") rather than swapping an enumerated preview
  row (G1 P2); the TUI gets it in a later slice. The contract's minor
  version bumps (0.2.0 → 0.3.0).
- **D-E3 A complete cache — the files the library OPENS.** fastembed-go
  builds its session from `model_optimized.onnx` and the tokenizer from
  `tokenizer.json`, `config.json`, `tokenizer_config.json`,
  `special_tokens_map.json` (G1 P0: `model.onnx` is a file it never
  opens). `EmbedModelCacheWarm` requires all five, non-empty. `FetchModel`
  downloads into a staging directory inside the cache, verifies each
  digest, smoke-embeds through the staged copy, and only then moves the
  artifact into place — so "directory present" implies "complete and
  working", the invariant fastembed assumes. The daemon's own gate adds a
  smoke embedding after construction: a corrupt artifact is
  `init_failed`, never a false `on`.
- **D-E4 The backfill drains.** `StartEmbedWorker` runs the first tick at
  once; a tick that returned a full batch is followed by the next tick
  immediately (a bounded drain: at most 64 consecutive ticks, then the
  cadence), and the 30 s cadence resumes. Batch size stays 32 per tick
  (one ONNX call per tick; fastembed's internal batch is 16). A batch the
  model rejects falls back to one-by-one embedding and the drain
  CONTINUES past it (a short return ended the drain on every poison batch
  — G2 P2-1); a record that fails 3 times is skipped until the next start
  (no session per tick forever). `pending` is a count query
  (`MATCH (m:Memory) WHERE m.embedding IS NULL`), cached for health at
  most 5 s. Queries are embedded through `Embed` with the BGE instruction
  alone — not `QueryEmbed`, which prepends "query: " on top of it (G2
  P2-13; the floors are identical either way).
- **D-E5 The shutdown handshake.** `Close` nils the store and sets
  `closed` first (a new tick stops at its snapshot), then stops the
  worker and WAITS for the batch in flight while the driver is still
  open (its last write succeeds), then closes the driver; `SetEmbedder`/
  `SetReranker` write under `s.mu`, recall reads under it. The
  embedder's MODEL is deliberately NOT closed at shutdown (G1 P1): a
  recall's `EmbedQuery` may be in flight on another goroutine and the
  runtime's `DestroyEnvironment` unloads the shared library under live
  sessions — process exit reclaims it; only a single-threaded owner (the
  setup step, the harness) closes an embedder. A `-race` test closes
  the system mid-tick. A batch the model rejects is embedded one by one
  so a poison record never stalls the drain (G1 P2).
- **D-E6 The harness tells the truth.** (a) Real mode is OPT-IN BY THE
  TASK, never by cache presence (G1 P1: the plain `go test ./...` is the
  budget gate and an ONNX session is built per call): `ALAYA_RECALL_REAL=1`
  (`task test:alaya:recall:real`) runs the real model under the home and
  ENFORCES the vector floors, failing when the cache or the runtime is
  missing; `task test:alaya:recall` and the plain run stay on the fake
  and report the vector cases as not evaluated. (b) `vector_cases` are
  paraphrases with NO Porter-stem overlap with their expected records
  (calibrated against the real model: six queries, floor 0.5 each, the
  real model scores nDCG@10 0.938). (c) ONE real embedder per test
  process (`sync.Once`), never closed, and real-mode tests are not
  parallel with each other (the runtime's environment is a process-wide
  global). (d) The F-30 characterization becomes a negative proof:
  `TestVectorFixturesDiscriminate` — a garbage embedder FAILS the vector
  floors when enforced; the fake reports them as not evaluated.
- **D-E8 Two lane defects the real model exposed, fixed at the source.**
  (1) LadybugDB's `QUERY_VECTOR_INDEX` returns rows in INSERTION order
  with correct distances and the driver assumed sorted output — the
  vector lane had ranked by insertion since it was built (F-30's real
  cause); `VectorSearch` orders by distance and sorts again. (2) MMR
  replaced the fused relevance with the raw cosine to a second query
  embedding, on a different scale (cosines ~0.6 vs fused ~0.03), so with
  real vectors the diversity term swamped relevance and the fused best
  was not first; MMR now uses the fused score normalized to the
  candidates' best as relevance and the embeddings for diversity only.
  Also `FLOAT[E]` columns read back as float32 and `asFloat` returned 0
  for them — MMR had been running on all-zero vectors. The core floors
  were calibrated against that broken lane: "deploy steps" 0.7 → 0.5
  (the real model ranks it first); the fake-mode pin 0.82 → 0.80; the
  real model's core nDCG@10 is 0.877 (was 0.829).
- **D-E7 Nothing changes for the agent.** No tool, prompt or event changes;
  the producer is a background indexer, not a tool call: it writes
  embeddings through the trusted seam (`SetEmbeddings`), never through
  Dispatch, so it emits no `AlayaToolInvoked`-class event (rule 4 covers
  agent steps, tool calls, hooks and compactions; a per-batch event would
  be noise) — its observable surface is health's `memory.embeddings`,
  the start-up log line and the drain's `pending` count.

## Risks

- The real-mode harness runs only where `zbot daemon setup` has run; the
  strict task fails closed elsewhere. The plain `go test ./...` (the
  budget gate) never loads the model (opt-in by env).
- The runtime package is ≈112 MB (every platform's binary) — the price
  of an official, digest-pinned source this network can reach; the
  macOS library digests are not recorded yet (the package digest covers
  them).
- The first drain embeds the whole store (1,049 records ≈ 33 ticks; ONNX
  on CPU ≈ tens of ms per passage → seconds to a minute); recall during
  the drain works (records gain embeddings incrementally).
- fastembed-go's tokenizer (`sugarme/tokenizer`) creates its cache dir at
  package init — the known `tokenizer.cache-location` gap, unchanged.
- Health's `pending` count runs a Cypher count at most every 5 s.

## Migration

None for data. For the operator: after this lands, `zbot daemon setup`
once (≈130 MB), restart the daemon, watch health flip to `on` and
`pending` fall to 0.
