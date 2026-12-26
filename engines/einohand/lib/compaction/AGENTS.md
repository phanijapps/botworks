# compaction
The in-run context compaction policy behind `domain.Compactor` — the
backend constitution's Compaction Rule made real. Framework-free: it
operates on `domain.Message` and `domain.TokenBudget` only; engine
adapters bridge it (the eino engine had one; since 37 the engine asks the
context-policy seam — `policy.go` below — whose default since 39 is `One`:
the input guard's refusal plus the clearing of junk, `clearing.go` below).
- `Service` implements `ShouldCompact` (over budget − reserve) and
  `Compact`: the leading instruction messages stay verbatim, a previous
  pass's summary is folded into the next one (`IsInstruction`), the
  messages between are summarized by a `Summarizer`, and the recent tail
  stays verbatim — TARGETS at most `KeepRecent` messages AND two fifths
  of the budget in tokens, both best-effort: the cut never starts on a
  tool result (an orphaned result is a provider error), so one oversized
  final exchange can exceed either bound.
- CONTRACT bridges rely on: `Compact` returns `[instruction prefix] +
  [ONE summary message] + [a verbatim suffix of the input]`, so a bridge
  keeps its structured originals (tool calls, tool results) for the tail.
- Hooks are NOT raised here: the engine's compaction bridge raises
  `PreCompact` through the hook runner before asking the policy (one
  emitting seam — hook-runner R3), so a block never reaches `Compact`.
- `LLMSummarizer` is the model seam (a `Completer` — the daemon's caller);
  `Service.For(ref)` binds a run's model, `DefaultModel` overrides it
  with the cheap summarizer (`compaction.summarizer`, decision D4).
- `ErrNothingToSummarize` means "skip", never a run failure.
- `CompactCapped` retains intermediate user instructions and bounded,
  citation-bearing passages from eligible messages with their message IDs.
  Retained passages are unverified data. Overflow or a result that does not
  shrink the request rejects compaction and leaves the original history intact.
- Imports `domain`, and (37) `config` for the policy mapping. Tests: `compaction_test.go` (contract, token bound,
  orphan rule, folding, hooks, errors).

- The daemon enables `PreserveExactEvidence`: an older span containing any
  message is never summarized, including empty or whitespace-only content
  whose model message may carry other structure. The input guard reports overflow instead. The kernel's optional
  non-strict mode remains available to isolated callers and older tests.

## The context-policy seam (37)

`policy.go`: `ContextPolicy` — `Check(Request) error`; a policy that clears also implements `Cleaner` (`clearing.go`) — is what both planes ask before every send (`Check` in the engine's `checkRequest`, `Plan` in the engine's `clearContext` and the chat's `ClearingPolicy`). `InputGuard` is the guard that was (`CheckRequest`, unchanged; `One` adds the clearing and is the default); `Request{Model, Limit, Bytes}` is the request as the guard measures it (limit 0 = unknown: the policy decides). `Policies` maps a model's qualified name to a policy and gives every other model the default (a nil `Policies` is `One`); `KnownPolicies()` is the set `compaction.freehand_models` may name, a fresh map each call; `PoliciesFromConfig` reads the key in sorted order and says once, naming the key, a name that is no policy yet. The engine's `checkRequest` and `clearContext`, and Quick Chat's `ClearingPolicy`, are the callers; the composition root wires the mapping once, for both planes.

## The first policy (39)

`clearing.go` plans request-only reductions. The standard policy uses the plane's working target and the existing 50% trigger and 30% target for model limits. `evidence.go` supplies excerpts for read shell and file results, and checks log locations independently of optional clearing. The newest four results remain exempt from full clearing. Unread evidence, whole skill loads and attachments are protected. The hard guard uses the already reserved input limit. A zero limit leaves optional clearing disabled.
For a focused follow-up above the working target, an eligible older
excerpt can become a transcript reference. The newest reads, required
sources, replay, active attachments and unread tool results remain protected.
Both adapters use the same aggregate event description.
