# clients Specification

## Purpose

The product's two clients and how the daemon serves them: the Svelte 5 SPA under `agent-jk/ui/` (embedded, served by the daemon after the API), the CLI under `agent-jk/cmd/zbot/` (contract-only), and the conformance manifest both are held to.

## Requirements

### Requirement: The UI lives in the product and nowhere else

The Svelte SPA SHALL live at `agent-jk/ui/`; there SHALL be no top-level
`frontend/`. Its own gates (`svelte-check` with zero errors, the
production build) SHALL pass; the generated TypeScript schema SHALL
regenerate into it from the contract with zero drift.

#### Scenario: The SPA's gates hold at its new home

- **WHEN** `task check:frontend` runs
- **THEN** svelte-check reports 0 errors and `vite build` succeeds under
  `agent-jk/ui/`

### Requirement: The product serves its UI when built with it — after the API

The daemon server SHALL expose `MountUI(fs.FS)`: `/assets/*` immutable,
`index.html` never cached, client-side routes falling back to it. The
UI SHALL be mounted after every contract route, so an unknown `/api/*`
path answers the API's typed 404 and never the app shell. The UI SHALL
be served only when built with it (`-tags embedui`); without the tag the
product is the headless daemon with wards.

#### Scenario: The UI is served

- **WHEN** the product is built with `-tags embedui` and started
- **THEN** `GET /` is 200 `text/html`, an asset under `/assets/` is 200,
  and `GET /sessions/anything` serves `index.html`

#### Scenario: The API keeps precedence

- **WHEN** the same daemon receives `GET /api/no-such-path`
- **THEN** the response is the API's 404 (JSON), not `index.html`

#### Scenario: Without the UI

- **WHEN** the product is built without the tag
- **THEN** `GET /` is 404 and every contract route is unchanged

### Requirement: The CLI is the product's client and contract-only

`agent-jk/cmd/zbot` SHALL build standalone as the binary `zbot`. Its
dependency closure under `zbot/` SHALL name only the generated client
(`zbot/daemon/apiclient`, its `sse`) and itself — no shard, no server
package: a client is contract-only (go-rules 5.5). Its tests, including
the conformance-driven ones, SHALL pass.

#### Scenario: Contract-only

- **WHEN** `go list -deps -test ./...` runs in `agent-jk/cmd/zbot`
- **THEN** every `zbot/` path is under `zbot/daemon/apiclient` or the
  package itself

### Requirement: The contract is unchanged; the UI is not in it

The UI mount is server code outside the generated glue;
`contracts/openapi.yaml` does not change.

#### Scenario: No contract diff

- **WHEN** the change is reviewed
- **THEN** `git diff main -- contracts/` is empty and `MountUI` lives in
  `daemon/server`, not `apigen/`
