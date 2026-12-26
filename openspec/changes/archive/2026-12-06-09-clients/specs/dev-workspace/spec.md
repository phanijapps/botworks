# dev-workspace

## MODIFIED Requirements

### Requirement: Frontend development and static build

The repository SHALL provide documented frontend install and development
commands, `task dev`, and `task check:frontend`, all under `agent-jk/ui/`
(the product's UI since 09; `frontend/` is gone). Development SHALL use
port 9245 unless `WAILS_VITE_PORT` overrides it, and fail if that port is
occupied. Frontend checks SHALL include type/component validation and a
production SPA build into `agent-jk/ui/dist` without requiring the daemon;
`task build:ui` is that build alone, and the product binary embeds its
output (`task build:agent-jk`, `-tags embedui`).

#### Scenario: Start the frontend

- **WHEN** dependencies are installed and `task dev` runs without a daemon
- **THEN** the shell is served on the configured strict port

#### Scenario: Validate and build

- **WHEN** `task check:frontend` runs
- **THEN** TypeScript and Svelte validation and the static production build pass or return a nonzero failure

#### Scenario: Codegen with the UI present

- **WHEN** `task codegen` runs
- **THEN** the TypeScript schema regenerates into `agent-jk/ui/src/shared/api/schema.d.ts` from `contracts/openapi.yaml`, and the drift gate hashes it there
