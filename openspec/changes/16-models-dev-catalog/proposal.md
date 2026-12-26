# Proposal

## Why

Karta learns what a model *is* from facts that were web-searched by hand
and frozen into code. They are stale, incomplete, and one of them is
keyed on the wrong thing. Measured on `main` @ `b122d92`:

| What a model is | Today | Source | Measured |
|---|---|---|---|
| which models a credential can use | `GET {base_url}/models` per configured provider | the provider | z.ai: **12** discovered; OpenRouter: 427; Ollama: 22 — the operator has used **2** of 461 |
| a local model's context window | Ollama `POST /api/show` | the running binary | works (`glm-5.3:cloud` → 1,048,576; `qwen3:32b` → 40,960) |
| a cloud model's context window | `builtinLimits` — **28 rows**, longest prefix, written by hand | comments citing vendor pages | 15 name z.ai models: 5 exact, 9 off by rounding, **1 materially wrong** — `glm-4.7-flash`: table 131,072 ("NOT 200K like its siblings"), z.ai publishes **202,752** |
| max output tokens | nowhere — the intent analyst sends the **context** window as `max_tokens` and retries without it when rejected | — | — |
| tool-call support | Ollama's `capabilities` only | — | unknown for every non-Ollama model |
| whether a model accepts a reasoning effort, and which levels | `lowEffortReasoning`: `provider == "zai" && model starts with "glm-5.3"` — the operator-chosen provider *name*; agents declare `reasoning_effort` from a fixed enum | a web search, once | models.dev: `zai/glm-5.3` accepts `low/high/max` — **no `medium`**; `glm-4.5` is toggle-only; `gpt-5.4-pro` has no `low` |

[models.dev](https://models.dev) is a public catalog of exactly this —
328 vendors, 9,915 models, each with `limit.context`, `limit.output`,
`tool_call`, `reasoning`, `reasoning_options`, `modalities`, `cost`,
`family`, `release_date` (6.8 MB JSON, fetched 2026-12-07). The Freehand
review recommends it as an optional, explicitly refreshed, locally cached
snapshot, keyed by provider identity plus exact model ID — never as proof
of access.

## What Changes

- **A pinned snapshot ships in the binary** (trimmed, gzipped, 303 KB;
  raw 6.79 MB → trimmed 3.20 MB), generated reproducibly from a recorded
  `models.dev/api.json` with its sha256, fetch time and counts — pinned
  the way `third_party/` is, followed by tests the way the ORT pin is.
- **The hand table is replaced where the catalog can answer.** Of
  its 28 rows, 19 name models the catalog answers (all 15 z.ai rows
  among them); they go. The **9 rows the catalog cannot answer stay**
  (the local families and embedding models — plus `nomic-embed-text`,
  which the catalog has only as a cross match below the run floor), and
  a guard test keeps the residual table to ids the catalog cannot
  resolve.
- **A discovered model's metadata is qualified by its configured
  provider's binding first.** A *catalog vendor* is the catalog's entry
  for a service (its whole offering — a dictionary, never a menu). A
  *configured provider* binds to vendors by its exact base URL, then by
  host (loopback and private hosts never bind), or by an explicit
  `catalog:` field. A bound match carries full metadata; a cross-vendor
  match carries only the smallest limits and no tool support; every
  result names its scope — `bound`, `cross` or `unknown`.
- **The facts are carried, not yet routed on.** A catalogued model gains
  its catalog context, output limit, tool-call support, reasoning support
  and accepted effort levels — derived at read time, never stored.
  Nothing in routing changes in this change: every non-Ollama entry has
  an empty endpoint fingerprint today and is excluded from every routing
  surface before tools are even consulted, and the analyst's candidate
  menu holds 32 slots ordered by tier then `provider/id` — making 427
  OpenRouter ids eligible would evict the operator's own z.ai models.
  Eligibility lands with the **per-provider model selection**, the next
  change.
- **The window chain gains two steps and names them**: operator file →
  provider-reported → **catalog** (bound) → residual local table →
  **catalog-min** (cross: the smallest limit among vendors publishing
  that exact id) → fallback. A cross minimum too small to fit the
  reserve is treated as unknown rather than failing the run.
  `WindowSource` grows by `catalog` and `catalog-min`.
- **Reasoning effort becomes data (E1).** The analyst's default `low`
  is sent when the bound model lists `low` (the operator's setting still
  wins; an unknown model keeps the provider default); the hand-coded
  `zai`/`glm-5.3` rule is deleted. An agent whose pinned model does not
  list its declared `reasoning_effort` gets a load warning; the enum is
  not widened.
- **The max output becomes real (E2).** The intent analyst asks for
  `max_tokens` equal to the bound model's output limit when the catalog
  knows it, else the window as today; the retry-without-it path stays.
- **An explicit, opt-in refresh**: `POST /api/models/catalog/refresh`
  fetches the configured URL (https required; no redirects), validates,
  and caches the trimmed document with provenance under
  `~/.zbot/data/cache/`. No other outbound request exists; an empty URL
  removes the endpoint. This is a named exception to the local-first
  constitution and amends it, citing the test that holds it.
- `/api/models` and the per-provider model list carry the output limit,
  tools, reasoning, scope and source per model, and the snapshot's
  provenance; `Provider` carries `catalog`. Settings shows provenance,
  staleness, a Refresh action and per-model source labels (and stops
  saying "32k fallback" — the fallback is 128,000). The hand-rolled
  model-catalog client in the UI is replaced by the generated one.
- The `intent-analysis` spec's fallback number is corrected to what the
  code does (128,000, not 32,000), and three inline `window_source` enums
  that lack `file` — which the handler already emits — reference the
  shared `WindowSource`.

**Not changed, by evidence:** live availability discovery (the catalog
lists 21 z.ai models where the plan discovers 12) and Ollama's
`/api/show` (the running binary's own limit; `ollama` is not a catalog
vendor). **Deferred to the next change:** a per-provider `models:`
selection and, with it, eligibility of non-Ollama models for routing.

## Capabilities

### New Capabilities
- `model-metadata`: the pinned public model-metadata snapshot (what a
  model *is*) — how it is bundled, refreshed, validated, given
  provenance, and how a discovered model is qualified against it through
  its configured provider's binding.

### Modified Capabilities
- `model-catalog`: catalog entries carry the metadata resolved for them
  and its scope (derived at every read, not persisted); the listing and
  the per-provider list carry it with its source; the manual-refresh
  rule names the one explicit outbound request.
- `model-providers`: a configured provider MAY declare `catalog:` — the
  catalog vendor it binds to.
- `intent-analysis`: the window chain gains the catalog steps; the
  analyst's default effort and its `max_tokens` follow the bound model's
  declared facts.
- `config-registry`: an agent's `reasoning_effort` its pinned model does
  not list is a load warning.
- `settings-shell`: the Providers section shows metadata provenance,
  staleness, the explicit refresh, and each model's window source.

## Impact

Every place a model fact comes from or lands is listed, with its change,
in [impact-map.md](impact-map.md). In short: **new**
`shards/engine/modelsdev` (stdlib-only) + `cmd/bundle` + the committed
bundle; `shards/engine/providers` (chain, residual table, enrichment,
snapshot activation), `shards/engine/config` (`catalog:`,
`model_catalog.url`), `shards/engine/intent` (effort, `max_tokens`),
`shards/engine/registry` (effort warning seam), `zh/domain` (window
source constants); `daemon/server` (refresh endpoint, listing) —
**contract change** (`CONTRACT_CHANGE=1`): `WindowSource`, `ModelEntry`,
`Model`, `ModelCatalog`, `Provider.catalog`, the refresh operation, three
inline enums; `agent-jk/ui` Settings; **constitution**: rule 1 gains
scoped exception (c).
