# Tasks: memory-recall-embeddings

## 1. Contract and clients

- [x] 1.1 `contracts/openapi.yaml`: `Health.memory` (optional; `embeddings: {producer, reason, model, pending}`); `task codegen` with CONTRACT_CHANGE=1 — zero drift; the diff recorded in findings.md.

## 2. Backend — the producer

- [x] 2.1 `alaya/model.go` + `ort.go`: `EmbedModelCacheWarm(model, cacheDir)` checks the five files fastembed opens (G1 P0); `ArtifactFor(model)` shared with `NewFastEmbedder`; `RemoveIncompleteArtifact`; `FetchModel` (staged, digests, smoke, moved) and `FetchORT` (NuGet, two digests); the worker's first tick at once, the bounded drain, the poison fallback with bounded retries (D-E3, D-E4).
- [x] 2.2 `alaya/store.go`: the shutdown handshake — a WaitGroup, `Close` waits, the tick's driver snapshot under `s.mu`, `SetEmbedder`/`SetReranker` and the recall reads under `s.mu` (D-E5).
- [x] 2.3 `cmd/zbotd/main.go`: the status (`on` with model+pending, or `off` with the reason: cold cache / init failure), passed to `server.New`; the start-up log line carries the model and the pending count; `server.GetHealth` renders `memory` when the provider is set.
- [x] 2.4 `zbotd --setup` (setup.go: the runtime from NuGet and the model from Hugging Face, digest-pinned, staged, smoke-embedded; G1 P0) and `cmd/zbot`: `daemon setup` spawns it with `daemon start`'s spec and returns its status, `daemon status` appends the memory line (D-E1); `task setup:alaya` runs `go run ./cmd/zbotd --setup`; `tools/embed-setup` deleted.

## 3. The harness

- [x] 3.1 `recalleval`: real mode with the warm cache; `vector_cases` in `fixtures.yaml` with floors; the strict mode (`ALAYA_RECALL_REQUIRE_REAL=1`, `task test:alaya:recall:real`); `TestVectorFixturesDiscriminate` replaces the F-30 characterization (D-E6); `recalleval/AGENTS.md` updated (F-30 closed).

## 4. Web

- [x] 4.1 `EmbeddingsCard.svelte` (a NEW "Semantic recall" card in Advanced — the enumerated preview rows stay as they were, G1 P2): the state from `/healthz` through the typed `getHealth()`; the command hint when off; "unknown" for an older daemon; 3 Playwright tests with `/healthz` stubbed on, off and absent.

## 5. Tests and docs

- [x] 5.1 Tests: the cache check (the five files; the old `model.onnx` name is cold); `FetchModel` (staged, digests, smoke, moved; a tampered file or a failed smoke leaves nothing; a complete artifact is not fetched again) and `FetchORT` (both digests; an installed runtime is not fetched again) with the network, the sources and the embedder swapped; the drain; the poison record; `Close` mid-tick under `-race` (and Close never releases the model); the health handler with and without the provider; the CLI (a shell script stands in for the daemon binary: the spec, the env, the streamed output, the propagated status; the status line's four shapes); the harness's fake/real/strict/negative modes; the driver's `VectorSearch` ranking and `EmbeddingsFor` read-back on the real driver; the web card (3 Playwright tests with `/healthz` stubbed).
- [x] 5.2 Docs: `docs/development/cli.md` (the table rows, the Semantic recall section), `backend/alaya/AGENTS.md` (the producer section incl. the two lane defects), `internal/ladybug/AGENTS.md` (the index order, float32), `recalleval/AGENTS.md` (F-30 closed, real mode opt-in), `cmd/zbot/AGENTS.md`, `cmd/zbotd/AGENTS.md`, `internal/server/AGENTS.md`; the conformance manifest (`health.memory-embeddings`, cli + web) + the Go scenario, the CLI status assertion and the Playwright tag; the contract's minor bump.

## 6. Gates

- [x] 6.1 Lint, gates, the reviews (G1 plan, G2 DoD) folded; findings.md.
- [x] 6.2 `task verify` (stack stopped, restarted after) exit 0, budget 28.9 s; `task test:alaya:recall:real` on this machine: vector nDCG@10 0.938, core 0.877; signoff.md; archive; the handoff.
