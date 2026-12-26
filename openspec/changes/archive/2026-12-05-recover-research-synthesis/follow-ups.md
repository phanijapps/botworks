# TODO: Discover token limits per routed model

- [ ] Find the total context window, maximum input tokens, and maximum output tokens for each configured provider/model route. Prefer provider or deployment metadata. When fields are absent, a future research agent may use web search to locate official provider documentation and return exact model IDs, values, source URLs, and dates. Do not infer output limits from context size or reuse limits just because two providers share a model name.
- [ ] Cache discovered values with provenance, refresh time, and explicit unknowns. Starting evidence: Ollama exposes context metadata for some routes, including `glm-5.3-flash:cloud` at 1,048,576; the current Z.ai catalog exposes IDs but no limits. [Z.ai's GLM-5.3-Flash documentation](https://docs.z.ai/guides/vlm/glm-5.3-flash.md) lists a 1M context window and 128K maximum output.
- [ ] Expose independent user ceilings `max_input_tokens: 256000` and `max_output_tokens: 128000`. Resolve against the actual routed model for parent, delegate, and summarizer calls; enforce both limits and any shared-window constraint without asking the user to calculate a combined budget. Keep compaction active at a lower input threshold regardless of model window size.
- [ ] Verify a run using two differently sized models. Assert each request gets the right limits and output cap, compaction runs before the ceiling, and recovery does not repeat completed tools.

## Resolution 2026-12-01: "limit 1" failure

Operator set `max_context_tokens: 256000`, `reserve_output_tokens: 128000` (sum 384K). The budget formula is `min(window, max_context) − reserve`. The built-in table in `backend/internal/providers/limits.go` had `glm-5.3 → 128000` — the **output** cap recorded as the **window** — so `128000 − 128000 = 0`, clamped to `max(1, 0) = 1`, and every request failed `model input budget exceeded … limit 1` on a 1-message session.

Verified against Z.ai model cards and the AWS Bedrock card: **context 1,048,576 (1M), max output 131,072 (128K)** for GLM‑5.3, ‑5.3‑Flash and FlashX. Table corrected to `1048576`; tests that pinned the wrong number updated; regression `TestModelInputBudgetReserveLeavesUsableBudget` asserts a 128000 reserve leaves 128000 input under a 256000 cap. With the fix, the operator's config yields input budget **128,000** — independent of the output reserve, as intended.

Still open from the original TODO: provider-backed discovery so a Z.ai catalog entry (`context_window: null`) does not depend on a hand-maintained table; the table remains the source for Z.ai until then.

## Resolution 2026-12-01 (second pass): one rule, the file first

Operator decision: **model_limits.yaml → provider → built-in table → 128000, minus a 64000 reserve (or the entry's own)**. `config.yaml`'s `max_context_tokens`/`reserve_output_tokens` are deprecated and ignored (warned at load, never fatal). A file entry may be a bare window or `{window, reserve_output}`. A window that cannot fit the reserve is a **named configuration error** at run start, never a clamp to 1. `/api/models` now reports `effective_window`, `window_source` (ollama|file|table|fallback) and `input_budget` per model. Seeded `~/.zbot/config/providers/model_limits.yaml` with `qwen3:32b: {window: 40960, reserve_output: 8192}` — its 40960 window could not fit the 64K default (the same class of failure as "limit 1", on a different model). All chat models resolve to a usable budget; the four embedding models legitimately show 0 (no chat loop). Contract 0.9.0 fields added contract-first, zero codegen drift.

Still open: provider-backed discovery so Z.ai's `context_window: null` does not depend on the table; until then the cited table is the source for Z.ai.
