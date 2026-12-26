## ADDED Requirements

### Requirement: Complete authorized delegation handoffs
The parent SHALL receive the exact approved child write-up and relevant authorized evidence when they fit. Timeline receipts SHALL remain bounded and private child transcripts SHALL remain private. If completeness or authorization cannot be established, Karta SHALL stop before disclosure with an actionable explanation.

#### Scenario: Parallel and nested results
- **WHEN** independent or nested children finish with approved evidence
- **THEN** each parent receives the complete authorized material associated with each distinct call, without rerunning completed work

#### Scenario: Unverifiable legacy material
- **WHEN** older delegated or MCP material cannot be reauthorized
- **THEN** Karta excludes it and explains any resulting evidence gap rather than treating it as approved

#### Scenario: Failed child or blocked tool
- **WHEN** a child fails or a hook refuses a tool result
- **THEN** Karta preserves the truthful partial outcome and fixed refusal without exposing denied content or claiming completion

### Requirement: Disclosure follows current source and hook policy
Karta SHALL authorize the full transitive source and recipient closure and bind the exact payload and hook policy before disclosing a handoff to a hook or model. A hook SHALL review the complete material it is asked to approve; policy changes SHALL apply at the next admission boundary.

#### Scenario: Source revoked before disclosure
- **WHEN** a source or recipient permission is revoked before the handoff is admitted
- **THEN** neither the parent hook nor model receives the revoked content

#### Scenario: Hook review and later policy change
- **WHEN** a matching hook is asked to review a handoff
- **THEN** it receives the complete authorized evidence and write-up, and a later changed hook policy is enforced at the next admission

#### Scenario: Generic provider replacement
- **WHEN** a tool is removed or replaced under the same name
- **THEN** its earlier result is not authorized merely because a same-named tool remains

### Requirement: Delegation continuation preserves proof
Karta SHALL restore occurrence-specific handoffs and their authorization proofs after restart, including reused call IDs. Missing or changed proof SHALL stop disclosure; replay SHALL NOT execute completed tools again.

#### Scenario: Restart after sibling handoffs
- **WHEN** research resumes after multiple child results are saved
- **THEN** each result and source is reauthorized for the current recipient before use without repeating child or tool calls
