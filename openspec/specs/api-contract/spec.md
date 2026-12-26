# api-contract Specification

## Purpose

The initial daemon HTTP/SSE contract in `contracts/openapi.yaml` — the single source of truth every client and handler is written and generated against.

## Requirements

### Requirement: Contract exists with strict schema discipline

`contracts/openapi.yaml` SHALL be a valid OpenAPI 3.1 document in which every operation has an `operationId`, every object schema sets `additionalProperties: false` with explicit required fields, and identifiers are bounded (length and pattern).

#### Scenario: Contract validates

- **WHEN** the contract is checked with an OpenAPI 3.1 validator
- **THEN** it passes with no errors

#### Scenario: Every operation is callable by name

- **WHEN** the contract is inspected
- **THEN** each operation carries a unique `operationId` usable for client generation

### Requirement: Health endpoint

The contract SHALL define a liveness endpoint returning success when the daemon is up.

#### Scenario: Liveness probe

- **WHEN** the health endpoint is called on a running daemon
- **THEN** it returns 200 with a body identifying the daemon and version

### Requirement: Goal endpoints

The contract SHALL define endpoints to start a goal run for a session, cancel a session's active run, and resume a session with user input. Create SHALL accept an optional qualified `model` (`provider/model-id`) selecting the run's model, returning 201 with the session; refusing with typed guidance when no model is resolvable (request or agent). Cancel SHALL stop the active run. Resume SHALL answer 501 with a typed not-yet body until interactive goals land.

#### Scenario: Start a goal run

- **WHEN** the goal endpoint is called with a goal and a model
- **THEN** it returns 201 with the session identity and status for the started run

#### Scenario: No model resolvable

- **WHEN** the goal endpoint is called with no request model and no agent model
- **THEN** it returns a typed error with guidance to select a model

#### Scenario: Cancel and resume

- **WHEN** cancel or resume is called for a session
- **THEN** cancel stops the active run (200), and resume answers 501 typed not-yet

### Requirement: Session read endpoints

The session list endpoint SHALL return bounded, explicitly truncated results from the store, and the session detail endpoint SHALL return identity and status. The session STATE endpoint SHALL additionally carry the session's executions — id, agent, role (root / analyst / the delegated agent), status, prompt and completion tokens, started and finished times — so clients can show a run's cost without a new endpoint.

#### Scenario: List is bounded and truncation is explicit
- **WHEN** the session list endpoint is called
- **THEN** the response bounds the number of entries and signals truncation when more exist

#### Scenario: Detail by identifier
- **WHEN** the session detail endpoint is called with an identifier
- **THEN** it returns 200 with the session's identity and status, or 404 with a typed error body for an unknown session

#### Scenario: State carries the run's executions
- **WHEN** a research session's state is read after a run with two delegations
- **THEN** the response lists the root, the analyst and both child executions with their tokens and terminal status

### Requirement: Timeline SSE stream

The session events endpoint SHALL stream that session's timeline events as SSE: replay of durable events first, then live events as they occur, ordered and gap-free, until the client disconnects. Events SHALL use the contract's TimelineEvent schema, and every frame — replayed or live — SHALL carry the acting `agent` and its `execution_id`.

#### Scenario: Subscribe to a session timeline
- **WHEN** a client opens the session events endpoint
- **THEN** it first receives the session's durable history, then live events as the run progresses

#### Scenario: Event payload mirrors the domain
- **WHEN** the stream event schema is compared with the domain TimelineEvent kinds
- **THEN** every domain kind (agent step, delegation, tool call, hook decision, CompactionTriggered, delegation started/completed) is representable in the contract schema

#### Scenario: Frames are attributed
- **WHEN** a child's tool call is streamed and later replayed
- **THEN** both frames carry the child's agent name and execution id

#### Scenario: The replay boundary is on the wire
- **WHEN** a client opens the session events endpoint for a session with durable events
- **THEN** after the last replayed event it receives one `replay_done` control frame (`event: replay_done`, data `{type, last_event_id, count}` — not a TimelineEvent) whose `count` and `last_event_id` match the replay, and live frames follow it
- **AND** because the live subscription precedes the replay, a frame persisted during it can arrive twice — clients drop repeats by id (the stated obligation)

### Requirement: Additive contract evolution

Within a contract version, changes SHALL be additive (new optional fields, new operations); removing or renaming fields or changing semantics SHALL bump the major version.

#### Scenario: Additive change keeps the version

- **WHEN** a new endpoint or optional field is added
- **THEN** the minor version increments and existing clients remain valid

#### Scenario: Breaking change bumps major

- **WHEN** a field is removed or renamed
- **THEN** the major version is bumped

### Requirement: Provider list endpoint

The contract SHALL define a provider list endpoint returning the configured providers, each with name, type, base URL, credential environment-variable name when set, and a flag for whether that credential is currently configured. No response field SHALL carry a secret value.

#### Scenario: List providers without secrets

- **WHEN** the provider list endpoint is called on a running daemon
- **THEN** it returns 200 with the configured providers and no field carries a credential value

### Requirement: Provider models endpoint

The contract SHALL define a provider models endpoint that proxies OpenAI-compatible model discovery for a named provider. It SHALL return 200 with the discovered model identifiers, 404 with a typed error body for an unknown provider, or 502 with a typed error body distinguishing provider unreachable, provider authentication failure, and malformed provider response.

#### Scenario: Discover models through the daemon

- **WHEN** the provider models endpoint is called for a configured, reachable provider
- **THEN** it returns 200 with the provider's discovered model identifiers

#### Scenario: Unknown provider

- **WHEN** the provider models endpoint is called with a name that is not configured
- **THEN** it returns 404 with a typed error body

#### Scenario: Provider failure is typed

- **WHEN** the provider is unreachable, rejects credentials, or returns a malformed model list
- **THEN** the endpoint returns 502 with a typed error body identifying which failure occurred

### Requirement: Distillation settings endpoint

The contract SHALL define `GET /api/distillation` returning the
current distillation settings (provider name, model id, prompt text)
and `PUT /api/distillation` accepting a partial update of the same
shape, applied by the daemon without restart (daemon-managed settings
file; provider and model validated against the configured providers).
GET SHALL reflect daemon truth; PUT of an unknown provider or empty
model SHALL fail with a typed error.

#### Scenario: Round-trip settings
- **WHEN** `PUT /api/distillation` sets provider and model, then `GET` is called
- **THEN** the response carries the saved values and the next distillation pass uses them

#### Scenario: Unknown provider rejected
- **WHEN** `PUT /api/distillation` names a provider that is not configured
- **THEN** the daemon responds with a typed error naming the provider

### Requirement: Chat send endpoint

The contract SHALL define `POST /api/chat/messages` accepting the message text and the selected model (`provider/model-id`), returning every row the exchange appended in order (user row, any tool rows, final assistant row) with the exchange's end cursor. Typed failures SHALL return the persisted user row and its cursor. It SHALL return a typed error when no model is selected (400) and typed provider failures (502 with reason) or keyring-unavailable outcomes matching the provider endpoints.

#### Scenario: Send returns the full exchange

- **WHEN** the send endpoint is called with text and a selected model
- **THEN** it returns the appended user message, any tool rows, and the assistant reply in order

#### Scenario: Send without a model

- **WHEN** the send endpoint is called without a model selection
- **THEN** it returns 400 with guidance to pick a model

#### Scenario: Provider failure returns the persisted row

- **WHEN** the completion fails upstream
- **THEN** it returns 502 as the exchange itself (`ChatExchangeFailure`: the persisted user message and cursor, `error` present and typed with the provider failure's code, message and reason), and the transcript keeps any committed intermediate rows
- **AND** a client generated from the contract decodes that error typed (a non-empty code and reason), never as an empty struct

### Requirement: Chat transcript sync endpoint

The contract SHALL define `GET /api/chat/messages` returning transcript rows ordered by `seq` with bounded pages, a `next_cursor` that is the LAST DELIVERED sequence (a page cursor, never the database tail), and `truncated` indicating whether more replay rows remain. Clients page until `truncated` is false. Rows SHALL carry the acting `agent` ("root" or the sub-agent's name) and their `execution_id` when known.

#### Scenario: Full replay pages to the end
- **WHEN** the endpoint is called with no cursor on a multi-page transcript
- **THEN** paging with each returned `next_cursor` yields every row exactly once, in order

#### Scenario: Incremental sync
- **WHEN** the endpoint is called with the last delivered cursor
- **THEN** it returns only newer rows and the new page cursor

#### Scenario: Rows name their author
- **WHEN** a delegated child's report row is synced
- **THEN** it carries the child's agent name and execution id; the root's rows carry "root"
#### Scenario: The last page in one request
- **WHEN** the endpoint is called with `before_seq=0` and a limit on a transcript longer than the limit
- **THEN** it returns the final rows in ascending order, `next_cursor` equal to the lowest returned `seq`, and `truncated` true; calling again with that cursor as `before_seq` returns the rows before them
- **AND** `before_seq` together with `after_seq` is a typed 400

### Requirement: Provider create endpoint

The contract SHALL define provider create accepting name, type, base URL, and an optional credential object (`none`, `env` with a variable name, or `keyring` with a one-shot API-key value). It SHALL return 201 with the provider and its credential status — never a credential value — 409 for an existing name or a full provider list, 400 for validation failures including unportable managed names, and 503 with a typed error body when the keyring is unavailable.

#### Scenario: Create a provider with a keyring credential

- **WHEN** the create endpoint is called with a name, base URL, and keyring credential
- **THEN** it returns 201 with the provider, the key is stored in the platform keyring, and no response field carries the key

#### Scenario: Duplicate create conflicts

- **WHEN** the create endpoint is called with an existing provider name
- **THEN** it returns 409 with a typed error body

#### Scenario: Create at list capacity conflicts

- **WHEN** the create endpoint is called while the combined sources already fill the provider list bound
- **THEN** it returns 409 with a typed capacity error

#### Scenario: Keyring unavailable

- **WHEN** a credential-carrying create is attempted while the keyring is unreachable
- **THEN** it returns 503 with a typed keyring error and no provider file is written

### Requirement: Provider edit and delete endpoints

Edit SHALL accept base URL, optional rename, and an optional credential object (absent retains; present replaces or clears), returning 200; 404 unknown; 409 conflict or origin-protected; 400 validation; 503 when a submitted key cannot be stored. Delete SHALL return 204, 404, or the same origin error. Listing entries SHALL carry `origin` (`file`|`config`) and `credential_status` (`unset`|`ready`|`missing`|`unavailable`).

#### Scenario: Edit a daemon-managed provider

- **WHEN** the edit endpoint is called for a file-declared provider, including a rename
- **THEN** it returns 200 with the updated provider, immediately visible in listings

#### Scenario: Edit retains credential when the field is absent

- **WHEN** an edit changes only the base URL
- **THEN** the provider's credential reference and stored secret are unchanged

#### Scenario: Edit clears a credential

- **WHEN** an edit submits the `none` credential object
- **THEN** the keyring item is deleted and subsequent requests carry no credential

#### Scenario: Config-origin provider is protected

- **WHEN** edit or delete is called for a provider declared in `config.yaml`
- **THEN** it returns 409 with a typed origin error naming the file to edit instead

#### Scenario: Delete a provider

- **WHEN** the delete endpoint is called for a file-declared provider
- **THEN** it returns 204 and the provider no longer appears in listings or resolves by name

### Requirement: Discovery failure reason includes credential unavailability

The provider models endpoint's typed 502 body SHALL distinguish a keyring credential that cannot be resolved (locked, stalled, or unreachable secret service) from provider-side unreachable, unauthorized, and malformed failures.

#### Scenario: Keyring stall is typed

- **WHEN** model discovery is requested for a keyring-credential provider whose secret service does not answer within the deadline
- **THEN** the endpoint returns a typed credential-unavailable failure naming the keyring

### Requirement: Model catalog endpoint

The contract SHALL define `GET /api/models` returning the daemon's catalog: a flat `models` array of `{ provider, id }` entries plus per-provider `refreshed_at` timestamps, served from memory (200, possibly empty). The endpoint SHALL NOT trigger provider requests.

#### Scenario: Read the catalog

- **WHEN** `GET /api/models` is called
- **THEN** it returns 200 with the catalogued models and refresh timestamps, without contacting any provider

### Requirement: Provider refresh endpoint

The contract SHALL define `POST /api/providers/{name}/models/refresh` performing a live model fetch for one provider, updating the catalog, and returning the fetched list. It SHALL return 404 for an unknown provider and 502 with the typed provider-failure reason (unreachable, unauthorized, malformed, credential unavailable) without changing the catalog.

#### Scenario: Refresh a provider

- **WHEN** the refresh endpoint is called for a reachable provider
- **THEN** it returns 200 with the fetched models and the catalog is updated

#### Scenario: Refresh an unknown provider

- **WHEN** the refresh endpoint is called with an unconfigured name
- **THEN** it returns 404 with a typed error body

#### Scenario: Refresh failure is typed and non-destructive

- **WHEN** the provider fails during refresh
- **THEN** it returns 502 with the failure reason and the catalog keeps the previous entry

### Requirement: MCP endpoints

The contract SHALL define MCP list, create, edit, and delete endpoints. The list SHALL return every registered server with name, declared transports (stdio and/or streamable-http, each with its command or url), and per-file registry load errors (bounded, naming their paths); lists are complete within the per-kind capacity, with overflow surfaced as load errors rather than truncation. Create and edit bodies are full manifest replaces. Create SHALL return 201, 400 for an invalid name or manifest (no transport declared post-replace, malformed fields), 409 for a duplicate name or occupied target path, or 409 `mcp_limit` beyond capacity. Edit and delete SHALL address a server by name and return 200/204 on success, 404 for an unknown server, 409 for duplicates or capacity on rename, 400 for an invalid manifest, or 500 `io_error` for genuine write failures. No response field SHALL carry a credential value other than the env map the user authored in the manifest file.

#### Scenario: List includes load errors

- **WHEN** the MCP list endpoint is called while one hand-edited manifest is invalid
- **THEN** it returns 200 with the valid servers and a load error naming the invalid file's path

#### Scenario: Create with no transport is a 400

- **WHEN** a create supplies neither a command nor a url
- **THEN** it returns 400 with a typed validation error body and no manifest is written

#### Scenario: Dual-transport create is valid

- **WHEN** a create supplies both a command and a url
- **THEN** it returns 201 and the listed server carries both transports

#### Scenario: Rename onto an existing name is a 409

- **WHEN** an edit renames a server to an existing server's name
- **THEN** it returns 409 with a duplicate-name error body

#### Scenario: Rename onto an occupied path is a 409

- **WHEN** an edit renames a server to a stem whose file exists on disk but does not load
- **THEN** it returns 409 with a duplicate-name error body and neither file changes

#### Scenario: Edit clearing both transports is a 400

- **WHEN** an edit body replaces the manifest with neither a command nor a url
- **THEN** it returns 400 with a validation error body and the stored manifest is unchanged

#### Scenario: Create beyond capacity is a 409

- **WHEN** a create would push the server count past the per-kind capacity
- **THEN** it returns 409 with a capacity error body

#### Scenario: Write failure is a 500

- **WHEN** a validated create or edit fails during the filesystem commit
- **THEN** it returns 500 with an `io_error` body and the published list matches disk

### Requirement: MCP test endpoint

The contract SHALL define an MCP test endpoint addressed by server name that runs the connection probe and returns 200 with one result per declared transport — each carrying the discovered tool names and descriptions (capped, with truncation marked) or a typed failure reason (spawn failed, connect failed, deadline expired, protocol error) — or 404 for an unknown server. Failed probes SHALL NOT use 5xx statuses; the server configuration being broken is an expected, represented outcome.

#### Scenario: Probe failure is a typed 200 body

- **WHEN** the test endpoint is called for a server whose command does not exist
- **THEN** it returns 200 whose stdio result carries a spawn-failed failure

#### Scenario: Dual-transport probe returns both results

- **WHEN** the test endpoint is called for a server declaring both transports
- **THEN** it returns 200 with a stdio result and an http result, each independently succeeded or typed-failed

#### Scenario: Unknown server is a 404

- **WHEN** the test endpoint is called for an unregistered name
- **THEN** it returns 404 with a typed error body

### Requirement: Skill endpoints

The contract SHALL define skill list, detail, create, edit, and delete endpoints. The list SHALL return every registered skill with name, description, directory, and per-file registry load errors (bounded, naming their paths); lists are complete within the per-kind capacity. Detail SHALL return the name, description, and markdown body of one skill, 404 for an unknown skill. Create and edit bodies are full replaces of frontmatter and body (a changed name is the rename). Create SHALL return 201, 400 for invalid frontmatter (missing name or description, invalid name), 409 for a duplicate name or occupied target directory, or 409 `skill_limit` beyond capacity. Edit SHALL return 200, 400 for invalid frontmatter, 404 for an unknown skill, 409 for duplicates or capacity on rename, or 500 `io_error` for genuine write failures. Delete SHALL return 204, 404, or 500 `io_error`.

#### Scenario: Detail returns the body

- **WHEN** the skill detail endpoint is called for a registered skill
- **THEN** it returns 200 with the skill's name, description, and markdown body

#### Scenario: Create with empty description is a 400

- **WHEN** a skill create supplies no description
- **THEN** it returns 400 with a typed validation error body and no directory is written

#### Scenario: Create beyond capacity is a 409

- **WHEN** a skill create would push the skill count past the per-kind capacity
- **THEN** it returns 409 with a capacity error body

#### Scenario: Write failure is a 500

- **WHEN** a validated skill create, edit, or delete fails during the filesystem commit
- **THEN** it returns 500 with an `io_error` body and the published list matches disk

### Requirement: MCP import endpoint

The contract SHALL define an MCP import endpoint accepting the pasted document as RAW TEXT plus an optional `name` (single-server pastes) and an optional `replaceName` (edit-as-JSON: exactly one entry, replacing that server's transports wholesale — its name unchanged; a multi-entry document with `replaceName`, or an entry that would skip or fail, rejects or reports without touching the target). It SHALL return 200 with one typed outcome per entry in paste order — created (stored name, warnings), skipped (duplicate, disabled, other-OS), or failed (shape, field, name, capacity, `io_error`) — each naming its original key; individual entry failures never fail the request. It SHALL return 400 with a typed error for every document-level rejection: malformed JSON, duplicate keys, trailing content, BOM or non-UTF-8 text, JSON non-object, unclassifiable shape, no recognizable servers, single-server paste without `name`, payload over 256 KiB, or more than 32 entries. The request body's document field SHALL be a string; the daemon is the only parser.

#### Scenario: Mixed paste returns per-entry outcomes

- **WHEN** the import endpoint receives a paste with one valid entry, one duplicate, and one malformed entry
- **THEN** it returns 200 with three outcome rows — created, skipped-duplicate, failed — in paste order, each naming its original key and reason

#### Scenario: Document-level rejection is a 400 creating nothing

- **WHEN** the paste has trailing content, a duplicated key, or 33 entries
- **THEN** it returns 400 with a typed error body and no manifest is written

#### Scenario: Edit-as-JSON replaces one server

- **WHEN** the endpoint receives a single-entry document with `replaceName` naming an existing server
- **THEN** that server's manifest is replaced wholesale (name unchanged) and the outcome reports it created-at-replace; a second entry in the document rejects the request without touching the target

### Requirement: MCP enablement field

MCP responses SHALL carry `enabled` (boolean). MCP create and edit
bodies MAY carry `enabled` (absent means enabled); edit is full-replace,
so an absent field re-enables the server.

#### Scenario: Toggle round-trips

- **WHEN** a server is edited with `enabled: false` and then listed
- **THEN** the response reports `enabled: false` and the manifest file
  persists the state

### Requirement: Skill marketplace endpoints

The contract SHALL define daemon-proxied marketplace endpoints:
search (query → results with name, description, source, install
count; typed index-unreachable failure), preview (a canonical GitHub
`owner/repo` identity → the parsed SKILL.md, complete file list with
sizes, license, the resolved immutable commit, AND an opaque preview
capability binding repo, commit, skill paths, and per-file digests),
and install (the capability plus the chosen skill subset → per-skill
created/skipped/failed outcomes, MCP-import semantics). Clients never
dial the index or GitHub directly. The failure matrix SHALL be typed
end to end: index-unreachable, upstream-unreachable, upstream
rate-limited (with retry guidance), repo-not-found, no-skills-found,
archive violations, invalid-skill, changed-upstream, duplicate,
capacity, io_error.

#### Scenario: Search through the daemon

- **WHEN** the search endpoint is called with a query and the index is
  reachable
- **THEN** it returns 200 with the index's results and no client-side
  fetch of the index occurs

#### Scenario: Preview binds and install consumes

- **WHEN** the preview endpoint is called for a public repository and
  the install endpoint follows with the capability and a skill subset
- **THEN** preview returns the content, file list, commit, and
  capability, and install returns one outcome per chosen skill

### Requirement: Skill archive import endpoints

The contract SHALL define a two-step file import: a preview request
carrying the `.skill`/`.zip` archive as multipart/form-data with
EXACTLY one file part named `archive` (no other parts, body ≤10 MiB
enforced before parsing) — the only endpoint exempt from the
JSON-mutation rule, protected instead by trusted-Host plus Origin
enforcement; and a commit request carrying the opaque staging id.
Preview rejections (no SKILL.md, traversal entries, symlinks, cap
violations, corrupt archive, extra parts, reserved provenance path)
SHALL be typed 400s naming the violation; commit of an unknown,
expired, or already-consumed staging id SHALL 404; exceeding the
concurrent staging bound SHALL be a typed busy failure.

#### Scenario: Preview then commit

- **WHEN** a valid archive is previewed and its staging id committed
- **THEN** the skill installs and both responses carry the skill's
  parsed content and origin

#### Scenario: Staging expires or replays

- **WHEN** a commit arrives for a staging id past its TTL or already
  consumed
- **THEN** it returns 404 and nothing installs

### Requirement: Skill provenance fields

Skill list and detail responses SHALL carry an `origin`
(`local` | `marketplace` | `import`); marketplace and imported skills
SHALL expose their source repository and ref when recorded.

#### Scenario: Origins in listings

- **WHEN** skills of each origin are installed
- **THEN** the list distinguishes them and the marketplace entry names
  its source repository

### Requirement: Chat streaming send endpoint

`POST /api/chat/send` SHALL accept the same body as the synchronous send and
return `text/event-stream`: zero or more `chat_delta` events (data carries
`kind` — `reasoning` or `content` — and a `text` fragment) and exactly one
terminal `chat_exchange` event whose payload matches the synchronous
response schema (rows, end cursor, optional typed error — mid-stream
provider failures surface in the terminal exchange's error field, the same
single truth as the synchronous path) before the stream closes. The event
schemas SHALL be strict (additionalProperties: false), the endpoint
additive, and the generated clients typed against them.

#### Scenario: Happy stream shape
- **WHEN** a streamed send succeeds
- **THEN** the stream contains only chat_delta events followed by exactly one chat_exchange, then closes

#### Scenario: Bad request fails before streaming
- **WHEN** the body is empty text or an invalid model reference
- **THEN** the endpoint responds with the same typed 4xx JSON error as the synchronous endpoint, without opening a stream

#### Scenario: Typed failure mid-stream
- **WHEN** the provider fails after deltas began
- **THEN** the terminal exchange carries the typed error, the user row (and any committed tool rows) persist, no final-answer row exists, and the stream closes

### Requirement: Agents list endpoint

`GET /api/agents` SHALL return the registry's loaded agent definitions —
name, optional display name, optional description, optional model
override, tool allowlist, delegation grant (max_depth), and source file —
ordered by name. The endpoint is read-only.

#### Scenario: List agents
- **WHEN** `~/.zbot/agents` holds two frontmatter agents
- **THEN** the response lists both with their metadata, ordered by name

#### Scenario: Empty roster
- **WHEN** no agents are configured
- **THEN** the response is an empty list (200, not an error)

### Requirement: Preferences endpoints
`GET /api/ui/preferences` and `PUT /api/ui/preferences` SHALL be the only way any client reads or writes the shell's preferred layout and appearance, held in one human-editable file under the user's home. The daemon SHALL validate what it stores, write the document atomically, order writes without a clock, never write the document on a read, and treat a missing or unparseable file as no preferences. No agent tool SHALL read or write them.

#### Scenario: A GET reserves an epoch and never writes the document
- **WHEN** any client calls `GET /api/ui/preferences`
- **THEN** the response carries the stored document (or the defaults when there is none) and an epoch reserved for that page, never a `seq`
- **AND** the document file is neither written nor replaced — the reservation is recorded in the counter file only

#### Scenario: A PUT outranks only a greater order
- **WHEN** a client PUTs a document with an `(epoch, seq)` pair greater than the last accepted one
- **THEN** the daemon validates it, replaces the document atomically, answers 200 with the accepted pair, and later GETs return it
- **AND** a pair that does not exceed the last accepted one (an older page's late write) is refused with `409 stale_write` and the document is unchanged

#### Scenario: Two pages, no clock
- **WHEN** two pages are loaded in turn, the counter file exists throughout, and both save
- **THEN** the page loaded later carries the greater epoch and its saves win, whatever the wall-clock order of the requests; a page's own writes keep their order by `seq`
- **AND** a counter deleted by hand between two loads is unsupported: it can hand a live page's epoch out again

#### Scenario: What a PUT refuses
- **WHEN** a PUT carries a document with an unknown key, an explicit `null` anywhere but the right panel's tab, a missing `epoch` or `seq`, a theme slug outside the pattern `^[a-z][a-z0-9-]{0,40}$`, or an out-of-range width
- **THEN** the daemon answers `400 invalid_body` naming the field and nothing is written
- **AND** a PUT that is both invalid and stale is a 400, not a 409 — validation precedes the order check
- **AND** theme catalog membership is the shell's concern: an unknown but well-formed slug is stored, and the shell falls back to its default theme

#### Scenario: A missing or unparseable file is no preferences
- **WHEN** the preferences file is missing (the normal first-run state) or cannot be parsed
- **THEN** GET answers the defaults (an unparseable file is logged by the daemon), and the next accepted PUT replaces the file
- **AND** a hand-added unknown key in the FILE is ignored, while a wrong type is a parse failure

#### Scenario: An unreadable, malformed or unwritable counter is an error, never a reset
- **WHEN** the write-order counter file cannot be read, parsed or written
- **THEN** GET answers `500` and leaves the counter as found
- **AND** PUTs are judged only against the last accepted write — they never read or rewrite the counter — and the daemon never silently restarts it

#### Scenario: No agent surface
- **WHEN** the agent's tool roster is enumerated for any session
- **THEN** no tool reads or writes the preferences; they are reachable only through this endpoint pair

### Requirement: The events endpoint refuses an unknown session
The session events endpoint SHALL answer `404 not_found` with the typed error body for a session the store does not hold, before any stream header is written — the same existence check as the detail endpoint, so the quick-chat session before its first message is a 404 there too, as it is on the detail endpoint.

#### Scenario: Unknown session
- **WHEN** a client opens the session events endpoint for an identifier the store does not hold
- **THEN** it receives 404 with a typed `not_found` error and no event stream is opened

### Requirement: Session representations carry the warden marker
Every session representation the contract returns — list entries and the detail — SHALL carry `is_warden`, true for a ward's persistent warden session and false otherwise, so no client infers the role from the identifier.

#### Scenario: The warden is a field
- **WHEN** a ward's warden session is listed or read
- **THEN** its representation carries `is_warden: true`, and every other session's carries `false`

### Requirement: The sessions cursor is opaque to clients
The session list's `cursor` SHALL be documented as the `next_cursor` of a previous truncated response, passed through unchanged and never constructed by a client. A cursor the server cannot read as an offset — non-numeric, negative, or past the 32-bit range — SHALL be a typed `400 invalid_request`, never a server error.

#### Scenario: Page with the server's cursor
- **WHEN** a client pages the session list
- **THEN** it passes the previous response's `next_cursor` as `cursor` and receives the next page, and a cursor the server cannot read is a typed 400

### Requirement: Shutdown endpoint
The daemon SHALL expose `POST /api/admin/shutdown`, answering `202` with `{"status":"stopping"}` and then stopping the way SIGTERM does (the listener closes at once; in-flight requests drain within the shutdown grace). It SHALL require a JSON content type and refuse a foreign Origin, SHALL require `server.api_token` as a bearer when one is set (401), and on an exposed bind SHALL refuse until a token is set (403 `token_required`) — never an unauthenticated remote stop.

#### Scenario: Stop through the contract
- **WHEN** a client posts the shutdown with a JSON content type to a loopback daemon that sets no token
- **THEN** it receives 202 `stopping`, the stop callback fires, and the daemon's health stops answering

#### Scenario: The token guards it
- **WHEN** the daemon sets `server.api_token` and the shutdown arrives without it, or with a wrong one
- **THEN** the daemon answers 401, the callback does not fire, and the daemon keeps running

#### Scenario: An exposed bind never stops unauthenticated
- **WHEN** the daemon is bound to a non-loopback address with no token set and the shutdown arrives
- **THEN** the daemon answers 403 `token_required`, the callback does not fire, and the daemon keeps running

#### Scenario: A cross-site post cannot stop it
- **WHEN** the shutdown arrives with a foreign `Origin` header, or with a non-JSON content type
- **THEN** the mutation guard answers 403 or 415 before the handler and the stop callback does not fire

### Requirement: Provider mutation failures are typed
The provider create, edit and delete endpoints' 400/409/503 bodies SHALL carry a `code` from the contract's `ProviderMutationErrorCode` enum, so every generated client types the failure; no client maintains its own list.

#### Scenario: A duplicate is typed
- **WHEN** a provider is created with an existing name
- **THEN** the 409 body's `code` is `duplicate_name`, and a client generated from the contract types it as one of the enum's members

### Requirement: Health reports the memory producer state

`GET /healthz` SHALL include an optional `memory.embeddings` object — `producer` (`on` | `off`), `reason` (empty when on), `model` (the configured embedding model id), and `pending` (records awaiting an embedding) — so a client can tell semantic recall's state without reading logs. An older daemon that omits the object SHALL remain valid to every client.

#### Scenario: The producer is off
- **WHEN** the daemon started with a cold model cache
- **THEN** health reports `producer: "off"` with `reason: "cold_cache"` (a closed code — the human hint is the client's) and `pending` equal to the records lacking embeddings

#### Scenario: The producer is on
- **WHEN** the daemon started with a warm cache
- **THEN** health reports `producer: "on"`, an empty reason, the model id, and `pending` falling as the backfill drains

### Requirement: The knowledge types surface

The daemon SHALL expose `GET /api/knowledge/types` (kind/status filters, a page), `GET /api/knowledge/types/{id}` (with its proposals), and `PATCH /api/knowledge/types/{id}` with `expected_revision` and one action — `accept` (a proposed type, or a retired/legacy name the operator has reviewed) or `retire`. A refusal SHALL be a typed 409 body and the decision SHALL require the daemon's API token when one is configured; every client SHALL use the generated clients.

#### Scenario: List and decide
- **WHEN** a client lists the accepted entity types and accepts a pending one with its current revision
- **THEN** the list shows the type as accepted with the decision recorded, and a second accept with the old revision is refused with `stale_revision` and the current revision

#### Scenario: The typed refusals
- **WHEN** a decision is refused (`stale_revision` + `current_revision`, `protected_root`, `live_children`, `accepted_limit`, `ancestor_not_accepted`, `name_collision`)
- **THEN** the 409 body carries that `code` and the daemon's reason

#### Scenario: A seed root cannot be retired
- **WHEN** a client sends `retire` for `entity:tool`
- **THEN** the daemon refuses with 409 `protected_root`

#### Scenario: The token guards the decision
- **WHEN** the daemon has an API token and the decision arrives without it
- **THEN** the daemon refuses with the token hint, as the shutdown endpoint does

#### Scenario: An exposed daemon without a token refuses the decision
- **WHEN** the daemon binds beyond the loopback with no API token and a decision arrives
- **THEN** it answers 403 with `token_required` (the contract's 403 Error body, exercised through the generated client), as the shutdown endpoint refuses

#### Scenario: A retired legacy name is accepted after review
- **WHEN** the operator accepts a retired legacy type with its current revision
- **THEN** it becomes accepted (decided by the operator, revision +1) and resolves for assignment again — unless an ancestor is not accepted (`ancestor_not_accepted`) or its key or an alias collides with an accepted type of the same kind (`name_collision`)

### Requirement: The memory browse endpoints follow the GET policy

The daemon SHALL expose four read-only endpoints over Alaya through a narrow injected reader: `GET /api/memory/records` (hybrid recall, top-N), `GET /api/memory/records/{id}/history`, `GET /api/knowledge/entities` and `GET /api/knowledge/entities/{id}`, with their wire schemas in the contract and `Cache-Control: no-store` on every response. They follow the GET policy of every other read: the Host guard on a loopback bind, served on an exposed bind (memory-browse-exposed).

#### Scenario: A query returns ranked records with lane attribution
- **WHEN** a client sends `GET /api/memory/records?q=package%20manager&limit=5`
- **THEN** the daemon answers up to 5 hits (`record`, `score`, `lanes`), ranked as the agent's `memory_recall` ranks the same args and limit, with no cursor

#### Scenario: Filters narrow the recall
- **WHEN** a client adds `kinds=preference&tags=user.tooling&entity_id=ent_pnpm`
- **THEN** only records matching every filter are returned

#### Scenario: The revision chain is walked both ways
- **WHEN** a client sends `GET /api/memory/records/{id}/history` for the middle record of a three-link chain
- **THEN** the page lists the whole chain oldest first; a chain longer than 20 is cut at 20 with `truncated: true`

#### Scenario: An unknown or reserved anchor is 404
- **WHEN** the id does not exist or belongs to a resource-index record
- **THEN** the daemon answers 404 `not_found`

#### Scenario: Entity search by prefix, by root, by precise type
- **WHEN** a client sends `GET /api/knowledge/entities?q=neo`, `…?type=other` or `…?ontology_type=tool`
- **THEN** entities with that prefix, that coarse root, or that precise type and its accepted descendants are returned; no parameters browses the first entities

#### Scenario: The dossier of an entity
- **WHEN** a client sends `GET /api/knowledge/entities/{id}?depth=1&limit=10`
- **THEN** the daemon answers the anchor, the active records referencing it (resource-index kinds excluded) and its neighbourhood, both capped by `limit`; a nil or non-matching anchor is 404

#### Scenario: The daemon's internal index never surfaces
- **WHEN** a resource-index record would appear in a recall, a history or a dossier
- **THEN** it is excluded from every one of them

#### Scenario: Malformed parameters are typed
- **WHEN** a client sends `limit=abc`, `kinds=nope`, `since=yesterday` or a blank `q`, through the generated bindings or the handler
- **THEN** the daemon answers 400 `invalid_input` in the `Error` envelope, naming the parameter

#### Scenario: Served on an exposed bind like every other read
- **WHEN** the daemon is bound beyond the loopback and one of the four routes is requested — even with malformed parameters
- **THEN** it answers as on loopback (a malformed request is the typed 400) with `Cache-Control: no-store`; a loopback bind still refuses a foreign Host with `host_forbidden`

#### Scenario: Nothing sensitive in the logs
- **WHEN** any of the four routes is served
- **THEN** the daemon logs status and count only — never the query, record content or driver errors

### Requirement: The relationship detail endpoint
The daemon SHALL expose `GET /api/knowledge/relationships/{id}?limit=` (read-only, `Cache-Control: no-store` on every response, the GET policy of every other read): the relationship with its derived summary and its type's definition and status, plus its contributions — bounded, newest first, `truncated` — each with provenance, basis, requested type, asserted endpoints, record ids and hydrated records. An unknown id is 404.

#### Scenario: The evidence of an edge
- **WHEN** a client sends `GET /api/knowledge/relationships/{id}` for an edge with two contributions
- **THEN** the body lists both contributions with their provenance, bases, record ids and records, and the type's definition and status

#### Scenario: An unknown edge is 404
- **WHEN** the id does not exist
- **THEN** the daemon answers 404 `not_found`

#### Scenario: The dossier's edges carry their summary
- **WHEN** a client reads a dossier
- **THEN** every relationship carries `support`, `basis` (with `unrecorded` for a legacy edge), `first_supported_at`, `last_supported_at` and `type_status`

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

### Requirement: Session-state events are in the SSE contract

The `post_created`, `follow_granted`, `post_reposted`, `post_pinned`, and `post_closed` timeline event kinds SHALL be defined in `contracts/openapi.yaml` before handlers, with generated Go server types and TypeScript client bindings regenerated, and live and replayed frames SHALL carry the same shape and execution attribution.

#### Scenario: A client receives a repost on live and replay
- **WHEN** a repost is emitted live and the same session is later replayed from the Timeline
- **THEN** both frames validate against the generated `post_reposted` schema and name the acting execution

#### Scenario: Generated bindings have no drift
- **WHEN** `task codegen` runs after the contract change
- **THEN** Go server types and TypeScript client bindings regenerate with zero uncommitted drift

### Requirement: Session state distinguishes original intent from latest analysis

The session-state contract SHALL expose the original research goal, original-analysis availability, and attributable analysis provenance separately from the existing latest per-run analysis and event identity. Existing fields SHALL retain their meanings and remain backward compatible.

#### Scenario: Original and latest differ
- **WHEN** the original research analysis succeeded and the latest run was bypassed
- **THEN** session state returns the original goal and analysis with provenance, as well as the latest bypass in the existing per-run field

#### Scenario: Unavailable or ambiguous legacy analysis
- **WHEN** the original goal is known but no original analysis can be reliably attributed
- **THEN** session state returns the goal and an explicit unavailable or ambiguous status without substituting a later analysis

#### Scenario: Quick chat and old clients
- **WHEN** a client reads a chat session or ignores the new optional fields
- **THEN** chat remains free of research intent and existing latest-analysis behavior remains consumable
