# modelrouting

The model-selection policy domain: which model may run for a given agent
and purpose, under what locality constraint, with what input budget — and
how a run falls back when the chosen model is not admissible.

Moved verbatim out of `cmd/zbotd` (six files, ~530 lines) where it lived
untested behind `main`'s package boundary. It is POLICY, not wiring: every
function is pure over `(providers.Catalog, providers.Store)` and returns a
func the engine or the intent router calls back.

- `cheapest.go` — `CheapestConfigured`: the model a small background job
  uses (the skill index's semantic fields, 35b): an operator's override, else
  a local-tier model (free, the smallest window), else the lowest input
  price the model-metadata snapshot publishes (`catalogPrice`, through the
  provider's binding). Only the current configuration's catalog entries
  qualify — an unstamped entry under the provider it is listed with (the
  analyst's tool gate below is the stricter rule, and stays); an embedding
  model never wins.
- `catalog_policy.go` — `ModelProposalValidator`,
  `PreferredModelValidator` and `PinnedModelPolicy` (fail-closed
  admission: "a pin cannot raise a local selection to cloud") and
  `ResolvedModelTier` and friends. Since 38b (the analyst left) these —
  with `RestrictedModelAdmission` and `LocalModelFallback` — have no
  production caller; tests keep them honest for the agents work ahead
  (F7); `IntentModelCatalog`, the analyst's menu, is gone.
  Every surface here is gated on a non-empty endpoint
  fingerprint, which only Ollama's report stamps — so a model on a
  non-Ollama provider is excluded before tools are consulted. The
  model-metadata snapshot's tool and reasoning facts ride the catalog
  entries (`Model.Catalog*`) but are NOT routing inputs:
  `TestANonOllamaModelIsStillRefusedUntilSelectionLands` pins that until
  the per-provider model selection exists (the analyst's packet holds 32
  model slots ordered by tier then `provider/id`; 427 OpenRouter ids
  would evict the operator's own), and `TestTierNeverComesFromTheSnapshot`
  that locality never comes from the snapshot.
- `restricted.go` — `RestrictedModelAdmission`: the per-call locality
  barrier, snapshot before inference and again before accepting the result.
- `fallback.go` — `LocalModelFallback`: pick and admit an eligible local
  model when the assigned one is refused.
- `preference.go`, `budget.go`, `execution.go` — operator preference
  validator, the input-budget rule (window − reserve, never a silent clamp),
  and goal-execution defaults.
- `localpolicy.go` — the SESSION/WARD half of the same rule: `WardLocalOnly`
  (a session bound to a local-only ward is tainted so), `ChatLocalModelPolicy`
  (a local-only session may only run a KNOWN local model), and the ward /
  memory tool guards (`NewWardGuard`, `NewMemoryGuard`) that enforce it on
  the chat tool plane. Moved from cmd/zbotd's chat_local_policy.go and
  researchpath.go with its tests.

**Engine-agnostic by design.** `Admission`, `Fallback` and `InputBudget`
(`types.go`) are plain func types identical to the engine adapter's named
types; the composition root converts at the call site. Routing policy must
never know which engine runs it.

Fail-closed is the house rule: an unknown capability or locality is a
refusal, never a silent default.

Tests live with the logic they test (`*_test.go`, moved from `cmd/zbotd`).
Every `providers.Store` a test opens is closed in `t.Cleanup` — the store
holds an inotify instance and the kernel caps them at 128 per user.
