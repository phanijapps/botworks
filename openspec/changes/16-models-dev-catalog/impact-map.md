# Impact map — 16-models-dev-catalog

Where Karta's model facts come from today, every place that consumes
them, and what the change touches. Read with proposal.md (why) and
design.md (how). Paths are from the repo root; `~/.zbot` is the
operator's home. Measured on `main` @ `b122d92`, 2026-12-07; revised
after the review round (findings verified by running).

## Vocabulary

- **Catalog vendor** — one entry of models.dev: a service's whole
  offering (hypothetically 10,000 models). A dictionary; never a menu.
- **Configured provider** — Karta's provider record (`name`, `type`,
  `base_url`, credential, `locality`; `catalog:` after this change).
- **Endpoint listing** — what `GET {base_url}/models` returns for a
  credential. For this operator: 461 (z.ai 12, OpenRouter 427, Ollama
  22).
- **Operator selection** — the models actually used. Measured: **2**
  (`zai/glm-5.3`, `zai/glm-5.3-flash`). Not recorded by the product
  today; the next change.
- **Scope** of a model's metadata — `bound` (inside the configured
  provider's binding), `cross` (any vendor, conservative), `unknown`.

## 0. The facts, in one table

| Fact | Where it comes from today | Web-searched by hand? | Under 16 |
|---|---|---|---|
| Which models a credential can use | `GET {base}/models` per configured provider | no | **kept** — a catalog cannot know a plan (12 discovered vs 21 listed on z.ai) |
| A local model's context window | Ollama `POST /api/show` | no | **kept** — first after the operator's file (`glm-5.3:cloud` → 1,048,576; `qwen3:32b` → 40,960, measured) |
| A cloud model's context window (the "min tokens") | `builtinLimits` in `shards/engine/providers/limits.go` — 28 rows, longest prefix, comments citing vendor pages | **yes** | **replaced** where the snapshot can answer (19 rows); 9 stay (8 the catalog lacks + `nomic-embed-text`, whose only match is below the run floor) |
| The operator's own override | `~/.zbot/config/providers/model_limits.yaml` | the operator's | **kept** — first word |
| Max output tokens (the "max tokens") | nowhere — the intent analyst sends the *context window* as `max_tokens` and retries without it on rejection | — | **replaced** (E2): the analyst asks for the bound model's output limit, else the window |
| Output reserve (the engine's) | file's `reserve_output`, else 64,000 | — | unchanged — a different quantity |
| Tool-call support | Ollama's `capabilities` only | — | **carried** as a fact for bound matches; **not** a routing input (see §3) |
| Locality tier (local/cloud) | Ollama remote metadata + endpoint; the operator's `locality` | the operator's | **unchanged by design** — never from the snapshot |
| The model emits reasoning | read from the stream (`reasoning_content`) | no | unchanged |
| The model accepts a reasoning effort, and which levels | `lowEffortReasoning` hard-codes `provider == "zai" && glm-5.3*`; agents declare `reasoning_effort` from a fixed enum | **yes** | **replaced** (E1): from the bound match; a load warning for an agent effort the pinned model does not list |
| Name, family, modalities, cost, release date | nowhere | — | in the snapshot; unused for now |

## 1. Sources

| Path | Role | Under 16 |
|---|---|---|
| `shards/engine/providers/limits.go` — `builtinLimits` | the hand table: 28 rows | → 9 residual rows (`qwen3.5:397b`, `gpt-oss`, `llama3.1`, `llama3.2`, `qwen3:32b`, `bge-large`, `mxbai-embed-large`, `nomic-embed-text`, `snowflake-arctic-embed`); guards: no residual id in the snapshot; every id a removed prefix covered still resolves |
| `shards/engine/providers/limits.go` — `Resolve`, `ResolveWindow`, `WindowSource` | the ONE chain: file → ollama → table → fallback | → file → ollama → **catalog** → table → **catalog-min** → fallback; two enum values; a cross minimum below 72,000 is unknown |
| `shards/engine/providers/ollama.go` — `DiscoverWindows` | Ollama window, tools, tier, **the only place `ProviderFingerprint` is stamped** | unchanged |
| `shards/engine/providers/client.go` — `ListModels` | availability | unchanged |
| `shards/engine/intent/analyzer.go` — `lowEffortReasoning`, `withMaxTokens` | "z.ai glm-5.3* accepts `low`" keyed on the operator-chosen provider *name*; `max_tokens` = the context window | **E1**: deleted; effort from the bound match. **E2**: `max_tokens` = the bound output limit, else the window |
| `shards/engine/registry/agents.go` — `ReasoningEffort`, `MaxOutputTokens` | per-agent declarations (enum low\|medium\|high\|none) | enum unchanged; a declared effort the pinned model does not list is a **load warning** (computed in `daemon/boot`) |
| `~/.zbot/config/providers/model_limits.yaml` | the operator's table; its header documents the *old* chain (donor-era text; nothing seeds it now) | kept; an upgrade note for the header |
| **new** `shards/engine/modelsdev` (+ `bundle/`, `cmd/bundle`) | the pinned snapshot, binding, lookup, the refresh, the cache | added |
| **new** `~/.zbot/data/cache/model_catalog.json` | the refreshed snapshot (derived cache, with provenance) | added |

## 2. The window and every place it lands

```
providers.Resolve / ResolveWindow            ← the one chain (limits.go)
│
├─ modelrouting.ModelInputBudget  (modelrouting/budget.go)
│    window − reserve → the engine's InputBudget   (a window under 72,000 FAILS the run — hence the cross floor)
│    └─ eino.Adapter.InputBudget  (eino/contextbudget.go)
│         ├─ eino/request_budget.go   over-budget preflight; compaction target = 70 % of the budget
│         ├─ eino/adkrun.go           the budget asked once per run; a config error fails the run here
│         └─ compaction.Service       (compaction/compaction.go) — the summarizer preflights the same budget
│              wired in daemon/boot: boot.go, session_state_wiring.go (wireCompactor),
│              session_eviction.go, evidence_review.go (inputBudget per candidate)
│
├─ daemon/boot/analyst.go  analysisWindow → intent.Analyzer.Window (+ EffortLevels, OutputLimit: E1/E2)
│    └─ shards/engine/intent/analyzer.go   max_tokens = output limit (bound) else the window;
│                                          valve at window − 4,000; one retry without max_tokens
│         wired in daemon/boot/intentwiring.go
│
├─ daemon/server/intent_handlers.go   effective settings: context_window + window_source
│    └─ UI  features/settings/advanced/IntentAnalysisCard.svelte  sourceLabel()
│         (today: no `file` case; the fallback label says "32k" — the code's is 128,000)
│
└─ daemon/server/models_handlers.go   GET /api/models and the per-provider list
     └─ UI  ModelPicker.svelte (ids only) · Providers.svelte (labels after this change)
        CLI  agent-jk/cmd/zbot/api.go FirstModel (first provider/model)
```

**So the number a model resolves to decides when Karta compacts and when
it refuses a request.** That is why the configured provider's binding
(design D4) is the core of the change, and why a cross-vendor minimum is
floored.

Not connected today: `daemon/chat/chat.go` bounds chat history by
`HistoryBound = 200` **rows**, not by any model window. Adjacent; its
own change.

## 3. Catalog readers — and why nothing routes differently after 16

```
providers.Catalog  — Snapshot / WithSnapshot / Lookup / ModelOrID   (+ the Enrich hook, applied under the lock)
│
├─ modelrouting/catalog_policy.go
│    IntentModelCatalog      skips entries with an EMPTY fingerprint (catalog_policy.go:57)
│    boundModel               requires a non-empty fingerprint equal to the current endpoint's (:225-227)
│    ModelProposalValidator   → "not in provider catalog" for a non-Ollama model — BEFORE the tools check
│    ResolvedModelTier        tier: provider report / operator — never the snapshot
├─ modelrouting/fallback.go (:30, :65, :71), preference.go (:49), restricted.go (:25)   the same fingerprint gate
├─ daemon/boot/evidence_review.go   reviewer candidates: the same gate (:35)
├─ daemon/boot/session_eviction.go  catalog.WithSnapshot
└─ shards/engine/store/catalog.go   persisted rows — unchanged; enrichment is derived at read
```

Measured: `ProviderFingerprint` is stamped in exactly one production
place, the Ollama branch (`ollama.go:59`), so **every non-Ollama entry
has an empty fingerprint and is excluded from every routing surface
today**. The analyst's packet holds 32 model slots (`intent/packet.go:19`)
ordered by tier then `provider/id` as a string — making 427 OpenRouter
ids eligible would sort `openrouter/…` ahead of `zai/…` and evict the
operator's own models. So 16 **sets no routing input** (design D7): the
snapshot's tool and reasoning facts ride the model and the API; they
change no candidate list. A test pins the refusal as it stands.

Eligibility is the **per-provider model selection** change: the
configured provider names the models it offers; those are the candidates.

## 4. Reasoning is three different things

| | What | Where | Under 16 |
|---|---|---|---|
| a | the model **emits** reasoning | `providers/chat.go` (`ReasoningContent`) → `messages.reasoning` → `Chat.svelte` Thinking block | unchanged (model-agnostic) |
| b | the model **accepts an effort**, and which levels | `intent/analyzer.go:124` (the `zai`-name rule); `registry/agents.go` enum + validation; agent files (`reasoning_effort:`); `eino/contextbudget.go` `DefaultEffortOption`; `eino/adapter.go`, `delegation.go`, `mw_usage.go`; `daemon/boot/serve.go` | **E1** — the rule becomes data; the rest unchanged |
| c | reasoning-token **accounting** | `eino/mw_usage.go` | unchanged |

Measured in the snapshot (`reasoning_options`): `zai/glm-5.3` and
`zai/glm-5.3-flash` accept `low/high/max` (no `medium`); `zai/glm-4.5`
is toggle-only; `openai/gpt-5.4-pro` `medium/high/xhigh` (no `low`);
1,836 models declare none. An agent pinned to `glm-5.3` with
`reasoning_effort: medium` is sending a level the model does not list —
after 16, a load warning says so.

## 5. "Max tokens" today

- Nobody knows it. `intent/analyzer.go` sends `max_tokens` equal to the
  **context** window — the wrong quantity — and survives by retrying
  without it when the provider objects (`MaxTokensDropped`).
- Agents may declare `max_output_tokens` — opt-in; unchanged.
- **E2**: the analyst asks for the bound model's output limit when the
  snapshot declares it (131,072 for both models the operator uses), else
  the window. The engine's reserve is untouched (design D8).

## 6. Surfaces

| Surface | File | Change |
|---|---|---|
| Contract | `contracts/openapi.yaml` — `WindowSource`; **three inline `enum: [ollama, table, fallback]` copies in the `IntentAnalysis*` schemas (they lack `file`, which the handler already emits) → `$ref`**; `ModelEntry` (+ its description), `Model` (the per-provider list), `ModelCatalog`, `Provider` + `ProviderPatch` (`catalog`); the refresh operation; a conformance scenario | two enum values; the fields; provenance; `catalog:`; the operation |
| Settings · Providers | `features/settings/Providers.svelte` | the Model metadata block (provenance, stale marker on last check, Refresh, outcome); per-model labels from the per-provider list |
| Settings · Intent analysis | `features/settings/advanced/IntentAnalysisCard.svelte` | `sourceLabel()` gains `file`, `catalog`, `catalog-min`; **its fallback label says "32k fallback" — the code's fallback is 128,000** |
| Shared client | `shared/api/client.ts` — hand-rolled `getModelCatalog()` + `ModelCatalog` type beside the generated `getModels()` (against `agent-jk/ui/AGENTS.md`: no hand-rolled fetch; its comment says "32k fallback") | deleted for the generated client |
| Chat | `entities/timeline-event/analysisText.ts`, `Chat.svelte` analysis line | window text only; unchanged |
| Header picker | `shared/ui/ModelPicker.svelte` | ids only |
| CLI | `agent-jk/cmd/zbot/api.go` | `FirstModel` reads the listing; unchanged |
| Operator home | `~/.zbot/config/providers/model_limits.yaml` (header), `~/.zbot/agents/*.md` (`reasoning_effort`), `~/.zbot/config/intent-analysis.json` | the file's header goes stale (upgrade note); an agent effort not listed → a warning |

## 7. Records

| Kind | Items |
|---|---|
| Specs (MODIFIED in 16) | `model-catalog` (3), `model-providers` (1), `intent-analysis` (2 — the chain and the analyst's max output; the effort scenario), `settings-shell` (1), `config-registry` (1 — the effort warning). All eight carried whole: every original scenario kept (checked by script) |
| Specs (ADDED) | `model-metadata` |
| Specs stating "the budget" without its source — **unchanged** | `agent-engine`, `simple-chat` |
| Constitution | rule 1, scoped exception (c), ending with the test that enforces it; Repository Map engine line |
| `AGENTS.md` | root; `shards/engine` (package table); `shards/engine/providers`; **new** `modelsdev`; `config`; `modelrouting`; `intent` (states the effort rule and "→ limits table → 32k … max_tokens = window"); `registry`; `daemon/boot` (`analysisWindow`); `daemon/server` |
| `zh/domain` | `IntentWindowSource` constants hold `ollama`/`table`/`fallback` — no `file` today; gain `file`, `catalog`, `catalog-min`; the chain comment |
| Docs | `docs/product/product-context.md`; `docs/architecture/intent-analysis-enhancement-plan.md` (token limits) |
| Tests that pin the old chain or rows | `shards/engine/providers/{limits,catalog,ollama,providers,names}_test.go`; `store/catalog_test.go`; `intent/{analyst,wrapper,limits,analysis,packet}_test.go`; `compaction_test.go`; `daemon/server/{server,crud,intent_handlers,distillation_handlers}_test.go`; the existing `catalog_policy_test.go` **stamps a fingerprint on every model** — simulating what production does only for Ollama |
| Gates | 500-LOC on every `modelsdev/*.go` and `cmd/bundle/main.go`; rule 2.2 (the generator takes no `context`); AGENTS.md coverage (rule 5.2); contract drift (`CONTRACT_CHANGE=1`); `task verify` |

## 8. Not impacted — said explicitly

Provider discovery and credentials; Ollama's `/api/show`; locality and
`prefer_tier`; **routing eligibility and every candidate list**; the
stream's reasoning capture and the Thinking UI; the SQLite
`model_catalog` rows (no migration); distillation (no window use);
research/wards/chat tool planes.

## 9. What a user would notice after 16

| Where | Before | After |
|---|---|---|
| z.ai `glm-4.7-flash` | window 131,072 (hand row, stale) | 202,752 (z.ai's published limit) |
| z.ai `glm-5.x` | 1,048,576 (OpenRouter's number) | 1,000,000 (z.ai's) — −4.6 % |
| Intent analysis, request | `max_tokens` = the context window; `reasoning_effort: low` only because the provider is *named* `zai` | `max_tokens` = 131,072 (the declared max output); `low` because the bound model lists it |
| Intent analysis, card | source "limits table" / "unknown" for a file entry / "32k fallback" | "models.dev (z.ai)" / "your model_limits.yaml" / "128k fallback" |
| Settings · Providers | model ids after a connection test | each with its window and source; the snapshot's provenance; Refresh |
| an unbound provider's `glm-5.3` | 1,048,576 (hand row applied to any provider) | 131,072, labelled `catalog-min`, hint to pin — the one number that gets smaller, and only for a provider nobody bound |
| routing, the analyst's model menu | as today | **as today** — by decision |

## 10. Decisions taken after the review round

- **E1 and E2 are in 16** — they are the "reasoning" and "max tokens" in
  the operator's definition of *replace*, they delete a rule keyed on a
  provider's name, and they correct a wrong quantity.
- **A per-provider `models:` selection is the next change**, with
  routing eligibility — by the evidence in §3 (the fingerprint gate and
  the 32-slot menu). Until then the snapshot's tool facts are carried
  and shown, nothing more.
