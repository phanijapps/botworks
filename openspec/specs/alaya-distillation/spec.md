# alaya-distillation Specification

## Purpose

The distill-only write path of the evolution loop: how finished
conversations become durable memory and knowledge — selected,
extracted, validated, mapped, written atomically, idempotently, and
observably — with transcripts never persisted.

## Requirements

### Requirement: Distilled-only write path

The distiller SHALL be the only writer of session-derived content into
alaya, operating through the trusted seam with `source: distiller`
provenance naming the session and execution. Conversation storage
SHALL NOT be written or modified by the distiller, and raw transcripts
SHALL NOT be persisted in alaya — only distilled statements,
entities, and relationships.

#### Scenario: Session end alone writes nothing
- **WHEN** a session ends and the distiller has not run on it
- **THEN** alaya contains no content derived from that session

#### Scenario: Distillation writes carry distiller provenance
- **WHEN** the distiller persists an observation derived from session S
- **THEN** the record's provenance is `source: distiller` with session S named, and the content is the distilled statement, not transcript text

### Requirement: Session selection and checkpointing

The distiller SHALL select finished sessions that have not been
distilled, distilling each at most once per successful pass.
Checkpoint markers SHALL live in alaya's metadata (per session id,
with an attempt counter); the conversations database SHALL NOT gain
distiller state. A session whose extraction fails after the configured
attempt limit SHALL be marked dead-lettered and skipped until its
marker is cleared.

#### Scenario: A distilled session is not re-distilled
- **WHEN** the distiller runs again after session S distilled successfully
- **THEN** S is skipped with no new writes (idempotent re-runs)

#### Scenario: Repeated extraction failure dead-letters
- **WHEN** extraction for session S fails on the attempt limit
- **THEN** S is marked dead-lettered, later passes skip it, and the failure is observable in logs

### Requirement: Extraction contract
The distiller SHALL send each unprocessed session's transcript with the distillation prompt, an authoritative server-owned output contract and a registry snapshot — appended to the default prompt AND to any override — requiring one JSON object: observations, entities, relationships (each citing ORIGINAL observation slots and a `basis`) and `proposed_types` (entity or relation; at most 3 per session). Every type used SHALL be accepted or a proposal of that extraction.

#### Scenario: Malformed LLM output fails the attempt
- **WHEN** the model returns unparseable or schema-invalid JSON
- **THEN** the session's attempt is counted and failed; no content is written to alaya

#### Scenario: Prompt override applies
- **WHEN** a distillation prompt file exists in the config directory
- **THEN** the distiller uses it, with the output contract and the registry snapshot appended after it

#### Scenario: An undeclared type gets one correction
- **WHEN** the model types an entity with a name that is neither accepted nor proposed in that extraction
- **THEN** one correction completion runs within the same attempt, naming the invalid labels and the valid choices; if the labels remain unresolved the attempt fails naming them and nothing is written

#### Scenario: A proposal is a reference until promotion
- **WHEN** the extraction proposes `editor` under `tool` and types entities `editor`
- **THEN** the proposal is one vote for that session and those entities carry the precise type `tool` until `editor` is accepted

#### Scenario: Slots survive the parser
- **WHEN** the model returns 25 observations with an invalid one at index 1 and a relationship citing slot 2
- **THEN** the relationship's citation still names the observation at ORIGINAL slot 2; slots beyond 20 and the invalid slot are unusable, never shifted

#### Scenario: An undeclared relation type gets the same correction
- **WHEN** the model types a relationship with a verb that is neither accepted nor proposed in that extraction
- **THEN** the one kinded correction names it with the entity labels; unresolved, the attempt fails naming both kinds and nothing is written

### Requirement: Mapping to alaya contracts
Observations SHALL map onto alaya's closed kind enum and tags; an entity's type SHALL resolve to the accepted ontology type it names, or to the accepted parent of a pending proposal the extraction itself made — never collapsed to `other`; a relationship's type likewise to an accepted relation type or a pending proposal's accepted parent (recorded as the requested type); procedures become `kind=procedure` observations.

#### Scenario: A stored label is grandfathered on reads
- **WHEN** a relationship written before this slice carries a label that is not an accepted relation type
- **THEN** it reads back unchanged with its `type_status` (`retired` if registered as legacy, `unregistered` if never registered); no new write uses it

#### Scenario: A distilled update converges instead of overwriting
- **WHEN** a session restates a known preference in different words
- **THEN** the existing record's confidence converges (or a new record is created); no key-based overwrite occurs

#### Scenario: A stale re-extraction is ignored
- **WHEN** extraction reproduces content matching a superseded record
- **THEN** the write disposition is `ignored_superseded` and the correction chain is untouched

#### Scenario: An alias resolves to the canonical type
- **WHEN** the model types an entity `org`
- **THEN** the entity carries the root `organization` and the precise type `organization`

#### Scenario: Evidence slots map to this batch's records
- **WHEN** a relationship cites a slot whose observation was created, merged or an identical duplicate in this batch
- **THEN** the contribution lists that record id; a slot that is capped, invalid, omitted or superseded is not support

#### Scenario: Inferred edges are candidates
- **WHEN** a relationship is marked `inferred`
- **THEN** it is not written; the outcome reports it as a candidate

### Requirement: Atomic per-session write

Each session's distilled output SHALL commit as ONE transaction: the registry votes, the entity upserts, the observation batch, the relationship connects and the success marker — revalidating the live registry state inside it; a failure on any of them rolls back all of them, leaving the session unmarked for retry.

#### Scenario: Mid-batch failure leaves no partial state
- **WHEN** a storage failure occurs partway through a session's batch
- **THEN** no observation, entity, relationship, vote or marker from that session persists and the session remains unprocessed — on the fake driver with a seeded entity, record and relationship, their prior values survive every injected step

#### Scenario: A typed upsert by id or alias bumps that row
- **WHEN** a typed write names an existing entity by its id or by an alias
- **THEN** that row is bumped (its stored id comes back) and no duplicate is created

#### Scenario: A batch prepared before a retirement is refused at commit
- **WHEN** a batch is prepared with an entity typed with a type that is retired before the batch commits
- **THEN** the driver refuses the commit (new rows are rechecked after the batch's own promotions too), nothing of the batch persists, and the session stays retryable

#### Scenario: A failed attempt stays retryable
- **WHEN** a session's first attempt fails (malformed output) and a later pass produces valid output
- **THEN** the batch commits and the success marker replaces the failed-attempt marker (only success and dead-letter are terminal)

#### Scenario: An omitted entity receives no link from the batch
- **WHEN** an extraction types an already-stored entity with a refused proposal that has no accepted ancestor
- **THEN** the entity's row is untouched (under any spelling — alias or id), its mentions and relationships in this batch are dropped and reported, and the batch commits

#### Scenario: The fourth proposal is refused by name
- **WHEN** a model proposes four types in one session
- **THEN** the first three are evaluated, the fourth is refused with the cap named (no vote, no row), its entities are omitted and reported, and the worker's log carries both lines

#### Scenario: A relationship with an unresolved name is skipped, not dropped
- **WHEN** the extraction names a relationship whose endpoint is not a declared entity of the extraction, or a malformed verb, or the same entity twice
- **THEN** the batch commits without it and the outcome's account names every skipped relationship

### Requirement: Distiller observability

One `ApplyDistillation` SHALL be ONE logical operation: exactly one best-effort `AlayaToolInvoked` event after it commits or rolls back (tool name, affected ids, outcome, `source: distiller` provenance) — no per-suboperation events; the agent tool path SHALL remain exactly one event per call. Distiller pass outcomes (sessions selected, distilled, failed, dead-lettered) SHALL be logged.

#### Scenario: Distiller write emits one event
- **WHEN** the distiller applies a batch through the seam
- **THEN** a subscriber observes exactly one event for the whole batch with distiller provenance, after its commit or rollback; on success the event's affected ids are the committed record and entity ids, on failure the batch's intent

#### Scenario: Every refusal reaches the operator
- **WHEN** a batch refuses, caps, omits or skips anything
- **THEN** the outcome's account lists each item with its reason and the worker logs those lines

### Requirement: Configurable distillation model

The distillation provider and model SHALL be configurable at runtime
via the daemon-managed settings file and the Settings → Advanced
surface (applied without restart), with the prompt editable alongside.
Model changes SHALL NOT require data migration — re-distillation
idempotency makes them safe. The embedding model remains
config-file-only (unchanged).

#### Scenario: Model swap applies without restart
- **WHEN** the distillation model is updated through Settings → Advanced
- **THEN** the next distillation pass uses the new model and prior distillations remain valid

### Requirement: Proposal validation

Every proposal SHALL pass deterministic validation before any write: a trimmed, lowercased, ASCII snake_case name (≤ 48 chars), a definition (≤ 240 chars), an accepted same-kind parent, a single-parent acyclic hierarchy at most three edges below a root, names and aliases unique within a kind. A refused proposal is recorded with its reason; its dependents use a verified accepted ancestor of the named parent or are omitted and reported; the rest stands.

#### Scenario: A bad name is refused
- **WHEN** a proposal names a type `Data Base!`
- **THEN** it is refused with the name rule quoted and nothing of it is written as a type

#### Scenario: A retired parent is not a parent
- **WHEN** a proposal names a retired type as its parent
- **THEN** it is refused and the proposing entities carry that type's nearest accepted ancestor

#### Scenario: A relation proposal's parent is a relation type
- **WHEN** a proposal with `kind: relation` names an entity type as its parent
- **THEN** it is refused and nothing is written as a type

### Requirement: Quotas are visible, never silent

At 128 accepted types, votes on a pending candidate SHALL be kept, its admission (automatic or manual) blocked with `accepted_limit`, and its entities typed with the parent. At 64 pending types, a new valid proposal's evidence SHALL be recorded without a pending row (`pending_limit`) and its entities typed with the parent. Retiring a type frees capacity; a blocked candidate is not reconsidered automatically — the registry surface shows the quota usage and the user decides.

#### Scenario: The accepted cap holds
- **WHEN** 128 types are accepted and a pending candidate earns its third vote
- **THEN** the vote is recorded, the candidate stays pending with `accepted_limit` shown, and its entities carry the parent

#### Scenario: The pending cap holds
- **WHEN** 64 types are pending and a session proposes a new valid type
- **THEN** the evidence is recorded with `pending_limit`, no pending type is created, and the entities carry the named parent

#### Scenario: A blocked candidate is not auto-promoted
- **WHEN** a candidate is blocked at the accepted cap and, after room opens, a later session casts a matching vote
- **THEN** the candidate stays pending (the block is persisted with `accepted_limit`), and only the operator's accept admits it

### Requirement: Type promotion by evidence, entity and relation alike

A proposal SHALL count as one vote per distinct session only when its normalized name, parent and definition match the pending type's; the third matching vote SHALL accept the type automatically; an operator's accept SHALL be immediate after validation. Until acceptance, entities typed with the proposal carry its accepted parent; the threshold-crossing batch may assign the new type; no retroactive retyping. Refused proposals are persisted, distinct from valid votes.

#### Scenario: Three matching sessions accept a type
- **WHEN** sessions A, B and C each propose `editor` under `tool` with the same definition and a retry of A proposes it again
- **THEN** the type is accepted after C's vote with support 3, A's retry adding none

#### Scenario: The crossing vote assigns the promoted type
- **WHEN** the third matching session's extraction types entities with the type it promotes
- **THEN** those entities carry the promoted precise type, and a fresh mention in that batch narrows an existing entity to it

#### Scenario: Re-acceptance keeps the hierarchy and the alias space
- **WHEN** the operator accepts a type whose parent is retired, or a legacy name that collides with an accepted type's key or alias
- **THEN** the decision is refused with the typed code (`ancestor_not_accepted`, `name_collision`) and the blocker named, and nothing changes

#### Scenario: The third distinct session promotes a relation type
- **WHEN** sessions A, B and C each propose `hangs_out_with` under `related_to` with the same definition and a fourth types relationships `hangs_out_with`
- **THEN** the relation type is accepted after C's vote and the fourth session's relationships carry it; a same-session retry never voted twice

#### Scenario: A pending relation occurrence is written under its parent
- **WHEN** a session types a relationship `hangs_out_with` while that relation type is only proposed, with its matching proposal in the same extraction
- **THEN** the edge is written as `related_to`, the contribution records `requested_type: hangs_out_with`, and the outcome says so

#### Scenario: An existing entity keeps its retired precise type on a mention
- **WHEN** a later extraction mentions an entity whose stored precise type is retired
- **THEN** the entity keeps that precise type and its root; the mention never re-types it

#### Scenario: A conflicting proposal does not count
- **WHEN** a session proposes `editor` under `tool` with a different definition
- **THEN** the proposal is recorded for review and support does not move

#### Scenario: A retired verb never falls back
- **WHEN** an extraction types a relationship with a verb whose relation type is retired
- **THEN** it is refused by name ("retired — the user can accept it again") and never written under a parent

#### Scenario: Legacy labels stay retired
- **WHEN** the registry holds legacy relation labels retired for review
- **THEN** no proposal or vote is manufactured for them; the card shows them in use with the re-accept path

### Requirement: Pending, retired and undeclared are distinct at the gate

Before any write the service SHALL collect BOTH label sets (entity and relation) in one kinded preflight; a pending relation type is usable only with its matching proposal in the current extraction; a retired key is refused by name; an undeclared key goes to the correction. Inside the transaction every relationship's effective key SHALL be rechecked against the live registry after the batch's own promotions.

#### Scenario: The crossing batch uses the relation type it promotes
- **WHEN** the third matching session's extraction types relationships with the relation type it promotes
- **THEN** those relationships carry the promoted type

#### Scenario: A type retired between preparation and commit
- **WHEN** a relation type is retired after a batch's preparation and before its commit
- **THEN** the commit fails, nothing of the batch persists, and the session stays retryable

### Requirement: Relationship evidence

A distilled `stated` or `implied` relationship SHALL cite at least one usable slot of the same extraction; `inferred` relationships SHALL be reported as candidates and not written. Each written relationship SHALL record ONE contribution per session: the host provenance, the union of its citations' record ids, the strongest basis among them and the requested type — a retry or re-execution adds none.

#### Scenario: Co-mention is not a predicate
- **WHEN** an extraction's observation mentions both endpoints but the relationship cites no usable slot
- **THEN** the edge is reported as unsupported and not written

#### Scenario: A retry never inflates support
- **WHEN** the same batch is applied twice at the driver level
- **THEN** the edge keeps one contribution and its confidence converged once

### Requirement: Declared-only endpoints

Relationship endpoints SHALL resolve against a batch-local declaration index — every declared entity resolved by name, alias or id, new ones through the batch overlay — never against the store; a name or alias that resolves to two declared ids, or two declarations to one id, refuses the batch; omitted ids are subtracted under every spelling.

#### Scenario: An existing but undeclared endpoint is skipped
- **WHEN** a relationship names an entity that exists in the store but is not among the extraction's declared entities
- **THEN** the edge is skipped and the outcome names the endpoint; nothing links the stored entity

#### Scenario: An ambiguous alias refuses the batch
- **WHEN** two declared entities share an alias and a relationship names it
- **THEN** the batch is refused naming the alias; nothing is written
