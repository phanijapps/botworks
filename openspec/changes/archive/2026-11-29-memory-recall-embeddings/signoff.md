# Signoff — memory-recall-embeddings

## 1. What shipped
- **Semantic recall runs for real.** `zbot daemon setup` (→ `zbotd --setup`)
  fetches two digest-pinned artifacts once under the home — the ONNX
  Runtime (Microsoft's official NuGet package: the only source with the
  C API this network reaches; PyPI and conda link it statically, the
  GitHub repo is unreachable) and `BAAI/bge-small-en-v1.5` (Hugging Face,
  each file pinned — fastembed-go's own bucket no longer serves models) —
  stages, verifies, smoke-embeds, moves into place. The daemon attaches
  the producer only when the model maps, the five files fastembed opens
  are complete, the runtime is installed, the embedder initializes and a
  smoke embedding succeeds; otherwise `/healthz` says `off` with a closed
  reason code (`cold_cache | init_failed | no_model`), the model and the
  pending count — on `zbot daemon status` and in a new Settings →
  Advanced "Semantic recall" card. The worker drains at start, survives a
  poison record, and `Close` waits for the batch in flight without
  releasing the model under a live recall.
- **Three defects the real model exposed, fixed at the source**: the
  LadybugDB vector index returns rows in insertion order and the driver
  took position for rank — **the vector lane had never ranked since it was
  built** (F-30's real cause); MMR replaced the fused relevance with a raw
  cosine on a different scale and the diversity term swamped it; `FLOAT[]`
  columns read back as zeros (MMR ran on zero vectors). With the fixes the
  real model scores six stem-disjoint paraphrases nDCG@10 0.938 / MRR
  0.917 and the core cases 0.877 (was 0.829).
- **The harness tells the truth**: `task test:alaya:recall:real` runs the
  real model (opt-in, never in the budget run), enforces the paraphrase
  floors and fails closed when the cache is cold; a garbage embedder
  fails them (the negative proof); the plain run reports them as not
  evaluated.
- **On the operator's machine**: setup ran in 43 s; the daemon embedded
  its 110 active records in ≈10 s; `pending` reads 0.
- Contract (CONTRACT_CHANGE=1, 0.2.0 → 0.3.0): `Health.memory`; the
  conformance scenario `health.memory-embeddings` for both clients.

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan): 2 P0 / 5 P1 / 8 P2 → fixed. The P0s reshaped the slice: the
  completeness check names the files fastembed opens; the setup lives in
  `zbotd --setup` (the CLI stays contract-only).
- G2 (implementation): 2 P1 / 14 P2 → fixed. The P1s: the documented bare
  `zbot daemon setup` was refused by a guard it never needed; a delta
  still specified the pre-G1 file name. The P2s included a poison batch
  ending the drain and the double query prefix.

## 3. Verification
- `task verify` exit 0 after the last edit: gates OK (1.1, 5.3, 5.5, 5.7),
  codegen zero drift, lint 0, `go test -race ./...` green, budget **28.9 s
  of 32** (the planned `mcpclient` shave — its deadline tests no longer
  wait a real product timer — gave the headroom back), the conformance
  suite green incl. `health.memory-embeddings`, svelte-check 0 errors,
  Playwright 182, the frontend build.
- `task test:alaya:ladybug` (the driver's ranking test with the top-k
  cut); `task test:alaya:recall:real` on this machine: vector nDCG@10
  0.938, core 0.877.

## 4. Open (follow-ups)
- The worker embeds and counts resource-index records too (no kind
  predicate on the scan); a kind-scoped recall's vector candidates come
  from a kind-agnostic top-100 (G2 P2-14) — a kind predicate / a larger k
  for kind-scoped recalls is the next recall change.
- The macOS runtime entry path is unverified (the package digest covers
  it); linux-arm64 is not provisioned by the setup (a system-wide install).
- Slices 2 and 3 of the plan: `knowledge-ontology`, `distill-relations`.
- Still the operator's: the tracked `backend/zbotd` (three wire kinds old
  now) — rebuild and commit once, or drop the artifact.
