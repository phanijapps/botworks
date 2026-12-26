---
id: docs.architecture.design.knowledge-graph-critique
title: A critic's review — the holes in memory and the knowledge graph
type: design
area: architecture
status: active
summary: A review written against the knowledge-graph analysis and proposal: the assumptions underneath the bugs that were wrong, and what was sound.
tags: [knowledge-graph, memory, distiller, recall, wards]
updated: 2026-12-23
---
# A critic's review — the holes in memory and the knowledge graph

Written after the [analysis](knowledge-graph-analysis.md) and the
[proposal](knowledge-graph-proposal.md), deliberately against both. The
analysis found bugs; this finds the assumptions underneath them that are
wrong. Evidence: a read-only copy of the operator's database at the time
(schema v6; **no figure, count or record text from it is kept here**) and
the code at `72cd181`. A fair critic also says what is sound; that is the
last section.

## I. The model is wrong about what it stores

**1. A user model and a research notebook in one table.** Alaya is defined
as "experiential, subject-centric records about the user". In practice a
few hundred records carry `subject=user`, and scores of one-off free-text
subjects sit beside them — the titles of research runs, policy schemes,
product names, household projects, even source file names. The research
wards write policy analysis, sports rosters and court judgments into the
same pool the user's preferences live in. `subject` is not a controlled
vocabulary, nothing namespaces a record by ward or realm, and a recall for
"what does the user like" competes with a research topic under one RRF.
**The proposal's Part C tunes recall lanes inside a pool that should not
exist in this shape.**

**2. Shared memory is shared secrets — and deletion does not delete.**
`RecallRequest` (`zh/domain/memory.go:263`) carries no agent, ward or scope:
every agent recalls everything. `daemon/warddelete` has zero references to
alaya: deleting a ward removes its sessions and leaves every fact distilled
from them in the pool, recallable by every other ward's agent. The
constitution's "Deletion removes the ward and its sessions" is true and
insufficient. **Not in the proposal at all; it is a P0 for a product that
promises local-first and ward ownership.**

**3. The evidence model has never fired.** **Every record has exactly one
contribution.** Every active distilled record has `mention_count = 1` and
`updated_at == created_at`. Not one record has been corroborated, ever. The
converging-confidence rule (`c' = c + (1−c)·α`) has never run on real data;
every confidence is the kind's prior. Two causes, both structural: dedup is
an **exact normalized-content match** (`FindActiveByContent`), and LLMs
paraphrase; and the distiller never shows the model what is already stored,
so it cannot restate even if it wanted to. **A memory whose trust signal is
a constant is a memory without a trust signal.** The proposal's D4
inspector would display "confidence 0.7 — never a probability" on every
record, and it would be right.

**4. Automatic corrections do not correct.** A `correction` observation
walks the same `prepareObservationWith` as any other and looks for a prior
record of kind **correction** with identical content — never the fact it
corrects. Every correction in the store had an empty `supersedes` and sat
active beside the fact it contradicts. Only the explicit agent tool
`memory_revise` builds a chain. The kind is a no-op in the hands of the
distiller, which is where corrections actually arrive.

**5. No time.** Records and edges carry assertion time only; there is no
valid-time. "Switched from X to Y", "no longer", "dropped" — a handful of
such active records, stored as a *new* fact beside the old one, both true
forever. Preferences drift; this memory cannot say "used to".

**6. No forgetting.** No delete, forget, retire or purge exists for
records, entities or edges — operator included. The contract has fourteen
`delete:` operations; none under `/api/memory` or `/api/knowledge`. So:
thousands of tombstones, orphan markers, edges with no evidence, and the
facts of deleted wards. "Agents never delete" is a good rule for agents; it
was mistaken for a rule for the operator.

**7. Name is identity.** `EntityIDForName` hashes the normalized name.
Rename a node and it is a new node; its edges do not follow. The alias
list is the only reconciliation, and it is exactly what split `Acme` from
`Acme Corporation`. **8. Seven buckets for everything.** File paths and
long document titles are filed as entities — a court judgment's title is a
`concept`. Documents, events, images, wards and claims are forced into
person / organization / project / tool / concept / place / other. The
system *did* propose the four types the content actually needed — and the
verbatim-vote rule blocked all four.

**9. Binary edges only.** No event nodes, no n-ary facts ("signed by X and
Y on date Z"), no negation ("X is not a member of Y"). An agreement is a
`related_to` between two parties.

## II. It is not a graph

**10.** One query shape exists: a neighbourhood to depth ≤ 3 (`About`). No
paths, no patterns, no "what connects X and Y". The ALGO extension has
never been loaded. Recall traverses zero edges. **A knowledge graph that
cannot be asked a graph question is an edge store with good manners.**

**11.** `Mentions` has never been written; Memory↔Entity is a `STRING[]`
with no index, so every "records about X" is a full scan — of a table that
is almost entirely tombstones.

## III. The audit trail is coarser than advertised

**12.** No record points at the message it came from. The distiller never
sets `MessageSeq` (nil on every contribution); provenance stops at the
session. For a long research session, "which message said this" is
unanswerable — the inspector's "contributions" list will name a session
and nothing else.

**13.** Agent assertions carry no evidence: `knowledge_connect` writes an
edge at 0.6 with no records cited — a dozen of them, at least one an
agent's guess about the user's taste stored as a fact.

## IV. Operational

**14.** One connection, one mutex (`db.go:58`): every query in the process
— all agents, the distiller, the embedding producer, the browse UI — is
serialized through `d.mu`. Fine at a few hundred nodes; a ceiling, not a
design.

**15.** English-only understanding: `bge-small-en-v1.5` embeddings and a
Porter stemmer for content whose names and terms are largely in other
languages. The vector and keyword lanes are both blind to the non-English
half of the data.

**16.** One distillation prompt for every agent — the same "facts about the
user" extraction applied to agents with very different jobs. No per-agent
policy says what to extract or what to ignore; the only switches are off
(`alayaDisabled`, local-only sessions).

**17.** "A second connection may read an older snapshot than a live
writer": any future second reader (a CLI, the desktop) sees stale memory.

## V. What this does to the proposal

| Proposal part | Verdict under this critique |
|---|---|
| A (distiller) | Necessary, unchanged. |
| B (identity, types) | Necessary but too small: B3's similarity promotion would have promoted the types the content asked for — keep it; add a `document`/`event`/`claim` backbone to the seeds, not just more verbs. |
| C (recall lanes) | **Tuning inside the wrong pool.** Precede it with: a realm/ward namespace on records and edges, scoped recall, and per-agent extraction policy. |
| D (the map) | Fine as a view; its inspector must not show confidence as if it meant something until 3 is fixed. Add "source message" once 12 is. |
| E (health) | Add: corroboration rate (it had never fired), corrections-without-targets, records per realm. |
| — (missing) | **Operator forget** (record, entity, edge, ward-realm) with its own event; **valid-time** on records; **correction targets** a correction must name; **trace to the message**. |
| — (missing) | The dream cycle is where 3, 5 and 7 get repaired after the fact — but a dream on a pool with no realms would generalize across wards. Realms first. |

## VI. What is sound

The single-transaction batch with rollback on a dangling endpoint; the
contribution ledger's shape (one unit per edge per session, basis,
record ids); the refuse-and-report ethos — nothing a batch decides is
silent; typed refusals that name the accepted shape; the recall harness
with nDCG floors; the migration-order tests and the newer-daemon refusal.
The skeleton is better than most memory layers get. Every hole above is an
assumption the skeleton was built on: that statements repeat verbatim,
that the content is about the user, that operators never need to forget,
that seven buckets and ten verbs fit the world, and that a graph is
something you store rather than something you ask.
