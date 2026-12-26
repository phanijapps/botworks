## ADDED Requirements

### Requirement: Full delegation results are available by scoped range
For newly recorded oversized delegation results visible to the model, the engine SHALL provide an occurrence-specific reference for bounded reads within the owning execution and session. The reference SHALL work after restart while the result remains available and SHALL NOT expose results blocked by PostToolUse, unauthorized historical rows, or unrelated records.

#### Scenario: Results with the same tool call ID remain distinct
- **WHEN** two oversized results in one execution reuse a provider tool call ID
- **THEN** each of their references reads only its own durable occurrence in bounded chunks

#### Scenario: An unrelated or blocked result is requested
- **WHEN** a model tries a reference for another execution, a blocked result, or a historical result whose authorization cannot be established
- **THEN** the engine denies the read without exposing the original content

#### Scenario: A range reply is blocked by a hook
- **WHEN** PostToolUse blocks a specific range reply from an otherwise readable delegation result
- **THEN** the reply's raw bytes remain in the audit record but are hidden from live and resumed model context, and the reply cannot be referenced for another raw read
