# chat-modes

## MODIFIED Requirements

### Requirement: Both types carry the persona; research adds the pipeline

BOTH session types SHALL compose the persona sections (Role + Soul +
OS + Tools) — the agent's identity, voice, and principles never change
with type. Chat sessions carry the persona + Context (memory recall) + the
memory tools the roster offers them (remember, recall, revise, history, and
the knowledge tools), attributed to the chat exchange — a model told it can
remember must be able to. Research sessions carry the persona + Context +
the same memory tools + the dynamic sections (Task Analysis, Skills, Active
Ward) + the research protocol.

#### Scenario: Chat session — lean but persona-complete

- **WHEN** a chat-session exchange composes
- **THEN** the system prompt carries Role, Soul, OS, Tools, and a
  Context section (memory recall) — the SAME voice and identity as
  research sessions — and does NOT carry research-protocol, Task
  Analysis, Skills, or Active Ward sections

#### Scenario: Remember in chat

- **WHEN** the user asks the chat to remember a durable fact, the model
  calls `memory_remember`, and the session is not local-only
- **THEN** the tool is offered to the chat exchange, the record is stored
  under the agent's provenance, and a later recall in any session finds it
  (a local-only session keeps the memory guard — the call is refused)

#### Scenario: Research session — the persona plus the pipeline

- **WHEN** a research-session exchange composes
- **THEN** the system prompt carries the SAME persona plus the
  Context section, the memory tools, and the dynamic sections
