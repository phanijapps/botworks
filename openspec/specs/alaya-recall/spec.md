# alaya-recall Specification

## Purpose

The alaya retrieval pipeline: how a query becomes a ranked, diversified,
utility-weighted page of memory hits — on the engine's native BM25 and
vector indices, with calibrated fusion, optional cross-encoder reranking,
and measurable quality floors.

## Requirements

### Requirement: Native BM25 keyword lane

The keyword lane SHALL run on the engine's native full-text index (Okapi
BM25, Porter stemming) over memory record content, created at database
initialization and kept in sync with writes. Substring scanning SHALL NOT
be used as the keyword lane.

#### Scenario: BM25 relevance discriminates
- **WHEN** two records share a token but only one matches the query's distinctive terms
- **THEN** the matching record ranks above the other with a BM25 score, and stemming makes inflected forms match ("jumps" ↔ "jumping")

### Requirement: Native vector lane

Record embeddings SHALL be stored at the database's configured fixed
dimension and searched through the engine's native vector index. The
vector lane SHALL engage only when the host supplies a query embedding,
and SHALL be absent (not an error) otherwise.

#### Scenario: Vector search over the index
- **WHEN** records carry embeddings at the configured dimension and the host supplies a query embedding
- **THEN** similarity results come from the native vector index and participate in fusion

### Requirement: Embedding producer behind the trusted seam

A local embedding producer (fastembed-go, default model `BAAI/bge-small-en-v1.5` at the configured dimension) SHALL embed record content in a background batch through the trusted seam and supply query embeddings to recall. Model files SHALL be resolved at setup time by an explicit setup command; the daemon SHALL NOT fetch models or make network calls at runtime — not on first run. The BGE query instruction prefix SHALL be applied to query embeddings.

#### Scenario: New records gain embeddings asynchronously
- **WHEN** a record is created and the producer runs
- **THEN** the record becomes vector-searchable without any agent-facing surface changing

### Requirement: Calibrated RRF fusion

Lane weights for reciprocal-rank fusion SHALL be configurable
(`alaya.recall.weights`), and the evaluation harness SHALL be the
authority for changing defaults. Fusion remains deterministic: identical
inputs and state produce identical orderings, ties broken by score, then
recency, then id.

#### Scenario: Weights are config, not code
- **WHEN** `alaya.recall.weights` is set
- **THEN** fusion uses those weights without recompilation, and the shipped defaults are the eval-harness-calibrated values

### Requirement: Utility blend

The fused relevance score SHALL be combined with deterministic utility
signals: exponential recency decay (configurable half-life), the record's
confidence, and its mention count. The formula and defaults SHALL be
documented in one place and produce stable orderings.

#### Scenario: Recency breaks relevance ties
- **WHEN** two records fuse to the same relevance and one was confirmed more recently
- **THEN** the more recent record ranks first

### Requirement: Cross-encoder rerank stage

When enabled (`alaya.recall.rerank`, default on) and the rerank model is
available, the pipeline SHALL rerank the top fused candidates (default
top-50) with a local cross-encoder (`BAAI/bge-reranker-v2-m3` via
fastembed-go) down to the requested limit. When the model is unavailable
or disabled, recall SHALL succeed with the fused order and no error.

#### Scenario: Rerank reorders fused candidates
- **WHEN** the cross-encoder scores a fused candidate set
- **THEN** the final page reflects cross-encoder relevance above fusion rank

#### Scenario: Graceful without the model
- **WHEN** rerank is enabled but the model files are absent
- **THEN** recall succeeds with the fused ordering and records a degraded-mode log event

### Requirement: MMR diversification

After reranking, the pipeline SHALL apply maximal marginal relevance
(configurable λ, default 0.7) over record embeddings so near-duplicate
hits do not crowd the page. When embeddings are absent, MMR SHALL be
skipped gracefully.

#### Scenario: Near-duplicates do not crowd the page
- **WHEN** three near-identical records and two distinct ones match a query
- **THEN** the page interleaves distinct results rather than listing only the near-duplicates

### Requirement: Evaluation harness with floors

A recall evaluation harness SHALL run a golden fixture set (queries with expected records) and report nDCG@10, MRR@10, and presence floors. The harness SHALL run offline in `task test:alaya:recall` and SHALL fail when results fall below the configured floors; recall-affecting changes SHALL update or defend the floors.

#### Scenario: Regression trips the floor
- **WHEN** a change drops a floor metric below its configured minimum
- **THEN** `task test:alaya:recall` fails, naming the query and metric

### Requirement: Vendored engine extensions

The engine extension libraries this change uses (FTS, VECTOR) SHALL be
vendored under `third_party/` and loaded from there (pre-dlopened
deterministically by the driver). ALGO is explicitly deferred to the
graph-accuracy change (it additionally requires vendored libarrow +
a version-pinned libnetworkit). The daemon SHALL NOT download
extensions or models at runtime — a cold model cache keeps the producer
off (keyword+graph recall), never a download.

#### Scenario: Cold start with no network
- **WHEN** the daemon starts with no network connectivity
- **THEN** all recall lanes initialize from vendored artifacts

### Requirement: The model cache must be complete

The producer's cache SHALL count as warm only when the configured model's artifact is complete — every file the embedding library opens present and non-empty (the ONNX model and its four tokenizer/configuration files). An incomplete artifact SHALL be treated as cold: the producer stays off, the daemon says so at start and in health, and the setup command removes it before fetching again.

#### Scenario: A partial download is cold
- **WHEN** the artifact directory exists without one of those files complete
- **THEN** the producer stays off and the setup command fetches the model again

### Requirement: The backfill drains and stops cleanly

The producer SHALL run its first batch at start and continue immediately while a batch was full (bounded per drain, then its cadence). On shutdown the system SHALL stop the producer and wait for the batch in flight before closing the database; recall SHALL read the producer under the system lock.

#### Scenario: The backlog clears without waiting
- **WHEN** the daemon starts with records lacking embeddings and a warm cache
- **THEN** the first batch runs at once and successive batches follow without the cadence delay until the backlog is short

#### Scenario: Closing during a batch
- **WHEN** the system is closed while a batch is in flight
- **THEN** the batch completes or abandons against a closing store without a race, and the database closes after the producer has stopped

### Requirement: Vector-discriminating queries

The fixture set SHALL include vector-discriminating queries — paraphrases with no lexical overlap with their expected records — with their own floors, asserted when the harness runs the real model (a warm cache). Without one they SHALL be reported as not evaluated, and a strict mode (`task test:alaya:recall:real`) SHALL fail when the cache is cold.

#### Scenario: The vector lane is under test
- **WHEN** the harness runs on a warm machine
- **THEN** the vector-discriminating queries meet their floors with the real model and a garbage embedder fails them

#### Scenario: Cold machine
- **WHEN** the harness runs where the model cache is cold
- **THEN** it reports the vector queries as not evaluated and passes; `task test:alaya:recall:real` fails

### Requirement: The ONNX runtime follows the binding

The ONNX Runtime the setup provisions SHALL be the version the selected
`github.com/yalue/onnxruntime_go` binding targets — read from the binding's
own README and `ORT_API_VERSION`, not remembered — pinned by the SHA-256 of
the real package and the extracted library. A binding upgrade without a pin
bump SHALL fail the shard's tests — and a different selection in the
product's or the daemon's own build list shall fail them too — and on a
provisioned machine the pinned runtime SHALL initialize through the binding.

#### Scenario: The pin matches the binding

- **WHEN** the memory shard's tests run (`task test:shards`)
- **THEN** a test reads the selected binding's stated runtime version and
  API version and fails unless `ORTVersion` is that version

#### Scenario: The provisioned runtime loads

- **WHEN** `~/.zbot/data/cache/onnxruntime/<ORTVersion>/…` exists and the
  shard's tests run
- **THEN** the test loads that library through the binding and
  `ort.InitializeEnvironment()` succeeds and the library reports the
  pinned version (skipped, saying so, when nothing is provisioned)

#### Scenario: The digests are the artifacts'

- **WHEN** the env-gated fetch test runs (`ALAYA_ORT_FETCH=1`)
- **THEN** it downloads the pinned package, verifies the package digest
  (and the linux-x64 library's, the one library digest pinned), and
  extracts the library

#### Scenario: The product turns semantic recall on

- **WHEN** the product starts in a throwaway home whose model cache is the
  operator's (symlinked) after `task setup:alaya`
- **THEN** its log carries no "embedding producer off" line

#### Scenario: Every build list agrees

- **WHEN** the daemon's and the product's module directories are present
- **THEN** the binding each selects equals the shard's, or the test names
  the module that would load a different binding than the pin was checked
  against
