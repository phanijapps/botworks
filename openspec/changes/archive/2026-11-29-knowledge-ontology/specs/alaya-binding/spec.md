## MODIFIED Requirements

### Requirement: Alaya tools on the agent tool plane

The daemon SHALL expose the eight alaya tools (`memory_remember`, `memory_recall`, `memory_revise`, `memory_history`, `knowledge_connect`, `knowledge_find_entities`, `knowledge_about`, `knowledge_schema`) on the agent tool surface alongside the builtin tools, with the schemas alaya already publishes. Agents SHALL invoke them by name with JSON arguments; results SHALL be the tools' output transfer objects; failures SHALL surface the alaya typed error text to the agent without crashing the run.

#### Scenario: Agent calls memory_remember mid-conversation
- **WHEN** an agent invokes `memory_remember` with a valid observation batch through the tool plane
- **THEN** the observation is persisted with host-stamped provenance and the agent receives the per-observation dispositions

#### Scenario: Invalid alaya tool input is a tool error, not a crash
- **WHEN** an agent invokes an alaya tool with malformed or invalid arguments
- **THEN** the tool result carries the `invalid_input` message and the agent run continues
