# core

The built-in tool provider: `clock.now` and `echo`, plus
`HasStableBuiltin` — the identity check that tells a real builtin from a
tool merely *named* like one (a custom provider cannot claim builtin
identity by returning `clock.now`). It PROVIDES the tool contract in
`zh/domain`; it is not the contract's home.

**Copied by reference** from the donor's `tools/core` (923 LOC): the
four declarations a provider needs. **Not copied**, because their only
callers are in the engine shard: `Retrieval` and `SourceIndex` — the
engine's fetch machinery that lived in the same package. 05 copies them
to where their callers are. Also not copied: `wardtools` — wards are a
product concern (agent-jk).

Imports: `zbot/zh/domain` only. `boundary_test.go` enforces the full
closure (rule 6.2): zh and this shard, nothing else.
