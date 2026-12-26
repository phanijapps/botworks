# system-prompt

## MODIFIED Requirements

### Requirement: The system prompt is composed from registry sections

The system prompt SHALL be composed from markdown section files in the
prompt registry (`~/.zbot/config/prompts/`). config.yaml selects them:
`system_prompt.role` (REQUIRED — identity and bounds), `.soul`
(optional — voice and principles), `.os` (`auto` or an explicit
`linux|windows|darwin|none`), `.tools` (optional — tool discipline),
and `.custom` (optional, an ordered list). `auto` SHALL select the
`os-<platform>` section by the daemon's operating system. Assembly
order SHALL be Role, Soul, OS, Tools, Custom. An install whose
config.yaml predates this key SHALL behave as if the defaults were
configured. The Tools section SHALL carry tool discipline only; the roster
of tools offered to an exchange SHALL be rendered into the prompt, in the
Tools position, as a dynamic section from the capabilities offered to that
exchange — never from a static list of tool names.

#### Scenario: Chat run composes the static sections

- **WHEN** a chat run starts with role, soul, os=auto (linux), and no
  custom sections configured
- **THEN** the run's system message carries Role, Soul, and os-linux
  content in that order

#### Scenario: Backward-compatible install

- **WHEN** config.yaml has no `system_prompt` key
- **THEN** the daemon uses the default section names and the run
  proceeds
