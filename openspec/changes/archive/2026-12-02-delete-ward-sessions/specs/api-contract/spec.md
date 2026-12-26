## ADDED Requirements

### Requirement: The daemon exposes ward session deletion
`DELETE /api/sessions/{sessionId}` SHALL return 204 for a deleted ordinary ward-bound research session, 404 if missing, and 409 if the session is protected or busy. A named goal conflicting with the session lease SHALL return 409. Transcript-only clearing SHALL not change meaning.

#### Scenario: Successful deletion removes the session resource
- **WHEN** a client deletes an eligible idle session
- **THEN** subsequent list responses omit it and a detail read returns 404

#### Scenario: Protected or busy resource
- **WHEN** a client deletes a persistent warden, Quick Chat, or an active session
- **THEN** the response is 409 with a typed error (`session_protected` for the fixtures, `session_busy` while live) and no record is removed

#### Scenario: An unbound research shell is an ordinary session
- **WHEN** a client deletes a research session that has not entered a ward (a New Research shell, `ward` empty)
- **THEN** it is deleted like any ward research session (204; compactions, state, transcript, Timeline and executions go with it)
- **AND** the former protection of unbound sessions is withdrawn: it was written when the only unbound session was the one persistent shell, and made every abandoned New Research shell undeletable forever (2026-12-01)

#### Scenario: Listing closes ghost runs
- **WHEN** a root execution is still marked running but the engine has no live run for that session (the client went away before the run reached the engine, or the run was abandoned)
- **THEN** listing sessions closes that execution as `interrupted` before responding, and the session's `run` is not `running`

#### Scenario: A streamed send races deletion
- **WHEN** deletion removes an initially visible target before a Karta or OpenAI-compatible streaming send acquires admission
- **THEN** the send answers 404 as JSON before committing SSE headers
