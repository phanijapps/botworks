# domain

The harness's pure contracts: the types every shard may name, with no
behavior that belongs to a shard. Stdlib only — `purity_test.go` enforces
it, including an explicit guard against intra-`zh` imports (those have no
dot in their first path segment, so the stdlib rule alone cannot see them).

## Copied by reference, not by weight

A type exists here only if a shard's copied code names it, or a copied
type references it. This package was built for the tools shard
(`shards/tools`, proposal 03): its code names nine symbols — `Tool`,
`Def`, `Result`, `Provider`, `MCPOrigin`, `DelegationResult`, `Execute`,
`Lookup`, `Multi`, `Children` — and their transitive closure is seventeen
declarations, ~300 LOC. The donor's `domain` is 2,531 LOC; the rest is
not copied until the shard that names it arrives (memory in 04, engine in
05), each adding only what its code references. 05's engine added 42
declarations — named by the ENGINE's compiler (`go vet`, which loads
tests), extracted whole by an AST tool, de-duplicated against the package
by `go/parser` (a regex guard had mistaken a METHOD named `Provenance`
for the TYPE and re-added 02's `ward_source.go` decls). `deadcode` over
the workspace is 0 and must stay 0: a type nothing references is not copied.

- `tool_batch.go` — ordered execution of one round, with at most four explicitly independent reads and serial barriers.
- `managed_job.go` — the bounded job snapshot, session owner control seam
  and process callbacks. The product owns launch and wait, the engine owns
  lifecycle and storage.
- `tool.go` — the model-facing tool contract and its composition
  operations (`Execute`, `Lookup`, `Multi`, `Children`), plus the stable
  builtin-class seam (`StableBuiltinClass`, `BuiltinClassOf`) the engine
  reads instead of naming concrete builtins (05). Shards PROVIDE this
  contract; they are not its home.
- `delegation_handoff.go` — the vocabulary a delegate tool returns:
  what the child did, what it produced, what the orchestrator may read.
- `ward_source.go` — `WardSourceIdentity` (the identity of a ward-scoped
  read, captured before dispatch so a result can be re-authorized against
  its ward; `IsUnhosted` is epoch-insensitive, like the store's classifier),
  `UnhostedWardSourceIdentity`, the ward-recommendation vocabulary and
  `ValidWardName`.
- `ward.go` — THE WARD SEAM: `WardHost` / `WardProvider` / `WardVault` /
  `WardTools` / `WardView{Name, Dir}` (`Dir` for reading, 34) /
  `WardTransition` / `WardLocator` (the optional seam naming a ward's
  directory without entering it, 34). What the engine calls
  (05), asked by ward NAME; `WardVault.Index/Detail/Root` were added by
  the daemon's handlers (06) — `Root()` for the two-phase deletion
  coordinator (rule 1's one sanctioned vault write) and the roster's
  `vault_root`, nothing else builds a path from it. The product implements
  it; `shards/engine/wardtest` is the reference. Unbound slot = no ward
  tools, runs still complete (05); no vault = no ward routes (06).
- `ward_api.go` — the ward API's shapes as the daemon's handlers serialize
  them (06, copied from the product's `wards` package by reference):
  `WardInfo` (+`LintStatus`), `WardDetail`, `Node` (+`IsRequired`),
  `Finding`, `ErrUnknownWard`. The kind/format/finding **constants are
  carried whole** as the contract's enum (`KindFile/KindDirectory`,
  `FormatMarkdown/FormatRaw`, the four `FindingKind`s) even though the new
  tree names only some today — consts are invisible to deadcode and the
  API's JSON values are the contract's; recorded here so nothing is
  speculative-silent.
- `mcp_probe.go` — the MCP probe contract (`Prober`, `ProbeResult`,
  `TransportResult`, `Failure`, `MCPTool`, the status/reason constants):
  "test this MCP server config", implemented by `daemon/mcpprobe` (06).
- `hooks_session.go` also holds `NormalizeSessionType` (06, from the
  daemon's chat).
- `memory.go`, `ontology.go`, `distillation.go` — the memory contract (04).
- `event.go` — the Timeline envelope: the harness's spine, carrying the
  full kind vocabulary and every payload field an emitter in the new tree
  names (05 completed it).
- `engine.go` — `AgentEngine`, `GoalRequest`, `GoalExecutionBudget`
  (`Validate`/`Override`), `Message`/`Role`/`Provenance`/`TokenBudget`,
  `HookEvent`/`HookRunner`/`HookAction`, `Compactor`, `EventCommitter`
  (05: each named by the engine's compiler oracle).
- `intent.go`, `intent_validate.go` — `IntentAnalysis` and its plan
  vocabulary, `ParseIntentAnalysis`, the validators, `Sanitize` (05).
- `hooks_session.go` — the session/hook/feed contracts (02/04).
- `bus.go`, `mcp.go`, `execution_budget.go` — the bus contract, MCP
  origin vocabulary, pure budget constants.

- `capability.go` (15): the capability seam — a `Capability` (name,
  provider, planes, declared policies; its model-facing text fields left
  in 38d — a tool describes itself, and the roster renderer went with the
  eino engine, 31) and the
  `CapabilityRegistry` the pieces publish into: a plane's tools come from
  exactly the capabilities published for it. `WardTools.Provider()` and the
  optional `CapabilityPublisher` a ward provider implements.
- `IntentWindowSource` names the one window chain — `file`, `ollama`,
  `catalog`, `table`, `catalog-min`, `fallback`, in that order. The
  engine owns the chain (`shards/engine/providers.ResolveWindow`); the
  kernel only names where a window came from, for the analysis events.

## Realms (realm.go)

The memory realm rules live here, stdlib-only, so the fake and the
LadybugDB drivers apply the same ones: `ResolveScopes` (empty = `{user,
shared}` — the Quick Chat posture; `operator` = every realm), `SeesRecord`
/ `SeesEntity` (names are vocabulary unless private), the Cypher clauses
the real driver binds, `ScopesForWard` / `ReadScopes` (what a run may
read), `RealmOf` (what a write lands in — the host's realm, else the
user's), and the backfill's types. `RunScope.Realm` carries a run's realm
on every tool call's context.
