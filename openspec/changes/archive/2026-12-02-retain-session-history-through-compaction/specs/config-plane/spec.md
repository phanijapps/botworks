## ADDED Requirements

### Requirement: The compaction prompt is seeded once

Bootstrap SHALL seed `prompts/compaction.md` with the operator's format in the operator's chosen format on a fresh or marked home. It SHALL NOT overwrite an edited file, and it SHALL NOT recreate a file the operator deleted. Loading a user-edited `compaction.md` SHALL affect only the summarizer's notes and SHALL NOT change the original system prompt, tool definitions, or authorization.

#### Scenario: A fresh home receives the default format
- **WHEN** bootstrap runs on a fresh home
- **THEN** `compaction.md` exists with the default format

#### Scenario: The operator edits or deletes the prompt
- **WHEN** the operator edits or deletes `compaction.md` and restarts
- **THEN** the edited content is kept, or the file stays absent, and compaction falls back to the built-in instruction when absent
