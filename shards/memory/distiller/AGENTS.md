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
them (never a collapse). **Decoding is lenient, item by item** (`decode.go` — the
item-by-item JSON read; `coerce.go` — each field whatever shape the model
used; `extract.go` keeps the entry and the transcript, A1): the four arrays decode as `[]json.RawMessage` and each item alone — a
malformed item drops THAT item and is reported in a note (`observation 17:
content was an object; took "text"`), never the batch. Coercions: an
object-valued `content` → the longest string under the content keys; an
array → joined; a string `tags`/`confidence`/`evidence_observations` →
read; `[null]` stays UNUSABLE (−1), never slot 0 (`relation-governance.json`
case 11 freezes it). The one whole-document failure left is a reply that
is not the JSON object — it gets ONE corrective completion quoting the path
(A2), then the attempt fails. The distiller asks for JSON mode when its
LLMCaller can (`CompleteJSON`; the daemon adapter sends `response_format:
json_object` and retries without it on a `4xx`). A failed attempt's marker
records WHY (`Reason`, `ErrorCode` — A3; `MarkDistillationFailure`), so the
health surface can show it. An undeclared type gets ONE correction completion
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
Frozen governance fixtures: `testdata/ontology-governance.json` and
`testdata/relation-governance.json` — both replay through the real (lenient)
parse; the live failure shape (`observations[14].content` as an object) is a
test (`extract_lenient_test.go`).

## Trace and validity (A6, X3)

The transcript renders `[seq] ROLE: content` (the store's message seq);
the contract asks for `message` (the seq an observation restates) and
`valid_from` (a year, a month or a day). The lenient decode carries both
(a non-integer `message` is ignored and noted); the service puts the seq
on the record's provenance and the parsed validity on the record.

## Signatures in the prompt (B6)

Each accepted verb carries its signature from the registry snapshot:
`member_of — X is a member of the group Y. [person|organization →
organization]`. The service's gate checks a relationship's endpoints
against it and records a violation at the implied basis, reported.

## Examples in the contract (B7)

The output contract carries one worked transcript with three GOOD
relationships (stated with a naming citation, implied, inferred) and two
REJECTED ones (a citation naming neither endpoint; a stated edge with no
citation), and the rule the ontology states: `related_to` is a choice,
never a fallback. Models follow examples better than prose rules.

## Relationships (distill-relations)

The output contract's `relationships` carry `evidence_observations`
(ORIGINAL zero-based slots into the model's `observations`) and a `basis`
(`stated | implied | inferred`); the parser keeps the slots through the
cap and the compaction (`slotMap`: original → compacted, −1 for capped or
invalid) so a citation never points at the wrong record. `inferred` edges
are CANDIDATES — recorded at 0.5 since knowledge-graph B10 (never a fact;
hidden from the main reads until corroborated; `relation-governance.json`
case 2 re-adjudicated); a `stated`/`implied` edge without usable evidence
is skipped and reported by the service. Since knowledge-graph
B8/B9 the service's gate resolves an endpoint the extraction did not
declare against the store (an exact name or alias of a known, accepted,
non-omitted entity — reported `endpoint resolved to a known entity`; door
4 used to drop it and leave entities isolated) and verifies a citation
by CONTENT (`relationship_quality.go`): an observation naming neither
endpoint is not evidence; a MISCOUNTED integer citation is rescued by the
observation naming both endpoints at the implied basis; no citation at
all, or a garbage one (`[null]`), never is. Case 6 of
`relation-governance.json` is re-adjudicated under B8. The registry snapshot
lists accepted relation types WITH their definitions and pending
proposals of both kinds; the ONE correction is kinded (entity labels and
verbs, with the accepted lists; a retired verb says the user can accept
it again). Frozen: `testdata/relation-governance.json` —
`TestRelationGovernance` replays it through the real parse and the real
commit; the expectations are hand-adjudicated (edges, units, support,
basis, type status, reported lines).

## Boundaries

- A composition component over two seams it owns — `SessionSource` and
  `LLMCaller` — which the composition root (`daemon/boot`: `storeSource`
  over `engines/einohand/lib/store`, `llmCaller` over `lib/providers`)
  implements; and over the alaya public surface (`zh/domain`). Nothing
  below the daemon imports it.
- alaya never imports the store; the store never imports alaya; the
  loop closes here.
- Checkpoint markers live in alaya's metadata (`distilled:<session>`),
  NOT in zbot.db (append-only, conversations only).
- Alaya's "already distilled" conflict (`ErrConflict` — the only one the apply path
  raises) is a SUCCESS for the pass, said so in the log, never an attempt:
  `failAttempt` would write a retry marker over the done one and dead-letter
  a finished session (live: `attempt 1: session … is already distilled`). How
  the pass's marker snapshot and alaya's marker came to disagree for that
  session is NOT established — the re-queue route writes before it kicks,
  `ListSessions` yields one row per session, and every live marker decodes.
  The handling is right either way: alaya holding the distillation IS done.
- A dead letter whose SESSION no longer exists has nothing to retry: the
  retry route refuses it (`session_gone`) and leaves its marker — and the
  health surface would carry it forever. `dismiss_gone` on the same route
  clears those markers (the re-queue's clear IS the dismissal: a cleared
  marker cannot re-distil a session the source does not hold), reports
  `dismissed`, emits `distillation_dismiss_gone`, and does not wake the
  worker. The health card counts gone apart from recoverable and offers
  "Clear N gone".

- Dead-letter after 3 failed extraction attempts (observable in logs AND in
  the marker's `reason`). The caps the parser enforces (20 / 20 / 20) are
  stated in the output contract.

## Entrypoints

- `distiller.New(alaya, source, llm, settings, log)` → `Run(ctx)` —
  serial background worker (5-minute ticker; one session at a time), also
  woken by `Kick()` (at most once a minute — the operator's re-queue, A4).
  `LastPass()` reports the last cycle's tally (in memory only).
- `SessionSource.FinishedSessions(ctx, limit, skip)` — the distiller passes
  its terminal-marker rule as `skip` (a success or a dead-letter), so the
  source looks PAST the skipped sessions and an unprocessed one is reached
  however many sit above it (A5; the boot adapter examines up to 500).
- `distiller.FileSettings{Dir}` — reads daemon-managed
  `distillation.json` + `distillation-prompt.md` overrides each pass.

## Testing

`go test ./distiller/` — fake alaya (OpenInMemory), fake LLM, fake
source; no network, no disk (temp dirs only).
