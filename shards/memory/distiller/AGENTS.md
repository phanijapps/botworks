# distiller

The evolution loop's write path: finished sessions from the
conversation store are distilled (LLM extraction through the provider
plane) into alaya through the trusted seam — `source: distiller`,
transcripts never persisted, re-runs idempotent (contribution identity).

## The extraction contract (knowledge-ontology)

The prompt is COMPOSED (`prompt.go`): the user's part (json >
distillation-prompt.md > the embedded default), then the server-owned
OUTPUT CONTRACT (authoritative — it supersedes an older override's
wording) and the registry snapshot (accepted entity types with
definitions, aliases, parents; the relation verbs; pending proposals with
their definitions, to be reused verbatim for a matching vote). The model
returns four arrays; entity types are the NAMES it used — alaya resolves
them (never a collapse). An undeclared type gets ONE correction completion
within the attempt (`CORRECTION:` naming the labels and the choices), then
a named failure. The whole session commits through `ApplyDistillation`
(the marker inside the transaction); the distiller's relationship endpoints
are the extraction's declared entities (no create-on-miss on this path).
Two different skips, two different outcomes: a relationship whose NAME is
not among the extraction's declared entities (or is malformed, or
self-referencing) is SKIPPED and reported in the outcome — the batch still
commits; a dangling ID reaching the driver (only possible through a
direct call, never the worker) fails the batch and the driver rolls back.
Every batch's account (refusals, caps, skips, votes, promotions) is logged
by `logBatch` — never silent. A failed attempt (malformed output, or an
undeclared type after the correction) counts toward the dead-letter limit
but stays retryable; the next pass's success replaces the marker.
Frozen governance fixtures: `testdata/ontology-governance.json`.

## Relationships (distill-relations)

The output contract's `relationships` carry `evidence_observations`
(ORIGINAL zero-based slots into the model's `observations`) and a `basis`
(`stated | implied | inferred`); the parser keeps the slots through the
cap and the compaction (`slotMap`: original → compacted, −1 for capped or
invalid) so a citation never points at the wrong record. `inferred` edges
are candidates (never written); a `stated`/`implied` edge without usable
evidence is skipped and reported by the service. The registry snapshot
lists accepted relation types WITH their definitions and pending
proposals of both kinds; the ONE correction is kinded (entity labels and
verbs, with the accepted lists; a retired verb says the user can accept
it again). Frozen: `testdata/relation-governance.json` —
`TestRelationGovernance` replays it through the real parse and the real
commit; the expectations are hand-adjudicated (edges, units, support,
basis, type status, reported lines).

## Boundaries

- Plugin-zone composition component: imports kernel seams
  (`zh/domain`, `shards/engine/store` via the cmd adapter,
  `shards/engine/providers` via the cmd adapter) AND the alaya public
  surface; nothing imports it but `cmd/zbotd`.
- alaya never imports the store; the store never imports alaya; the
  loop closes here.
- Checkpoint markers live in alaya's metadata (`distilled:<session>`),
  NOT in zbot.db (append-only, conversations only).
- Dead-letter after 3 failed extraction attempts (observable in logs).

## Entrypoints

- `distiller.New(alaya, source, llm, settings, log)` → `Run(ctx)` —
  serial background worker (5-minute ticker; one session at a time).
- `distiller.FileSettings{Dir}` — reads daemon-managed
  `distillation.json` + `distillation-prompt.md` overrides each pass.

## Testing

`go test ./distiller/` — fake alaya (OpenInMemory), fake LLM, fake
source; no network, no disk (temp dirs only).
