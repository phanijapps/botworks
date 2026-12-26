## Purpose

Explain how a model can group Bash operations and read eligible skill instructions through the existing tool.

## ADDED Requirements

### Requirement: Bash guidance describes scripts and skill reads
The model-facing Bash tool SHALL describe the command field as accepting multiline scripts, explain when to group related operations, and instruct the model to read a matching SKILL.md in full before using it.

#### Scenario: Model receives Bash tool metadata
- **WHEN** the runtime advertises Bash
- **THEN** the description explains grouping, when a separate call is appropriate, and how to invoke Karta capabilities from inside a script
- **AND** the argument descriptions identify multiline scripts and the guidance permits full reads of matching skill instructions
