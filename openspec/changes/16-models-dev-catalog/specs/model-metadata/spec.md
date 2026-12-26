# Spec Delta

## Purpose

What a model *is* — its limits and capabilities — as declared by a pinned
public model-metadata snapshot: how the snapshot is bundled, refreshed,
validated and given provenance, and how a model discovered from a
configured provider is qualified against it through that provider's
binding. Distinct from `model-catalog`, which is what the providers list.

## ADDED Requirements

### Requirement: A pinned model-metadata snapshot ships with the daemon and works offline

The daemon SHALL carry a model-metadata snapshot derived from the public models.dev catalog (`https://models.dev/api.json`), trimmed to the fields it uses: per catalog vendor its id, name and API root; per model its id, name, family, context limit, output limit, tool-call support, reasoning support and accepted effort levels, input modalities, cost, release date and status. The snapshot SHALL record its provenance — source URL, upstream fetch time, the SHA-256 of the upstream document and of the bundled snapshot, and its vendor and model counts. Generating the snapshot from the same upstream document SHALL be reproducible (byte-identical output). A catalog vendor's offering is reference data: it SHALL never be listed or offered as such.

#### Scenario: It answers offline
- **WHEN** the daemon starts with no network and a client reads a catalogued model the snapshot knows
- **THEN** its metadata comes from the snapshot and no request is made

#### Scenario: Provenance is reported, not assumed
- **WHEN** a client reads the model listing
- **THEN** the active snapshot's source URL, fetch time, last check time, digests, counts and origin (bundled or refreshed) are reported alongside the models

#### Scenario: The pin is followed by tests
- **WHEN** the bundled snapshot is replaced
- **THEN** the suite fails until the recorded digests, the api-less vendor host table, and the measured facts it asserts are updated to match the new document

#### Scenario: A malformed snapshot is refused whole
- **WHEN** a snapshot document lacks a vendor map, carries a model without an id, or declares a limit outside 1…100,000,000
- **THEN** it is rejected rather than partially loaded, and the previously active snapshot stays active

### Requirement: A discovered model's metadata is qualified by its configured provider's binding first

A catalogued model (configured provider, model id) SHALL resolve within the catalog vendors its configured provider is bound to — by an explicit `catalog` declaration, then by exact base URL, then by host; a loopback or private host never binds — by exact id or with one trailing `:tag` removed; failing that, across every catalog vendor publishing that id, its vendor-prefixed form, or its `:tag`-stripped form. A bound match SHALL supply full metadata; a cross-vendor match only the smallest limits and no tool support, and SHALL be unknown when that smallest context cannot fit the input floor plus the default output reserve. Every result SHALL name its scope: bound, cross or unknown.

#### Scenario: Bound by exact endpoint
- **WHEN** a configured provider's base URL equals a catalog vendor's API root (for example the z.ai coding-plan endpoint)
- **THEN** its models resolve within that vendor first

#### Scenario: Bound by host, tried in order
- **WHEN** several catalog vendors share the configured provider's host
- **THEN** the exact-URL vendor is tried first, then its host siblings, and a model absent from the first resolves in the next

#### Scenario: An explicit declaration wins
- **WHEN** a configured provider declares `catalog` naming a catalog vendor
- **THEN** its models qualify against that vendor before any address-based match

#### Scenario: A local endpoint never binds
- **WHEN** the configured provider's host is loopback or on a private network
- **THEN** no catalog vendor binds to it, however its address compares, and its models resolve cross-vendor or not at all

#### Scenario: One tag is tolerated inside the binding
- **WHEN** a listing names `openai/gpt-6.2-astra:batch` and the bound catalog vendor publishes `openai/gpt-6.2-astra`
- **THEN** the model resolves with scope bound

#### Scenario: Cross-vendor is conservative
- **WHEN** a model id is discovered on an unbound configured provider and several catalog vendors publish that exact id with differing context limits
- **THEN** the resolved context is the smallest of them, the scope is cross, and tool support stays unknown

#### Scenario: A cross minimum too small to run is not a limit
- **WHEN** the smallest published context for a cross-vendor match is below the input floor plus the default output reserve
- **THEN** the match is unknown and the model's window falls through the rest of the chain rather than failing a run

#### Scenario: A model nobody publishes is unknown
- **WHEN** no catalog vendor publishes the id in any of the accepted forms
- **THEN** no metadata is supplied and the scope is unknown

### Requirement: The snapshot refresh is explicit, opt-in and offline-safe

The daemon SHALL fetch a snapshot only on an explicit catalog refresh request and only when a catalog URL is configured — never at startup, on a timer, or within a run. The request SHALL be a GET of the configured URL carrying no user data, over https, following no redirect, with a stored `If-None-Match` validator when one exists. A fetched document SHALL be validated and size-capped before it replaces the active snapshot, SHALL be cached with its provenance under the daemon home's data directory, and SHALL lose to a bundled snapshot fetched later. A failed refresh SHALL keep the active snapshot and report a typed failure; an empty URL SHALL remove the operation.

#### Scenario: No request without consent
- **WHEN** the daemon boots, idles, lists models, refreshes a provider's models, and completes a chat run
- **THEN** it issues zero snapshot requests

#### Scenario: Refresh replaces the snapshot with provenance
- **WHEN** the refresh is requested and the fetched document is valid
- **THEN** it becomes the active snapshot, its provenance is reported, and it survives a restart

#### Scenario: Not modified keeps the snapshot and clears staleness
- **WHEN** the server answers the conditional request with Not Modified
- **THEN** the active snapshot stays, the refresh reports success with the existing provenance, and its last check time is updated

#### Scenario: A bad document keeps the old snapshot
- **WHEN** the document is unreachable, is not JSON, lacks a vendor map, exceeds the size cap, arrives as a redirect, or the URL is not https
- **THEN** the active snapshot is unchanged and the typed failure is returned

#### Scenario: An older snapshot is not a downgrade
- **WHEN** a cached snapshot was fetched before the bundled snapshot
- **THEN** the bundled one stays active and the status says so

#### Scenario: A refreshed snapshot re-resolves catalogued models without provider traffic
- **WHEN** a new snapshot becomes active
- **THEN** already-catalogued models resolve their metadata from it on the next read, and no provider is dialled

#### Scenario: Disabled means absent
- **WHEN** no catalog URL is configured
- **THEN** the refresh operation answers not-found and nothing is ever fetched; the bundled snapshot still answers

### Requirement: Metadata never decides availability, locality or eligibility

A snapshot match SHALL NOT establish that a model is available to a credential, nor its locality tier, nor its eligibility for routing. Availability SHALL come only from the provider's own listing; locality SHALL stay provider-reported or operator-declared; routing eligibility and tool capability as a routing input SHALL stay exactly as the provider reported them. The snapshot's tool and reasoning facts SHALL be carried on the model and exposed, nothing more, until the operator's per-provider model selection exists.

#### Scenario: Availability stays the provider's word
- **WHEN** a catalog vendor lists models the credential cannot use
- **THEN** those models do not enter the catalog and are not offered

#### Scenario: Locality stays out of the snapshot
- **WHEN** a model's snapshot entry says its weights are open, or a local host serves a model the snapshot attributes to a cloud vendor
- **THEN** the model's tier is unchanged by the snapshot

#### Scenario: A carried fact is not a routing input
- **WHEN** a non-Ollama model gains tool support and reasoning facts from a bound match
- **THEN** routing still sees the provider-reported capability (unknown) and the model's eligibility is unchanged
