# Spec Delta

## MODIFIED Requirements

### Requirement: Token limits derive from the selected model

The analyst's limits SHALL be the selected model's own: the context window resolves through one chain — the operator's `model_limits.yaml` entry (source `file`), the provider's own reported window (`ollama`), the model-metadata snapshot bound to the configured provider (`catalog`), the built-in local table (`table`), the snapshot's conservative cross-vendor limit (`catalog-min`), else 128,000 (`fallback`). The completion SHALL send `max_tokens` equal to the model's output limit when a bound snapshot match declares one, else equal to the window. The composed prompt SHALL be measured; per-kind packet caps shrink ONLY when it would exceed `window − 4,000`. No token knob is exposed.

#### Scenario: The window follows the resolution chain
- **WHEN** the analysis model has a window discovered from Ollama's `/api/show` (`*.context_length`), another has only a `model_limits.yaml` entry, a third only a bound snapshot match, a fourth only the built-in local table, a fifth only a cross-vendor snapshot match, and a sixth is unknown
- **THEN** their windows are the discovered value (source `ollama`), the file value (source `file`), the snapshot's value (source `catalog`), the table value (source `table`), the smallest published value (source `catalog-min`), and 128,000 (source `fallback`)

#### Scenario: The analyst asks for the full window
- **WHEN** an analysis call is made for a model with a 128,000 window and no declared output limit
- **THEN** the request carries `max_tokens: 128000` and every packet cap stays at its default

#### Scenario: The analyst asks for the declared max output
- **WHEN** an analysis call is made for a model whose bound snapshot match declares an output limit
- **THEN** the request carries that limit as `max_tokens` — not the context window — and the safety valve still measures against the window

#### Scenario: The safety valve fires only on a tiny window
- **WHEN** the composed prompt would exceed `window − 4,000`
- **THEN** the packet's per-kind caps shrink proportionally until it fits, the attempt proceeds, and the completed event reports that trimming fired

#### Scenario: A provider rejecting the full window still analyzes
- **WHEN** the provider rejects the request because of `max_tokens`
- **THEN** the same attempt is retried once without `max_tokens` before any failure is recorded

#### Scenario: The operator's word outranks the snapshot
- **WHEN** the operator's `model_limits.yaml` names the analysis model and the snapshot disagrees
- **THEN** the file's window is used (source `file`) and the snapshot's is not

### Requirement: Intent analysis precedes root runs

*(from add-intent-analysis — the analysis flow itself is reworked;
the pre-execution position, root-only scope, and non-fatal
degradation are unchanged.)*

The daemon SHALL analyze the goal before root research runs: a
deterministic router bypasses trivial goals, and otherwise ONE
packet-driven decision call classifies the goal (intent, complexity,
approach, ward recommendation, recommended skills/agents/MCPs) with
bounded latency. Analysis NEVER blocks or fails the run — degradation
is typed and carries its reason.

#### Scenario: The packet is host-authoritative and memory-ranked

- **WHEN** the analyzer builds its context
- **THEN** the prompt carries a catalog packet built from the live
  registry/index (skills, agents, MCPs, wards with names and
  descriptions), ordered by alaya memory recall and truncated per
  kind, with the user request embedded as escaped untrusted data

#### Scenario: Correction feedback, not blind retries

- **WHEN** the decision fails parsing or names resources absent from
  the packet
- **THEN** the retry prompt states the failure code and the fix and
  the analyzer re-asks (at most three attempts inside a 45-second
  deadline) before degrading typed

#### Scenario: Provider-aware completion parameters

- **WHEN** the analysis model's configured provider is bound to a
  catalog vendor that lists `low` among the model's accepted effort
  levels and the operator has set no `reasoning_effort`
- **THEN** the completion request carries `reasoning_effort: low`
  (analysis is a classification, not a reasoning task); when the model
  does not list `low`, or nothing is known about it, no effort is sent
  and the provider's default applies; an explicit operator setting is
  sent to every model as before

#### Scenario: Trivial goals still bypass
- **WHEN** the goal is conversational traffic (router bypass)
- **THEN** no analysis call runs and the event carries the bypass
  reason (unchanged)
