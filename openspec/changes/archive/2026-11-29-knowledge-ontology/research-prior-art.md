# Research: A small, governed ontology for Karta

## Summary
Keep LadybugDB’s physical schema stable; make the ontology a versioned, data-driven registry. Let distillation propose vocabulary, but keep proposed types out of retrieval semantics until deterministic checks and repeated evidence—or an explicit user decision—promote them. **Recommendation:** a shallow single-parent taxonomy, conservative aliases, and an auditable propose → verify → promote lifecycle; no embeddings, reasoner, or autonomous restructuring in slice 2.

**Evidence labels:** Prior-art statements below are direct evidence unless marked interpretation. All design rules and numerical thresholds are researcher recommendations, not experimentally established constants. Product facts come from the supplied task, not an independent repository audit.

## Findings

### 1. What prior art actually offers

- **Fine-grained typing:** OntoNotes-style typing uses a predefined hierarchical label inventory; it is not itself ontology discovery. ULTRA/Ultra-Fine Entity Typing instead predicts free-form descriptive phrases using head-word and entity-linking supervision. This demonstrates useful granularity beyond coarse types, not automatic canonicalization into a clean taxonomy ([ULTRA](https://aclanthology.org/P18-1009/), [box-typing paper](https://aclanthology.org/2021.acl-long.160.pdf)). **Interpretation:** borrow coarse-to-fine assignment, not unlimited phrase creation. **Confidence: high.**
- **Box-based typing:** representing types and mentions as hyperrectangles captures latent hierarchy through containment; the authors report improved prediction consistency and calibration relative to their vector baseline ([paper](https://aclanthology.org/2021.acl-long.160/)). **Interpretation:** hierarchical consistency matters, but this does not justify training a representation model for one user’s thousands of records. It learns representations, not an operator-readable governance process. **Confidence: high.**
- **Relations:** universal schema combines textual patterns and existing relations in a shared matrix-factorization model rather than requiring one fixed relation inventory ([paper](https://aclanthology.org/N13-1008.pdf)). Open IE’s surface phrases leave redundant and ambiguous facts; CESI uses embeddings plus side information to canonicalize them ([CESI](https://arxiv.org/abs/1902.00172)). **Interpretation:** open extraction buys coverage but creates a canonicalization obligation; relation clustering is a candidate-generation technique, not evidence that two predicates mean exactly the same thing. **Confidence: high.**
- **LLM ontology engineering:** Ontogenia combines requirements, competency questions, design patterns, and prompting, with expert evaluation. Experts still found intrinsic/domain issues and overly specific properties such as `eatsPlant`, `eatsAnimal`, and `eatsPlantPart` ([study](https://2024.eswc-conferences.org/wp-content/uploads/2024/05/77770251.pdf)). **Interpretation:** adopt requirements → candidate → structural validation → review; do not equate valid JSON or repeated LLM agreement with semantic correctness. **Confidence: high.**
- **Database evolution:** TypeDB explicitly defines entity/relation hierarchies and inherited capabilities ([docs](https://typedb.com/docs/academy/5-defining-schemas/5.2-defining-type-hierarchies/)); Neo4j can add labels dynamically ([docs](https://neo4j.com/docs/cypher-manual/current/clauses/set/)). GraphDB represents semantics through RDF/OWL rules and configurable inference, rather than property-graph node tables ([docs](https://graphdb.ontotext.com/documentation/11.3/reasoning.html)). Ladybug’s Kùzu-style model declares node tables, typed properties, and relationship endpoint tables explicitly ([docs](https://docs.ladybugdb.com/cypher/data-definition/create-table/)). **Interpretation:** these are not interchangeable “dynamic types.” For Karta, store learned vocabulary as data inside fixed tables, not DDL per learned type. **Confidence: high.**

### 2. Smallest principled implementation

**Registry records.** One `OntologyType` table, distinguished by `kind=entity|relation`, with immutable ID, canonical snake_case name, one-sentence definition, aliases, optional parent ID, status (`proposed|accepted|retired`), optional redirect ID, and revision/timestamps. Preserve the seven seed IDs as accepted roots. Include 1–3 positive examples and one contrast/counterexample when ambiguity exists. Store evidence separately: source session and extraction IDs, supporting excerpt reference, model/prompt/registry versions, proposal rationale, and decision actor/reason. Derive distinct-session support and usage counts; cache only if necessary. Add a small append-only decision history.

Keep the compatibility coarse type while adding dynamic type assignments; never silently change the meaning of existing `EntityType` values. Use fixed `Entity`, type-assignment, ontology, and relationship storage structures; confirm existing alaya migrations before selecting exact tables. No learned name becomes a Cypher identifier.

**Reuse versus propose.** Give the distiller accepted IDs, definitions, aliases, and existing proposals, with the registry revision. For this scale, start with the whole compact registry. Require `reuse(type_id)` or `propose(name, definition, parent_id, evidence, why_no_existing_type_fits)`; allow **at most two new entity types and two relation types per completed session**. No fitting leaf? Assign the nearest accepted ancestor, retaining the proposal separately. Unknown IDs fail validation rather than collapsing silently to `other`.

**Verification/promotion.** Normalize names, resolve aliases, validate evidence references and hierarchy, and reject session-specific instance names masquerading as types. Start with **K=3 distinct original sessions**, not extraction retries or copied evidence, before automatic eligibility. Auto-promote only a clear reusable subtype with an accepted parent, no duplicate candidate, and a concrete retrieval/competency-question use. Borderline proposals remain pending; the user can accept earlier. Repetition is a demand signal, not truth. Seed changes, merges, inverse declarations, and reparents require explicit approval. Run the gate after the session, never let the extractor approve its own proposal.

**Aliases/merges.** Normalize Unicode, trim, case-fold, and convert separator variants to snake_case. Do not generically strip prefixes, stem words, or merge singular/plural forms: suggest these as candidates. Alias only when definition, parent, examples, and intended use are equivalent—not merely similar strings. `software_tool` may alias `tool` after review; `database` is a subtype, not an alias; `works_for` is not automatically `member_of`. A merge keeps the old ID as a redirect, preserves provenance, deduplicates canonical assignments on read, and records a reversible decision. Never delete evidence.

**Hierarchy.** Single parent, same registry kind, accepted existing parent, no cycles/self-parenting, and maximum **three edges below a seed root**. Use subtype-of semantics (“every X is a Y”), never `part_of` or instance-of. Keep `other` a fallback rather than a catch-all ancestor. Multiple roles belong in entity assignments, not multiple inheritance: one person can also have a profession subtype. Transactionally reject a reparent that violates descendants’ depth. Relationships may stay flat initially; no automatic relation-inheritance semantics.

**Relations.** Apply the same ID/definition/alias/status/evidence lifecycle. Add optional domain/range lists of accepted entity-type IDs as **lint hints**, allowing descendants; violations warn rather than discard facts. Keep `symmetric` and `inverse_id` nullable: unknown is not false. Default to no reverse materialization or inferred facts. Explicitly reviewed `related_to` can be symmetric; `owns` must not become symmetric. Inverse declarations must be reciprocal and endpoint-compatible. Defer transitivity, cardinality, disjointness, and rule chaining.

**Explainability.** Contract-first list/detail/proposal/decision APIs, then an agent read tool and explicit mutation tool using those APIs. Detail returns definition, examples, support sessions, assignment count, hierarchy, changes, and “why accepted.” Require preview/confirmation for merge, retire, and reparent. Emit proposal and decision events to the Timeline. A minimal registry UI can follow; API/tool inspection and correction are essential now. Retiring prevents new assignment but retains historical resolution.

### 3. Failure controls and the offline golden check

- **Explosion/singletons:** per-session proposal cap, distinct-session promotion, pending backlog, and a report of unused accepted types. Never auto-delete a rare but valuable user-approved type.
- **Synonym islands:** global alias uniqueness within kind, duplicate suggestions before promotion, explicit redirects; similarity alone never merges.
- **Cycles/inconsistent parents:** transactional ancestor checks, subtype counterexamples, bounded depth, and reviewed reparenting.
- **Over-specificity:** promotion must name a real retrieval question; compare descendant expansion with the seven-root baseline.
- **Prompt drift:** version registry/prompt/model, resolve aliases centrally, replay paraphrased sessions, and measure novel proposals per session.

Create **50 synthetic or explicitly curated, de-identified sessions**, with paraphrase/retry pairs, ambiguous predicates, deliberate synonyms, rare useful concepts, and malicious/conflicting type requests. Hand-label canonical assignments, allowed proposals, forbidden merges, and 20 retrieval questions. Offline CI replays frozen extraction JSON through production validation/promotion; no live LLM calls. Test cycle/alias/redirect invariants, retry idempotency, migration preservation, and provenance completeness. Report assignment precision/recall, duplicate-type rate, accepted singleton fraction, paraphrase stability, hierarchy violations, and retrieval precision/recall versus the seven-root baseline. Require zero invariant failures/forbidden merges and no retrieval regression; set semantic thresholds after measuring the baseline. Frozen outputs test governance, **not model quality**: separately score captured outputs whenever model/prompt changes.

## Ranked decisions

**D1 — Ontology-as-data**, because Ladybug tables should remain stable; reject table-per-type DDL churn.

**D2 — Stable IDs plus definitions**, because names change; reject string-only types and silent `other` fallback.

**D3 — Propose → verify → promote**, because extraction is not authority; reject immediate autonomous acceptance.

**D4 — Three-session eligibility plus override**, because recurring demand merits vocabulary; reject frequency-only correctness claims.

**D5 — Shallow single-parent taxonomy**, because operators can inspect it; reject DAG inheritance/reasoners for this slice.

**D6 — Conservative aliases with redirects**, because mistaken merges destroy distinctions; reject similarity-threshold auto-merging.

**D7 — Soft relation signatures**, because personal evidence is incomplete; reject hard domain/range rejection and inferred reverse edges.

**D8 — Retrieval-grounded offline evaluation**, because type count is not usefulness; reject “more types” and LLM self-scoring as success criteria.

## Contradictions, missing evidence, next step

No direct contradictory results found. Open typing favors coverage while governed vocabularies favor stability: a design tradeoff, not conflicting evidence. None of the retained studies establishes end-to-end benefit for a one-user personal graph; K=3, proposal caps, and depth limits are hypotheses. Source-check tooling returned passages but no semantic verdict; key claims were manually checked against fetched originals. Deprioritized large-model training and clustering as implementation choices, not as evidence. Next: curate the golden set and compare this registry design with the seven-root baseline before adding more semantics.
