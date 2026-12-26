## MODIFIED Requirements

### Requirement: Every tool call is observable

Each tool invocation SHALL emit one `KhoshaToolInvoked` event (timeline kind `khosha_tool_invoked`) carrying the tool name, outcome, error code on failure, affected ids, and host provenance. Publication SHALL be attempted for every call including failures; a failed publication SHALL NOT fail the tool call.

#### Scenario: Failed call is still observable
- **WHEN** `memory_remember` fails validation
- **THEN** a `KhoshaToolInvoked` event records the tool, the `invalid_input` code, and no affected record id
