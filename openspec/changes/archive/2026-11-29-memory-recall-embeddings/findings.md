# Findings — memory-recall-embeddings

## The environment, found live (the first `zbot daemon setup` run)

- **fastembed-go v1.0.0's downloader is dead**: it fetches from
  `storage.googleapis.com/qdrant-fastembed/…`, which answers 403
  (fastembed-go issue #14, "no longer accessible", Apr 2025). The model
  artifact has to be fetched by the setup itself.
- **`github.com/microsoft/onnxruntime` is unreachable from this network**
  (404 for the repo, its releases and codeload; other GitHub repos
  answer). The PyPI wheels and the conda-forge packages of
  `onnxruntime` 1.16.1/1.19/1.20 link the runtime statically into the
  Python module — no shared library with the C API. Microsoft's official
  **NuGet** package `Microsoft.ML.OnnxRuntime/1.16.1` carries
  `runtimes/linux-x64/native/libonnxruntime.so` (16 MB, `OrtGetApiBase`
  exported) — the source, pinned by SHA-256 (the package ≈112 MB: every
  platform inside; the extracted library pinned too).
- **The model**: Hugging Face `BAAI/bge-small-en-v1.5` is public (the
  `Qdrant/*` repos answer 401); its raw ONNX export (`onnx/model.onnx`)
  is what fastembed-go loads under the name `model_optimized.onnx`
  (output `last_hidden_state`, 384-dim; fastembed-go pools the token-0
  hidden state — CLS pooling, which IS this model's own
  sentence-transformers pooling, so the model is used as designed). Each
  of the five files pinned by SHA-256.
- **Proven end to end on the operator's machine**: `zbotd --setup` ran in
  43 s; the daemon then reported `producer: on`, drained 110 active
  records in ≈10 s; the real-mode harness scores the six paraphrase
  fixtures nDCG@10 0.938 / MRR 0.917 and the core cases 0.877.

## Three defects the real model exposed (fixed at the source)

| # | Defect | Evidence | Fix |
|---|---|---|---|
| 1 | **The vector lane ranked by insertion.** LadybugDB's `QUERY_VECTOR_INDEX` returns rows in INSERTION order with correct distances; the driver assumed sorted output and took the row position as the rank | A probe with three axis vectors: every query returned `[a b c]`; the harness's top-4 was identical for every query | `ORDER BY distance` + a stable sort by score (`VectorSearch`); `vector_index_test.go` on the real driver. **This was F-30's real cause** — the lane ran but never ranked, since it was built |
| 2 | **MMR swamped the fused relevance.** It replaced the pipeline's fused score with the raw cosine to a second query embedding, on a different scale (cosines ~0.6 vs fused ~0.03), so the diversity term decided the page | "package manager": pnpm fused 0.047 but ranked second behind a 0.024 record | MMR's relevance is the fused score normalized to the candidates' best; embeddings feed the diversity term only (one ONNX call fewer per recall) |
| 3 | **`EmbeddingsFor` read back zeros.** `FLOAT[E]` columns come back as float32 and `asFloat` knew only float64/int64 | A stored `[1 0 0 …]` read as all zeros — MMR had run on zero vectors since it was built | `asFloat` converts float32 |
| — | The core floors were calibrated against that broken lane | "deploy steps" 0.7 → 0.5 (the real model ranks it first); the fake-mode pin 0.82 → 0.80 | recorded in the fixtures and the test |

## G1 — adversarial review of the plan (zbot-reviewer, read-only, 2026-11-30)

2 P0 / 5 P1 / 8 P2 — all fixed; the P0s reshaped the slice.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P0 | D-E3 checked `model.onnx`, a file fastembed never opens (`model_optimized.onnx` + four tokenizer/config files) | **Fixed**: the five files, non-empty; a fetch that stages, verifies digests, smoke-embeds, then moves into place |
| 2 | P0 | `zbot daemon setup` cannot be built in `cmd/zbot` (rule 5.5b bans the imports; the CLI is contract-only; the tokenizer's package init would write `~/.cache` on every `zbot` run) | **Fixed**: `zbotd --setup` does the work; the CLI spawns it with `daemon start`'s spec and returns its status; `task setup:alaya` runs it directly; `tools/embed-setup` deleted |
| 3 | P1 | Real mode keyed on cache presence would put an ONNX session into every plain `go test ./...` (the 32 s budget) | **Fixed**: opt-in by the task (`ALAYA_RECALL_REAL=1`); plain runs stay on the fake and say so |
| 4 | P1 | Two parallel real-mode tests race the process-wide ONNX environment; `Close()` can crash under live sessions | **Fixed**: one real embedder per process (`sync.Once`), never closed; the tests stay parallel — the once-built instance opens a session per call, so concurrent use is safe |
| 5 | P1 | Nothing provisions or checks the ONNX runtime library | **Fixed** (and found live): `ort.go` — the NuGet source, two pinned digests, `UseORTLibrary` before any embedder, `ORTInstalled` in the daemon's gate with `init_failed` naming setup |
| 6 | P1 | `reason` was free text in the plan, a closed enum in the contract | **Fixed** in D-E1 and both deltas |
| 7 | P1 | `embedder.Close()` ownership unspecified; `DestroyEnvironment` under a live session is a use-after-free | **Fixed**: the daemon never closes the model; the setup step and the harness (single-threaded) may; D-E5 says so |
| 8 | P2 | `pending` cache location/invalidation | the composition root's closure, 5 s expiry, the last value after an error |
| 9 | P2 | Drain bound unit; "one ONNX call per tick" | ticks (64 × 32); the claim holds — one `EmbedPassages` per tick |
| 10 | P2 | A poison record stalls the drain (all-or-nothing batches, oldest-first) | one-by-one fallback (`TestPoisonRecordDoesNotStallTheDrain`) |
| 11 | P2 | Worker starts before the server listens | accepted (its own goroutine; the drain is seconds) |
| 12 | P2 | The brief's vector examples had Porter-stem overlap | six fixtures calibrated against the real model with no stem overlap |
| 13 | P2 | The test process reads the operator's real cache | only in the opt-in mode; the strict mode resolves the home like the daemon (`ZBOT_HOME` honored) |
| 14 | P2 | There is no generated TS runtime client (types only) | the hand-written typed `getHealth()` in `client.ts`, the repo's pattern |
| 15 | P2 | Don't swap an enumerated preview row in the web | a new "Semantic recall" card |
| 16 | P2 | Contract minor bump; `server.New` wiring by setter | 0.2.0 → 0.3.0; `SetMemoryStatus` |

## Contract diff (CONTRACT_CHANGE=1)

`contracts/openapi.yaml`: `info.version` 0.2.0 → 0.3.0; `Health` gains an
optional `memory` (`MemoryHealth` → `MemoryEmbeddingsHealth`: `producer`
`on|off`, `reason` a closed enum `'' | cold_cache | init_failed |
no_model`, `model`, `pending`). Regenerated by `task codegen` (zero
drift); the web's `getHealth()` typed by the generated schema.

## G2 — DoD review of the implementation (zbot-reviewer, read-only, 2026-11-30)

2 P1 / 14 P2 — all fixed or recorded.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | The documented bare `zbot daemon setup` was refused: it reused `startOptsFrom`, whose detached-needs-home guard rejected it; every test passed `--home` | **Fixed**: `setupOptsFrom` (home if given, the binary; no guard, no address, no timeout); `TestDaemonSetupWithoutAHomeRunsTheChild` |
| 2 | P1 | The alaya-recall delta still specified `model.onnx` — the pre-G1 check | **Fixed**: the five files; tasks 2.1 corrected (model.go/ort.go) |
| 3 | P2 | A poison batch returned "short" and ended the drain; every later tick re-failed it one-by-one, `pending` never reaching 0 | **Fixed**: the fallback returns the batch's fullness (the drain continues); a record failing 3 times is skipped until the next start; the test proves both |
| 4 | P2 | The driver test did not prove the top-k cut (k = rows) | Fixed: a fourth record inserted LAST with the nearest vector, k = 2 |
| 5 | P2 | The stale F-30 block and a dead statement in the harness | Fixed |
| 6 | P2 | A test message disagreed with its check (0.82 vs 0.80) | Fixed |
| 7 | P2 | findings.md said fastembed mean-pools (it CLS-pools — the model's own pooling) and that real tests are not parallel | Fixed |
| 8 | P2 | tasks.md named the RuntimeInfoCard row instead of the new card | Fixed |
| 9 | P2 | `onnxruntime_go` was `// indirect` in go.mod while imported directly | `go mod tidy` (go.sum unchanged) |
| 10 | P2 | Grandfather numbers stale (db.go 733, memory_store.go 699) | Recorded |
| 11 | P2 | `BAAI/bge-base-en-v1.5` mapped to an artifact with no source: `cold_cache` + "run setup" that cannot succeed | **Fixed**: no mapping → an honest `no_model` |
| 12 | P2 | A test comment said the model is released; the assertion says the opposite | Fixed |
| 13 | P2 | `pinFixture` replaced the source table without a restore | Fixed: its own cleanup |
| 14 | P2 | Observation: the worker embeds and counts resource-index records too (no kind predicate); a kind-scoped recall's vector candidates come from a kind-agnostic top-100 | **Recorded** as a follow-up (a kind predicate on the scan / a larger k for kind-scoped recalls) — out of this slice |
| 15 | P2 | Observation: two query prefixes (the BGE instruction + fastembed's "query: ") | **Fixed**: `Embed` with the instruction alone; the floors are identical (0.938 / 0.877) |
| 16 | P2 | Notes: the darwin entry path is unverified (the package digest covers it); linux-arm64's gate message pointed at a setup that refuses | Fixed: the gate names the platform gap; the rule-4 note added to D-E7 |
