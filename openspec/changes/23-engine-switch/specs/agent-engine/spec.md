# agent-engine

## ADDED Requirements

### Requirement: The eino-only obligations are scoped to the eino build

The following requirements of this capability describe the eino engine's
inner workings and SHALL hold of the eino build only: "Runs execute on the
ADK spine behind the engine seam", "The first tool-free answer can be
nudged once", "One reclaim pass precedes the send guard", "A reclaim
result is adopted only when complete and fitting", "Agents can reread
approved session messages by ID", "Compaction retains references to
approved prior messages", "A summary's literals are checked before
adoption", "A follow-up turn keeps approved history within budget",
"Evidence review binds the actual goal and authorized sources", "The user
can retry synthesis without repeating research". Two more are pending
for einohand until its later changes and SHALL NOT be required of the
hand build before then: "Delegation executes as child runs" (change 22)
and "Research-run assistant rows persist reasoning" (einohand keeps no
reasoning text yet). Every other requirement of this capability (goal
runs as store-backed sessions, the bounded tool-calling loop, the
provider seam, registry-defined agents, cancellation, durable-first
events, budgeted context, hooks, over-budget stops, cancellable slow
work, typed local overflow) SHALL hold of every engine, because it is the
protocol.

#### Scenario: An einohand build meets the protocol, not the eino machinery

- **WHEN** the einohand build runs the engine-neutral checks (hooks,
  budget, cancellation, durable-first events, the engine-contract suite)
- **THEN** they pass, and no eino-only mechanism is required of it
