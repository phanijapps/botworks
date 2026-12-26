## ADDED Requirements

### Requirement: Health reports the memory producer state

`GET /healthz` SHALL include an optional `memory.embeddings` object — `producer` (`on` | `off`), `reason` (empty when on), `model` (the configured embedding model id), and `pending` (records awaiting an embedding) — so a client can tell semantic recall's state without reading logs. An older daemon that omits the object SHALL remain valid to every client.

#### Scenario: The producer is off
- **WHEN** the daemon started with a cold model cache
- **THEN** health reports `producer: "off"` with `reason: "cold_cache"` (a closed code — the human hint is the client's) and `pending` equal to the records lacking embeddings

#### Scenario: The producer is on
- **WHEN** the daemon started with a warm cache
- **THEN** health reports `producer: "on"`, an empty reason, the model id, and `pending` falling as the backfill drains
