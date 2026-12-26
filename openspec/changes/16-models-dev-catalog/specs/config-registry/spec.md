# Spec Delta

## MODIFIED Requirements

### Requirement: Agent reasoning effort

The agent spec (frontmatter and YAML forms) SHALL accept an optional `reasoning_effort` field (`low` | `medium` | `high` | `none`; absent = the provider's default). Unknown values SHALL fail the agent's load with a named error (per-file error isolation). When the agent pins a model and the model-metadata snapshot bound to that model's configured provider declares the effort levels the model accepts, a declared level the model does not list SHALL be recorded as a load warning — the agent still loads and the value is still passed as declared.

#### Scenario: reasoning_effort loads from both forms
- **WHEN** an agent spec declares `reasoning_effort: low` (frontmatter or YAML)
- **THEN** the agent loads and the engine passes the effort to its model calls

#### Scenario: An unknown effort fails the agent's load
- **WHEN** an agent spec declares `reasoning_effort: turbo`
- **THEN** that agent fails to load with a field-naming error and other agents load unaffected

#### Scenario: An effort the pinned model does not list is a warning
- **WHEN** an agent pins a model whose bound snapshot match lists `low`, `high` and `max` and declares `reasoning_effort: medium`
- **THEN** the agent loads, a warning names the agent, the model and the accepted levels, and `medium` is still sent as declared

#### Scenario: Nothing known is nothing said
- **WHEN** the pinned model has no bound snapshot match, or the agent declares no effort
- **THEN** no warning is recorded
