## ADDED Requirements

### Requirement: Over-budget requests stop before dispatch
The engine SHALL preflight the final assembled model request against an estimated input budget for the selected model, accounting for output reserve and offered tool schemas. When it does not fit, the engine SHALL record an attributed budget failure without sending the request or rerunning tools. The compaction summarizer SHALL also preflight against its own model's budget.

#### Scenario: Late input pushes a compacted request over budget
- **WHEN** the message estimate fits but final tools or instructions push the assembled request over its estimated input budget
- **THEN** the provider is not called and the Timeline failure names the model, estimated size, and limit without logging request content

#### Scenario: The summary request is over budget
- **WHEN** a proposed compaction transcript plus its instructions exceeds the summarizer's own budget
- **THEN** the summarizer is not called, compaction does not report success, and the main request is still subject to its own preflight

#### Scenario: Provider rejects a request that passed the estimate
- **WHEN** a request passes preflight and the provider returns a generic HTTP 400
- **THEN** the provider failure remains distinct from a local budget failure and no tools or model call are automatically retried by this guard
