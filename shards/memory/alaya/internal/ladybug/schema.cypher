-- Alaya schema (design D5). Idempotent: guarded by the schema-version
-- node check in db.go; every statement must tolerate re-execution via
-- IF NOT EXISTS.

CREATE NODE TABLE IF NOT EXISTS AlayaMeta(key STRING PRIMARY KEY, value STRING);
CREATE NODE TABLE IF NOT EXISTS Memory(
  id STRING PRIMARY KEY,
  kind STRING,
  content STRING,
  normalized_content STRING,
  tags STRING[],
  confidence DOUBLE,
  subject STRING,
  status STRING,
  realm STRING,          -- R1: the namespace this record belongs to (user | shared | legacy | ward:<name>)
  valid_from TIMESTAMP,  -- X3: when the statement became true (null = unknown)
  valid_to TIMESTAMP,    -- X3: when a correction ended it (null = still true)
  supersedes STRING,
  superseded_by STRING,
  entities STRING[],
  mention_count INT64,
  last_confirmed_at TIMESTAMP,
  source STRING,
  session_id STRING,
  execution_id STRING,
  agent_id STRING,
  message_seq INT64,
  created_at TIMESTAMP,
  updated_at TIMESTAMP,
  embedding FLOAT[%EMB_DIM%]
);
CREATE NODE TABLE IF NOT EXISTS Contribution(
  id STRING PRIMARY KEY,
  record_id STRING,
  source STRING,
  session_id STRING,
  execution_id STRING,
  message_seq INT64,
  content_hash STRING,
  created_at TIMESTAMP
);
CREATE NODE TABLE IF NOT EXISTS Entity(
  id STRING PRIMARY KEY,
  type STRING,
  realm STRING,          -- R1: where the entity was first asserted
  visible_in STRING[],   -- R1: every realm that has asserted it
  private BOOLEAN,       -- R1: operator flag — confined to its realms (names are vocabulary otherwise)
  name STRING,
  normalized_name STRING,
  aliases STRING[],
  confidence DOUBLE,
  mention_count INT64,
  last_mentioned_at TIMESTAMP,
  embedding DOUBLE[]      -- future entity-similarity; unwritten in v1
);
CREATE REL TABLE IF NOT EXISTS Relates(
  FROM Entity TO Entity,
  id STRING,
  type STRING,
  realm STRING,          -- R1: the namespace the edge was asserted in
  confidence DOUBLE,
  source STRING,
  session_id STRING,
  execution_id STRING,
  agent_id STRING,
  created_at TIMESTAMP
);
-- The precise ontology type (knowledge-ontology D-O4): `type` stays the
-- coarse root; `ontology_type` names the registry entry (keyed by kind).
-- Added by the v5 migration (ALTER ADD) and filled from `type`.

-- Declared for future graph-side traversals (distiller); UNWRITTEN in
-- v1: record.entities membership is the normative link today.
CREATE REL TABLE IF NOT EXISTS Mentions(
  FROM Memory TO Entity,
  created_at TIMESTAMP
);
-- The ontology registry (knowledge-ontology D-O1, schema v5): types are
-- data. A type's key never changes; its parent is a key (single parent);
-- a proposal is one session's vote — the evidence behind a type.
-- Identity is (kind, key): an entity type and a relation type may share
-- a name. `id` is "kind:key" — the storage primary key and the route id.
CREATE NODE TABLE IF NOT EXISTS OntologyType(
  id STRING PRIMARY KEY,
  key STRING,
  kind STRING,
  name STRING,
  definition STRING,
  aliases STRING[],
  parent_key STRING,
  status STRING,
  origin STRING,
  decided_by STRING,
  decided_at TIMESTAMP,
  revision INT64,
  created_at TIMESTAMP,
  updated_at TIMESTAMP
);
-- The engine takes no composite primary key: a proposal's id is
-- "<type_key>|<session_id>", derived; the parts stay queryable.
CREATE NODE TABLE IF NOT EXISTS TypeProposal(
  id STRING PRIMARY KEY,
  type_id STRING,
  type_key STRING,
  session_id STRING,
  definition STRING,
  parent_key STRING,
  valid BOOLEAN,
  reason STRING,
  source STRING,
  execution_id STRING,
  agent_id STRING,
  created_at TIMESTAMP
);

-- The relationship contribution ledger (distill-relations D-R5, schema
-- v6): one corroboration of an edge — who, from which session or
-- execution, on which records, on what basis. Append-only. There is no
-- secondary index in this engine: the lookup is the bounded scan
-- `MATCH (c:RelationshipContribution {rel_id: $id}) … ORDER BY created_at DESC, id LIMIT n+1`.
-- A contribution is created only through `MATCH ()-[r:Relates {id}]->()
-- CREATE (c …)` — a missing edge is a silent no-op the read-back detects.
CREATE NODE TABLE IF NOT EXISTS RelationshipContribution(
  id STRING PRIMARY KEY,
  rel_id STRING,
  source STRING,
  session_id STRING,
  execution_id STRING,
  agent_id STRING,
  record_ids STRING[],
  basis STRING,
  requested_type STRING,
  asserted_from STRING,
  asserted_to STRING,
  created_at TIMESTAMP
);
