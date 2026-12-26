## Context

The current adapter takes the child allowlist directly from registry frontmatter. A missing `tools` list disables that filter, while `tools: []` explicitly disables tools. The tool plane assembles builtins, ward tools and live MCP tools; admission must distinguish actual availability from the names advertised in prompts. Delegations already persist bounded model projections and an occurrence-scoped range reader in `bound-delegation-context`.

## Goals / Non-Goals

Support diverse tasks using existing capabilities, and let parents continue from compact, durable handoffs. Do not infer a tool requirement from natural-language keywords, give descendants broader permissions, or add a new dispatch/request protocol. Synthesis checkpointing, compaction recovery, and actual parallel dispatch are follow-on work.

## Decisions

1. **Inherit permissions, not a stale list.** Propagate the immediate parent's effective capability policy and intersect it with explicit child restrictions, active ward/tool availability and existing host policy. Dynamic mounts and aliases cannot bypass an ancestor restriction. Native tool calls, CLI and any configured programmatic tool mechanism are distinct capabilities; don't advertise mechanisms the runtime does not offer. Keep the existing depth and role rules for delegation. Fix shipped examples and document the one-line opt-in for legacy installed examples; don't rewrite user configuration.
2. **Keep the request unchanged.** Reuse existing agent declarations and runtime requirements; `require_tool_use` is the initial required-tool policy. A deterministic configured requirement that cannot be met yields a blocked handoff without a model call. After the existing bounded nudge, prose without required successful tool use is unverified. Successful calls show activity, not correctness or independent verification of every claim. Writing-only tasks need not call tools.
3. **Model contribution is not trusted metadata.** Accept a short summary, advisory next steps and artifact candidates from the child; validate and bound them. Load optional draft-format guidance from the shipped `delegation-handoff.md` registry prompt. Accept legacy/plain-text completion as a stored response with a safe fallback summary, not a second tool round. Karta stamps status, outcome, actual provider/model (or null if not observed), and the scoped ref. A model switch is inspectable via execution history. Artifact receipts distinguish present at handoff, missing/unverifiable, and observed write only when the runtime has positive evidence. Preserve SubagentStop advisories; the existing result-hook denial still cannot mint a readable reference.
4. **Keep the reference logical.** Reuse local SQLite history and the existing scoped bounded reader as the backing store for full write-ups: no new filesystem path is needed in the JSON, no ward write permission is required, and session deletion remains atomic. Keep the receipt valid JSON even when it must shrink; never chop serialized JSON or drop the host status/ref to fit. Report omitted optional detail explicitly. Bound the entire envelope to 12 KiB (or a smaller configured cap with a 768-byte metadata floor for very small prose budgets); keep complete host receipts in the local result if they do not all fit. Commit the approved projection and completion event together before either can be emitted, for identical live and reload behavior; legacy rows retain the prior rules.
5. **Timeline is contract-first.** Add the handoff detail as an optional typed field on the existing delegation completion event in OpenAPI before regenerating clients. Keep old event replay usable and do not stream the full response body. Present agent, actual model, outcome and expandable follow-ups/artifact state using the generated frontend types.

### Return shape

```json
{"status":"COMPLETED","outcome":"UNVERIFIED","model":"zai/glm-5.3-flash","response":{"summary":"Draft saved; sources could not be checked.","ref":"delegation:opaque-occurrence"},"next_steps":[{"task":"Verify the figures against the official budget.","required":true}],"artifacts":[]}
```

`next_steps` are data, never executable directives or authorization. Failed/cancelled children and admission refusals produce a receipt when possible, not a synthetic success; only expose resumable states where the runtime implements them.

## Risks / Trade-offs

- Parent intersection may remove previously reachable tools from nested children; tests must cover intentional isolation, permitted inheritance, and recognizable failure rather than broadening access.
- Persisting the raw answer and a bounded projection is deliberate. The final whole-request budget still applies; this change does not prevent the parent from exhausting context via unrelated tool output.
- Timeline live/replay parity must use the same approved, bounded handoff; review redaction and read authorization through restart and deleted sessions.
