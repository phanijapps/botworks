## MODIFIED Requirements

### Requirement: Embedding producer behind the trusted seam

A local embedding producer (fastembed-go, default model `BAAI/bge-small-en-v1.5` at the configured dimension) SHALL embed record content in a background batch through the trusted seam and supply query embeddings to recall. Model files SHALL be resolved at setup time by an explicit setup command; the daemon SHALL NOT fetch models or make network calls at runtime — not on first run. The BGE query instruction prefix SHALL be applied to query embeddings.

#### Scenario: New records gain embeddings asynchronously
- **WHEN** a record is created and the producer runs
- **THEN** the record becomes vector-searchable without any agent-facing surface changing

### Requirement: Evaluation harness with floors

A recall evaluation harness SHALL run a golden fixture set (queries with expected records) and report nDCG@10, MRR@10, and presence floors. The harness SHALL run offline in `task test:alaya:recall` and SHALL fail when results fall below the configured floors; recall-affecting changes SHALL update or defend the floors.

#### Scenario: Regression trips the floor
- **WHEN** a change drops a floor metric below its configured minimum
- **THEN** `task test:alaya:recall` fails, naming the query and metric

## ADDED Requirements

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
